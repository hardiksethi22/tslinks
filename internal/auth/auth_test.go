package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/store"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

type memSettings struct {
	data map[string]string
}

func (m *memSettings) GetSetting(_ context.Context, key string) (string, error) {
	if val, ok := m.data[key]; ok {
		return val, nil
	}
	return "", store.ErrNotFound
}

func TestTailscaleResolverAdminAndTagged(t *testing.T) {
	mkResp := func(login, display string, tags []string) *apitype.WhoIsResponse {
		return &apitype.WhoIsResponse{
			UserProfile: &tailcfg.UserProfile{
				LoginName:   login,
				DisplayName: display,
			},
			Node: &tailcfg.Node{
				Name: "laptop.ts.net.",
				Tags: tags,
			},
		}
	}

	emptySettings := &memSettings{data: map[string]string{}}

	// Tagged node connects first — must NOT become admin.
	rTagged := &TailscaleResolver{
		WhoIs:    func(context.Context, string) (*apitype.WhoIsResponse, error) { return mkResp("tagged-devices", "CI", []string{"tag:ci"}), nil },
		Settings: emptySettings,
	}
	id, err := rTagged.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatalf("Resolve tagged: %v", err)
	}
	if !id.Tagged || id.IsAdmin {
		t.Fatalf("tagged caller should not be admin: %+v", id)
	}

	// Fresh install without TSLINKS_ADMIN_LOGIN — first user does NOT become admin.
	rFreshAlice := &TailscaleResolver{
		WhoIs:    func(context.Context, string) (*apitype.WhoIsResponse, error) { return mkResp("Alice@Example.com", "Alice", nil), nil },
		Settings: emptySettings,
	}
	id, err = rFreshAlice.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil || id.IsAdmin || id.Login != "alice@example.com" {
		t.Fatalf("alice must not bootstrap as admin on fresh install: id=%+v err=%v", id, err)
	}
	if emptySettings.data[adminSettingKey] != "" {
		t.Fatalf("settings should remain unset on fresh install, got %q", emptySettings.data[adminSettingKey])
	}

	// Existing admin already persisted in DB is preserved.
	existingSettings := &memSettings{data: map[string]string{adminSettingKey: "alice@example.com"}}
	rAlice := &TailscaleResolver{
		WhoIs:    func(context.Context, string) (*apitype.WhoIsResponse, error) { return mkResp("Alice@Example.com", "Alice", nil), nil },
		Settings: existingSettings,
	}
	id, err = rAlice.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil || !id.IsAdmin || id.Login != "alice@example.com" {
		t.Fatalf("existing DB admin alice should remain admin: id=%+v err=%v", id, err)
	}

	// Second user is NOT admin.
	rBob := &TailscaleResolver{
		WhoIs:    func(context.Context, string) (*apitype.WhoIsResponse, error) { return mkResp("bob@example.com", "Bob", nil), nil },
		Settings: existingSettings,
	}
	id, err = rBob.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil || id.IsAdmin {
		t.Fatalf("bob should not be admin: id=%+v err=%v", id, err)
	}

	// Configured admin overrides stored value.
	rOverride := &TailscaleResolver{
		WhoIs:           func(context.Context, string) (*apitype.WhoIsResponse, error) { return mkResp("bob@example.com", "Bob", nil), nil },
		ConfiguredAdmin: "bob@example.com",
		Settings:        existingSettings,
	}
	id, err = rOverride.Resolve(httptest.NewRequest("GET", "/", nil))
	if err != nil || !id.IsAdmin {
		t.Fatalf("configured admin bob should be admin: id=%+v err=%v", id, err)
	}
}

func TestPolicies(t *testing.T) {
	owner := Identity{Login: "alice@example.com"}
	peer := Identity{Login: "bob@example.com"}
	outsider := Identity{Login: "eve@example.com"}
	admin := Identity{Login: "root@example.com", IsAdmin: true}
	tagged := Identity{Login: "tagged-devices", Tagged: true, Tags: []string{"tag:ci"}}

	nsOwnerOnly := store.Namespace{
		OwnerLogin: "alice@example.com",
		ReadPolicy: store.ReadPolicyOwnerOnly,
		EditPolicy: store.EditPolicyOwnerOnly,
	}
	if !CanRead(nsOwnerOnly, owner) || !CanEdit(nsOwnerOnly, owner) {
		t.Fatal("owner must read and edit")
	}
	if CanRead(nsOwnerOnly, peer) || CanEdit(nsOwnerOnly, peer) {
		t.Fatal("peer must not read or edit owner_only namespace")
	}
	if !CanRead(nsOwnerOnly, admin) || !CanEdit(nsOwnerOnly, admin) || !CanManageGlobalNamespaces(admin) {
		t.Fatal("admin must have full access")
	}

	nsAllow := store.Namespace{
		OwnerLogin: "alice@example.com",
		ReadPolicy: store.ReadPolicyAllowlist,
		EditPolicy: store.EditPolicyAllowlist,
		Allowlist:  []string{"bob@example.com", "tag:ci"},
	}
	if !CanRead(nsAllow, peer) || !CanEdit(nsAllow, peer) {
		t.Fatal("allowlisted user should read and edit")
	}
	if !CanRead(nsAllow, tagged) || !CanEdit(nsAllow, tagged) {
		t.Fatal("allowlisted tag should read and edit")
	}
	if CanRead(nsAllow, outsider) || CanEdit(nsAllow, outsider) {
		t.Fatal("outsider must be denied")
	}

	nsShared := store.Namespace{
		OwnerLogin: "alice@example.com",
		ReadPolicy: store.ReadPolicyTailnet,
		EditPolicy: store.EditPolicySharedTailnet,
	}
	if !CanRead(nsShared, peer) || !CanEdit(nsShared, peer) {
		t.Fatal("peer should read and edit shared_tailnet")
	}
	if !CanRead(nsShared, tagged) || CanEdit(nsShared, tagged) {
		t.Fatal("tagged device should read tailnet but not edit shared_tailnet")
	}
}
