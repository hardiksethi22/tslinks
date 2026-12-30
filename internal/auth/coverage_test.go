package auth

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/store"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

type errSettings struct{ err error }

func (e errSettings) GetSetting(context.Context, string) (string, error) { return "", e.err }

func TestAuthFailClosedBranchesAndNoAdminOnce(t *testing.T) {
	req := httptest.NewRequest("GET", "http://lab/", nil)

	// StaticResolver error path.
	if _, err := (StaticResolver{Err: errors.New("boom")}).Resolve(req); err == nil {
		t.Fatal("expected StaticResolver error")
	}

	// nil WhoIs, WhoIs error, nil resp, nil UserProfile.
	for name, tr := range map[string]*TailscaleResolver{
		"nil_whois": {},
		"whois_err": {WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) { return nil, errors.New("ipc down") }},
		"nil_resp":  {WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) { return nil, nil }},
		"nil_user":  {WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) { return &apitype.WhoIsResponse{}, nil }},
	} {
		if _, err := tr.Resolve(req); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("%s: expected ErrUnauthenticated, got %v", name, err)
		}
	}

	// noAdminOnce logs setup warning exactly once across repeated requests.
	var logBuf bytes.Buffer
	tr := &TailscaleResolver{
		WhoIs: func(context.Context, string) (*apitype.WhoIsResponse, error) {
			return &apitype.WhoIsResponse{
				Node:        &tailcfg.Node{Name: "alice.home.ts.net."},
				UserProfile: &tailcfg.UserProfile{LoginName: "alice@example.com"},
			}, nil
		},
		Logger: log.New(&logBuf, "", 0),
	}
	for i := 0; i < 3; i++ {
		id, err := tr.Resolve(req)
		if err != nil || id.IsAdmin {
			t.Fatalf("resolve %d: id=%+v err=%v", i, id, err)
		}
	}
	if n := strings.Count(logBuf.String(), "no admin configured"); n != 1 {
		t.Fatalf("expected warning logged once, got %d (%q)", n, logBuf.String())
	}

	// ResolveAdminLogin with nil settings and DB error.
	if got, err := ResolveAdminLogin(context.Background(), "", nil); err != nil || got != "" {
		t.Fatalf("nil settings: got (%q, %v)", got, err)
	}
	if _, err := ResolveAdminLogin(context.Background(), "", errSettings{err: errors.New("db failed")}); err == nil {
		t.Fatal("expected DB error from ResolveAdminLogin")
	}

	// Policy edge cases: empty identity and unknown policies fail closed.
	nsUnknown := store.Namespace{Slug: "lab", ReadPolicy: "unknown", EditPolicy: "unknown"}
	if CanRead(nsUnknown, Identity{}) || CanEdit(nsUnknown, Identity{}) {
		t.Fatal("empty identity must be denied")
	}
	member := Identity{Login: "bob@example.com"}
	if CanRead(nsUnknown, member) || CanEdit(nsUnknown, member) {
		t.Fatal("unknown policies must fail closed")
	}
	if isSharedNode(nil, "home.ts.net") {
		t.Fatal("nil node must not panic or report shared")
	}
}
