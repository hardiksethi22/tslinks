package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/store"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

func TestSharedNodesDeniedUnlessExplicitlyAllowlisted(t *testing.T) {
	nsTailnet := store.Namespace{
		OwnerLogin: "alice@example.com",
		ReadPolicy: store.ReadPolicyTailnet,
		EditPolicy: store.EditPolicySharedTailnet,
	}
	nsAllow := store.Namespace{
		OwnerLogin: "alice@example.com",
		ReadPolicy: store.ReadPolicyAllowlist,
		EditPolicy: store.EditPolicyAllowlist,
		Allowlist:  []string{"bob@other.example", "tag:ci"},
	}

	cases := []struct {
		name        string
		node        *tailcfg.Node
		login       string
		localSuffix string
		wantShared  bool
	}{
		{
			name: "sharee node",
			node: &tailcfg.Node{
				Name:     "bob.other.ts.net.",
				Hostinfo: (&tailcfg.Hostinfo{ShareeNode: true}).View(),
			},
			login:      "bob@other.example",
			wantShared: true,
		},
		{
			name: "nonzero sharer",
			node: &tailcfg.Node{
				Name:   "bob.other.ts.net.",
				User:   10,
				Sharer: 20,
			},
			login:      "bob@other.example",
			wantShared: true,
		},
		{
			name: "foreign MagicDNS suffix",
			node: &tailcfg.Node{
				Name: "bob.other.ts.net.",
			},
			login:       "bob@other.example",
			localSuffix: "home.ts.net",
			wantShared:  true,
		},
		{
			name: "same tailnet suffix",
			node: &tailcfg.Node{
				Name: "bob.home.ts.net.",
			},
			login:       "bob@home.example",
			localSuffix: "home.ts.net",
			wantShared:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &TailscaleResolver{
				WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) {
					return &apitype.WhoIsResponse{
						UserProfile: &tailcfg.UserProfile{LoginName: tc.login, DisplayName: "Bob"},
						Node:        tc.node,
					}, nil
				},
				ConfiguredAdmin: tc.login, // Shared caller must never become admin even if login matches.
				LocalTailnetSuffix: func() string {
					return tc.localSuffix
				},
			}
			id, err := r.Resolve(httptest.NewRequest("GET", "/", nil))
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if id.Shared != tc.wantShared {
				t.Fatalf("id.Shared = %v, want %v (%+v)", id.Shared, tc.wantShared, id)
			}
			if tc.wantShared {
				if id.IsAdmin {
					t.Errorf("shared caller must never be admin: %+v", id)
				}
				if CanRead(nsTailnet, id) || CanEdit(nsTailnet, id) {
					t.Errorf("shared caller allowed on tailnet/shared_tailnet: %+v", id)
				}
				if CanManageNamespace(nsTailnet, id) || CanManageGlobalNamespaces(id) {
					t.Errorf("shared caller allowed to manage namespace: %+v", id)
				}
				if !CanRead(nsAllow, id) || !CanEdit(nsAllow, id) {
					t.Errorf("explicitly allowlisted shared login should be allowed: %+v", id)
				}
			} else if !CanRead(nsTailnet, id) || !CanEdit(nsTailnet, id) {
				t.Errorf("same-tailnet caller should be allowed: %+v", id)
			}
		})
	}

	// Shared tagged node must not match tag: entries in allowlist.
	sharedTagged := Identity{
		Login:  "tagged-devices",
		Tagged: true,
		Shared: true,
		Tags:   []string{"tag:ci"},
	}
	if CanRead(nsAllow, sharedTagged) || CanEdit(nsAllow, sharedTagged) {
		t.Fatalf("shared tagged caller must not match tag: allowlist entry")
	}
}
