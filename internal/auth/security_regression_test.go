package auth

import (
	"bytes"
	"context"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

func TestFreshInstallDeniesAdminUntilConfigured(t *testing.T) {
	settings := &memSettings{data: map[string]string{}}
	var buf bytes.Buffer
	r := &TailscaleResolver{
		WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) {
			return &apitype.WhoIsResponse{
				UserProfile: &tailcfg.UserProfile{LoginName: "alice@example.com", DisplayName: "Alice"},
				Node:        &tailcfg.Node{Name: "alice.example.ts.net."},
			}, nil
		},
		Settings: settings,
		Logger:   log.New(&buf, "", 0),
	}

	id, err := r.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if id.IsAdmin {
		t.Fatalf("first visitor bootstrapped as admin without TSLINKS_ADMIN_LOGIN: %+v", id)
	}
	if got := settings.data[adminSettingKey]; got != "" {
		t.Fatalf("settings[%q] = %q, want empty on fresh install without configured admin", adminSettingKey, got)
	}
	if !strings.Contains(buf.String(), "TSLINKS_ADMIN_LOGIN") {
		t.Fatalf("expected setup instructions mentioning TSLINKS_ADMIN_LOGIN in logs, got %q", buf.String())
	}
}
