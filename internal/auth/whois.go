// Package auth resolves caller identity via Tailscale WhoIs and enforces namespace policies.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/hardiksethi22/tslinks/internal/store"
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

// AdminSettings reads the persisted admin login from an existing installation.
type AdminSettings interface {
	GetSetting(ctx context.Context, key string) (string, error)
}

const adminSettingKey = "admin_login"

// NoAdminSetupMessage describes how to configure an admin when none is set.
const NoAdminSetupMessage = "no admin configured: first-visitor admin bootstrap is disabled; set TSLINKS_ADMIN_LOGIN=<tailscale-login> and restart to enable admin actions (admin actions are denied until then)"

// TailscaleResolver resolves identities using Tailscale WhoIs and checks configured or stored admin access.
type TailscaleResolver struct {
	WhoIs           WhoIsFunc
	ConfiguredAdmin string
	Settings        AdminSettings
	Logger          *log.Logger
	noAdminOnce     sync.Once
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

	adminLogin, err := ResolveAdminLogin(r.Context(), tr.ConfiguredAdmin, tr.Settings)
	if err == nil && adminLogin == "" {
		tr.noAdminOnce.Do(func() {
			logger := tr.Logger
			if logger == nil {
				logger = log.Default()
			}
			logger.Printf("WARNING: %s", NoAdminSetupMessage)
		})
	}
	if err == nil && adminLogin != "" && !id.Tagged && id.Login != "" {
		id.IsAdmin = strings.EqualFold(id.Login, adminLogin)
	}
	return id, nil
}

// ResolveAdminLogin returns the configured admin login when set, or preserves an
// admin_login already stored in settings from an earlier install. It never
// grants admin access to the first visitor on a fresh install.
func ResolveAdminLogin(ctx context.Context, configured string, settings AdminSettings) (string, error) {
	if clean := strings.ToLower(strings.TrimSpace(configured)); clean != "" {
		return clean, nil
	}
	if settings == nil {
		return "", nil
	}
	val, err := settings.GetSetting(ctx, adminSettingKey)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(val)), nil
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
