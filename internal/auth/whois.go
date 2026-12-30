// Package auth resolves caller identity via Tailscale WhoIs and enforces namespace policies.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"tailscale.com/client/tailscale/apitype"
)

// ErrUnauthenticated is returned when caller identity cannot be established.
var ErrUnauthenticated = errors.New("unauthenticated tailnet caller")

// Identity describes the authenticated caller on a request.
type Identity struct {
	Login       string   `json:"login"`
	DisplayName string   `json:"display_name"`
	NodeName    string   `json:"node_name"`
	Tags        []string `json:"tags,omitempty"`
	Tagged      bool     `json:"tagged"`
	IsAdmin     bool     `json:"is_admin"`
}

// WhoIsFunc matches (*local.Client).WhoIs so auth stays mockable in tests.
type WhoIsFunc func(ctx context.Context, remoteAddr string) (*apitype.WhoIsResponse, error)

// Resolver extracts the authenticated caller from an HTTP request.
type Resolver interface {
	Resolve(r *http.Request) (Identity, error)
}

// AdminBootstrap persists and reads the bootstrapped admin login on fresh installs.
type AdminBootstrap interface {
	SetSettingIfUnset(ctx context.Context, key, value string) (string, error)
}

const adminSettingKey = "admin_login"

// TailscaleResolver resolves identities using Tailscale WhoIs and bootstraps the admin login.
type TailscaleResolver struct {
	WhoIs           WhoIsFunc
	ConfiguredAdmin string
	Settings        AdminBootstrap
}

// Resolve calls WhoIs for r.RemoteAddr and computes whether the caller is admin.
func (tr *TailscaleResolver) Resolve(r *http.Request) (Identity, error) {
	if tr.WhoIs == nil {
		return Identity{}, fmt.Errorf("%w: no WhoIs resolver configured", ErrUnauthenticated)
	}
	resp, err := tr.WhoIs(r.Context(), r.RemoteAddr)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if resp == nil || resp.UserProfile == nil {
		return Identity{}, fmt.Errorf("%w: empty WhoIs response", ErrUnauthenticated)
	}

	login := strings.ToLower(strings.TrimSpace(resp.UserProfile.LoginName))
	displayName := strings.TrimSpace(resp.UserProfile.DisplayName)
	var nodeName string
	var tags []string
	if resp.Node != nil {
		nodeName = strings.TrimSuffix(strings.TrimSpace(resp.Node.Name), ".")
		for _, t := range resp.Node.Tags {
			tags = append(tags, strings.ToLower(strings.TrimSpace(t)))
		}
	}
	tagged := len(tags) > 0 || login == "tagged-devices"
	if displayName == "" {
		displayName = login
	}

	id := Identity{
		Login:       login,
		DisplayName: displayName,
		NodeName:    nodeName,
		Tags:        tags,
		Tagged:      tagged,
	}

	adminLogin, err := ResolveAdminLogin(r.Context(), tr.ConfiguredAdmin, tr.Settings, id)
	if err == nil && adminLogin != "" && !id.Tagged && id.Login != "" {
		id.IsAdmin = strings.EqualFold(id.Login, adminLogin)
	}
	return id, nil
}

// ResolveAdminLogin returns the configured admin login when set, or bootstraps
// the first authenticated non-tagged tailnet user into settings.
func ResolveAdminLogin(ctx context.Context, configured string, settings AdminBootstrap, id Identity) (string, error) {
	if clean := strings.ToLower(strings.TrimSpace(configured)); clean != "" {
		return clean, nil
	}
	if settings == nil || id.Tagged || id.Login == "" {
		return "", nil
	}
	return settings.SetSettingIfUnset(ctx, adminSettingKey, strings.ToLower(id.Login))
}

// StaticResolver returns a fixed Identity (used only in --listen-dev mode and tests).
type StaticResolver struct {
	Identity Identity
	Err      error
}

// Resolve returns the configured static identity or error.
func (sr StaticResolver) Resolve(*http.Request) (Identity, error) {
	if sr.Err != nil {
		return Identity{}, sr.Err
	}
	return sr.Identity, nil
}
