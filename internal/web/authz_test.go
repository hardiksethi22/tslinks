package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestAuthorizationMatrix(t *testing.T) {
	type identityCase struct {
		name  string
		id    auth.Identity
		unaut bool
	}

	identities := []identityCase{
		{
			name: "admin",
			id:   auth.Identity{Login: "admin@example.com", DisplayName: "Admin", IsAdmin: true},
		},
		{
			name: "owner",
			id:   auth.Identity{Login: "owner@example.com", DisplayName: "Owner"},
		},
		{
			name: "member",
			id:   auth.Identity{Login: "member@example.com", DisplayName: "Member"},
		},
		{
			name: "tagged",
			id:   auth.Identity{Login: "tagged-devices", DisplayName: "CI", Tagged: true, Tags: []string{"tag:ci"}},
		},
		{
			name: "shared",
			id:   auth.Identity{Login: "guest@other.example", DisplayName: "Guest", Shared: true},
		},
		{
			name:  "unknown",
			unaut: true,
		},
	}

	type policyCase struct {
		name       string
		read       string
		edit       string
		allowlist  []string
		canRead    map[string]bool
		canEdit    map[string]bool
		canManage  map[string]bool
		canGlobal  map[string]bool
	}

	policies := []policyCase{
		{
			name:      "tailnet_read_owner_edit",
			read:      store.ReadPolicyTailnet,
			edit:      store.EditPolicyOwnerOnly,
			canRead:   map[string]bool{"admin": true, "owner": true, "member": true, "tagged": true},
			canEdit:   map[string]bool{"admin": true, "owner": true},
			canManage: map[string]bool{"admin": true, "owner": true},
			canGlobal: map[string]bool{"admin": true},
		},
		{
			name:      "tailnet_read_shared_edit",
			read:      store.ReadPolicyTailnet,
			edit:      store.EditPolicySharedTailnet,
			canRead:   map[string]bool{"admin": true, "owner": true, "member": true, "tagged": true},
			canEdit:   map[string]bool{"admin": true, "owner": true, "member": true},
			canManage: map[string]bool{"admin": true, "owner": true},
			canGlobal: map[string]bool{"admin": true},
		},
		{
			name:      "owner_only",
			read:      store.ReadPolicyOwnerOnly,
			edit:      store.EditPolicyOwnerOnly,
			canRead:   map[string]bool{"admin": true, "owner": true},
			canEdit:   map[string]bool{"admin": true, "owner": true},
			canManage: map[string]bool{"admin": true, "owner": true},
			canGlobal: map[string]bool{"admin": true},
		},
		{
			name:      "allowlist_member_tag_shared",
			read:      store.ReadPolicyAllowlist,
			edit:      store.EditPolicyAllowlist,
			allowlist: []string{"member@example.com", "tag:ci", "guest@other.example"},
			canRead:   map[string]bool{"admin": true, "owner": true, "member": true, "tagged": true, "shared": true},
			canEdit:   map[string]bool{"admin": true, "owner": true, "member": true, "tagged": true, "shared": true},
			canManage: map[string]bool{"admin": true, "owner": true},
			canGlobal: map[string]bool{"admin": true},
		},
		{
			name:      "allowlist_empty",
			read:      store.ReadPolicyAllowlist,
			edit:      store.EditPolicyAllowlist,
			allowlist: []string{},
			canRead:   map[string]bool{"admin": true, "owner": true},
			canEdit:   map[string]bool{"admin": true, "owner": true},
			canManage: map[string]bool{"admin": true, "owner": true},
			canGlobal: map[string]bool{"admin": true},
		},
	}

	type routeCase struct {
		name      string
		method    string
		path      string
		body      string
		needLevel string // "public", "read", "edit", "manage", "global"
		okStatus  int
		// recreate resets DB before running mutating routes so DELETE/rename don't affect later cases.
		mutates bool
	}

	routes := []routeCase{
		{name: "healthz", method: http.MethodGet, path: "/.healthz", needLevel: "public", okStatus: http.StatusOK},
		{name: "static", method: http.MethodGet, path: "/.static/app.css", needLevel: "public", okStatus: http.StatusOK},
		{name: "dashboard", method: http.MethodGet, path: "/", needLevel: "read", okStatus: http.StatusOK},
		{name: "shortlink", method: http.MethodGet, path: "/docs", needLevel: "read", okStatus: http.StatusFound},
		{name: "admin_page", method: http.MethodGet, path: "/.admin", needLevel: "manage", okStatus: http.StatusOK},
		{name: "api_links_get", method: http.MethodGet, path: "/.api/links", needLevel: "read", okStatus: http.StatusOK},
		{name: "api_links_post", method: http.MethodPost, path: "/.api/links", body: `{"short_path":"new","target_url":"https://example.com/new"}`, needLevel: "edit", okStatus: http.StatusCreated, mutates: true},
		{name: "api_link_put", method: http.MethodPut, path: "/.api/links/1", body: `{"short_path":"docs","target_url":"https://example.com/updated"}`, needLevel: "edit", okStatus: http.StatusOK, mutates: true},
		{name: "api_link_delete", method: http.MethodDelete, path: "/.api/links/1", needLevel: "edit", okStatus: http.StatusOK, mutates: true},
		{name: "api_export", method: http.MethodGet, path: "/.api/export", needLevel: "read", okStatus: http.StatusOK},
		{name: "api_import", method: http.MethodPost, path: "/.api/import", body: `{"Short":"imp","Long":"https://example.com/imp"}`, needLevel: "edit", okStatus: http.StatusOK, mutates: true},
		{name: "api_health", method: http.MethodGet, path: "/.api/health", needLevel: "read", okStatus: http.StatusOK},
		{name: "api_namespaces_get", method: http.MethodGet, path: "/.api/namespaces", needLevel: "manage", okStatus: http.StatusOK},
		{name: "api_namespaces_post", method: http.MethodPost, path: "/.api/namespaces", body: `{"slug":"extra"}`, needLevel: "global", okStatus: http.StatusCreated, mutates: true},
		{name: "api_namespace_put_meta", method: http.MethodPut, path: "/.api/namespaces/homelab", body: `{"display_name":"Lab Docs"}`, needLevel: "manage", okStatus: http.StatusOK, mutates: true},
		{name: "api_namespace_put_rename", method: http.MethodPut, path: "/.api/namespaces/homelab", body: `{"slug":"lab"}`, needLevel: "global", okStatus: http.StatusOK, mutates: true},
		{name: "api_namespace_delete", method: http.MethodDelete, path: "/.api/namespaces/homelab", needLevel: "global", okStatus: http.StatusOK, mutates: true},
	}

	newFixture := func(t *testing.T, pc policyCase, ic identityCase) *Handler {
		t.Helper()
		st, err := store.Open(filepath.Join(t.TempDir(), "authz.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		ns, err := st.CreateNamespace(context.Background(), store.Namespace{
			Slug:        "homelab",
			DisplayName: "Homelab",
			OwnerLogin:  "owner@example.com",
			ReadPolicy:  pc.read,
			EditPolicy:  pc.edit,
			Allowlist:   pc.allowlist,
		})
		if err != nil {
			t.Fatalf("create ns: %v", err)
		}
		if _, err := st.CreateLink(context.Background(), store.Link{
			NamespaceID: ns.ID,
			ShortPath:   "docs",
			TargetURL:   "https://example.com/docs",
			CreatedBy:   "owner@example.com",
			UpdatedBy:   "owner@example.com",
		}); err != nil {
			t.Fatalf("create link: %v", err)
		}
		resolver := auth.StaticResolver{Identity: ic.id}
		if ic.unaut {
			resolver = auth.StaticResolver{Err: auth.ErrUnauthenticated}
		}
		h := NewHandler("homelab", Deps{
			Store:    st,
			Manager:  &stubManager{},
			Resolver: resolver,
		})
		t.Cleanup(h.Wait)
		return h
	}

	for _, pc := range policies {
		for _, ic := range identities {
			sharedHandler := newFixture(t, pc, ic)
			for _, rc := range routes {
				t.Run(fmt.Sprintf("%s/%s/%s", pc.name, ic.name, rc.name), func(t *testing.T) {
					h := sharedHandler
					if rc.mutates {
						h = newFixture(t, pc, ic)
					}
					var bodyReader *strings.Reader
					if rc.body != "" {
						bodyReader = strings.NewReader(rc.body)
					} else {
						bodyReader = strings.NewReader("")
					}
					req := httptest.NewRequest(rc.method, "http://homelab"+rc.path, bodyReader)
					if rc.method == http.MethodPost || rc.method == http.MethodPut || rc.method == http.MethodDelete {
						req.Header.Set(csrfHeaderName, "1")
						req.Header.Set("Origin", "http://homelab")
					}
					rr := httptest.NewRecorder()
					h.ServeHTTP(rr, req)

					want := http.StatusForbidden
					switch rc.needLevel {
					case "public":
						want = rc.okStatus
					case "read":
						if pc.canRead[ic.name] {
							want = rc.okStatus
						}
					case "edit":
						if pc.canEdit[ic.name] {
							want = rc.okStatus
						}
					case "manage":
						if pc.canManage[ic.name] {
							want = rc.okStatus
						}
					case "global":
						if pc.canGlobal[ic.name] {
							want = rc.okStatus
						}
					}

					if rr.Code != want {
						t.Fatalf("%s %s (policy=%s, id=%s) = %d (body=%s), want %d",
							rc.method, rc.path, pc.name, ic.name, rr.Code, rr.Body.String(), want)
					}
				})
			}
		}
	}
}
