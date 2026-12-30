// Package proxy implements opt-in per-link reverse proxying with hop-by-hop stripping.
package proxy

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

// HopByHopHeaders lists RFC 7230 / RFC 9110 hop-by-hop headers stripped on proxy forwarding.
var HopByHopHeaders = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailers",
	"Transfer-Encoding",
	"Upgrade",
}

// NewHandler creates a reverse proxy forwarding to targetURL (optionally appending appendPath).
func NewHandler(targetURL string, appendPath string) (http.Handler, error) {
	target, err := slug.ValidateTargetURL(targetURL)
	if err != nil {
		return nil, err
	}

	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			if appendPath != "" {
				joined := singleJoiningSlash(target.Path, appendPath)
				pr.Out.URL.Path = joined
				pr.Out.URL.RawPath = ""
			}
			// Preserve target query params and merge incoming query params cleanly.
			pr.Out.URL.RawQuery = mergeQuery(target.RawQuery, pr.In.URL.RawQuery)
			pr.SetXForwarded()
			StripHopByHop(pr.Out.Header)
		},
		ModifyResponse: func(resp *http.Response) error {
			StripHopByHop(resp.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cloned := r.Clone(r.Context())
		StripHopByHop(cloned.Header)
		rp.ServeHTTP(w, cloned)
	}), nil
}

// StripHopByHop removes hop-by-hop headers and any header names nominated in Connection.
func StripHopByHop(h http.Header) {
	if h == nil {
		return
	}
	for _, connVal := range h.Values("Connection") {
		for _, tok := range strings.Split(connVal, ",") {
			if name := strings.TrimSpace(tok); name != "" {
				h.Del(name)
			}
		}
	}
	for _, name := range HopByHopHeaders {
		h.Del(name)
	}
}

// JoinTargetURL appends rest to targetURL cleanly without escaping the scheme/host.
func JoinTargetURL(targetURL, rest string) (*url.URL, error) {
	target, err := slug.ValidateTargetURL(targetURL)
	if err != nil {
		return nil, err
	}
	cleanRest := strings.TrimLeft(rest, "/")
	if cleanRest != "" {
		for _, seg := range strings.Split(cleanRest, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("invalid path traversal segment")
			}
		}
		target.Path = singleJoiningSlash(target.Path, cleanRest)
		target.RawPath = ""
	}
	return target, nil
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		if a == "" {
			return "/" + b
		}
		return a + "/" + b
	default:
		return a + b
	}
}

func mergeQuery(base, extra string) string {
	switch {
	case base == "":
		return extra
	case extra == "":
		return base
	default:
		return base + "&" + extra
	}
}
