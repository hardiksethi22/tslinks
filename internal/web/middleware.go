package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/slug"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func (h *Handler) isAllowedHost(r *http.Request) bool {
	if hosts := r.Header.Values("Host"); len(hosts) > 1 {
		return false
	}
	reqHost, ok := normalizeHost(r.Host)
	if !ok {
		return false
	}

	if slugHost, ok := normalizeHost(h.nsSlug); ok && reqHost == slugHost {
		return true
	}
	if h.deps.DevMode {
		switch reqHost {
		case "localhost", "127.0.0.1", "::1":
			return true
		}
	}
	for _, raw := range h.deps.ExtraHosts {
		if allowed, ok := normalizeHost(raw); ok && reqHost == allowed {
			return true
		}
	}
	if h.deps.Manager != nil {
		st := h.deps.Manager.Status(h.nsSlug)
		if suffix := strings.Trim(strings.ToLower(strings.TrimSpace(st.MagicDNSSuffix)), "."); suffix != "" {
			fqdn := strings.ToLower(h.nsSlug) + "." + suffix
			if reqHost == fqdn {
				return true
			}
		}
		for _, rawIP := range st.IPs {
			if ipHost, ok := normalizeHost(rawIP); ok && reqHost == ipHost {
				return true
			}
		}
	}
	return false
}

// normalizeHost strips an optional port, IPv6 brackets, trailing dot, and lowercases host.
func normalizeHost(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if strings.ContainsAny(s, " \t\r\n/\\?#@") {
		return "", false
	}
	var host string
	switch {
	case strings.HasPrefix(s, "["):
		if idx := strings.LastIndex(s, "]:"); idx != -1 {
			h, p, err := net.SplitHostPort(s)
			if err != nil || !isValidPort(p) {
				return "", false
			}
			host = h
		} else if strings.HasSuffix(s, "]") {
			host = s[1 : len(s)-1]
		} else {
			return "", false
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return "", false
		}
		return ip.Unmap().String(), true
	case strings.Count(s, ":") == 1:
		h, p, err := net.SplitHostPort(s)
		if err != nil || !isValidPort(p) {
			return "", false
		}
		host = h
	case strings.Count(s, ":") > 1:
		ip, err := netip.ParseAddr(s)
		if err != nil {
			return "", false
		}
		return ip.Unmap().String(), true
	default:
		host = s
	}

	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || strings.HasSuffix(host, ".") {
		return "", false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String(), true
	}
	return host, true
}

func isValidPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

func (h *Handler) resolveCaller(w http.ResponseWriter, r *http.Request, html bool) (auth.Identity, bool) {
	if h.deps.Resolver == nil {
		if html {
			h.renderError(w, http.StatusForbidden, "Authentication unavailable", "Identity resolver is not configured.")
		} else {
			writeJSONError(w, http.StatusForbidden, "authentication unavailable")
		}
		return auth.Identity{}, false
	}
	id, err := h.deps.Resolver.Resolve(r)
	if err != nil {
		if html {
			h.renderError(w, http.StatusForbidden, "Access denied", "Connect over your tailnet to access this namespace.")
		} else {
			writeJSONError(w, http.StatusForbidden, "unauthenticated caller")
		}
		return auth.Identity{}, false
	}
	return id, true
}

func checkCSRF(r *http.Request) error {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" {
		return fmt.Errorf("cross-site request rejected (Sec-Fetch-Site: %s)", sfs)
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("origin mismatch rejected")
		}
	}
	if r.Header.Get(csrfHeaderName) == "1" {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "same-origin") {
		return nil
	}
	return fmt.Errorf("missing %s header", csrfHeaderName)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (h *Handler) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, "resource not found")
	case errors.Is(err, store.ErrConflict):
		writeJSONError(w, http.StatusConflict, "resource already exists")
	case errors.Is(err, store.ErrInvalidReadPolicy),
		errors.Is(err, store.ErrInvalidEditPolicy),
		errors.Is(err, store.ErrInvalidLinkMode),
		errors.Is(err, slug.ErrInvalidNamespace),
		errors.Is(err, slug.ErrReservedNamespace),
		errors.Is(err, slug.ErrInvalidShortPath),
		errors.Is(err, slug.ErrReservedShortPath),
		errors.Is(err, slug.ErrInvalidTargetURL):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		h.logger().Printf("store error: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
	}
}

// marshalSafeJSON escapes sequences that could prematurely close an inline script tag.
func marshalSafeJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("</"), []byte("<\\/"))
	b = bytes.ReplaceAll(b, []byte("\u2028"), []byte("\\u2028"))
	b = bytes.ReplaceAll(b, []byte("\u2029"), []byte("\\u2029"))
	return b, nil
}
