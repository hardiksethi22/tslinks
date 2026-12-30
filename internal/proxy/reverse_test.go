package proxy

import "testing"

func TestJoinTargetURLRejectsTraversalAndBadSchemes(t *testing.T) {
	if _, err := JoinTargetURL("https://example.com/root", "../secret"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := JoinTargetURL("javascript:alert(1)", ""); err == nil {
		t.Fatal("expected scheme error")
	}
	u, err := JoinTargetURL("https://example.com/root", "v1/Items")
	if err != nil || u.String() != "https://example.com/root/v1/Items" {
		t.Fatalf("JoinTargetURL = (%v, %v)", u, err)
	}
	u2, err := JoinTargetURL("https://example.com/root/", "/v1")
	if err != nil || u2.String() != "https://example.com/root/v1" {
		t.Fatalf("JoinTargetURL slash join = (%v, %v)", u2, err)
	}
	u3, err := JoinTargetURL("https://example.com", "docs")
	if err != nil || u3.String() != "https://example.com/docs" {
		t.Fatalf("JoinTargetURL empty base path = (%v, %v)", u3, err)
	}
}
