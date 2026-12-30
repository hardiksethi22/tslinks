package web

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/slug"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestWriteStoreErrorUsesTypedErrorsAndSanitizesInternal(t *testing.T) {
	var logBuf bytes.Buffer
	h := NewHandler("homelab", Deps{Logger: log.New(&logBuf, "", 0)})

	// Raw error containing "invalid " must NOT be classified as 400 or leaked to client.
	rrInternal := httptest.NewRecorder()
	h.writeStoreError(rrInternal, errors.New("sqlite: invalid syntax near secret_table_path"))
	if rrInternal.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", rrInternal.Code)
	}
	if strings.Contains(rrInternal.Body.String(), "secret_table_path") || strings.Contains(rrInternal.Body.String(), "sqlite") {
		t.Fatalf("internal error leaked to client: %s", rrInternal.Body.String())
	}
	if !strings.Contains(rrInternal.Body.String(), "internal server error") {
		t.Fatalf("expected generic message, got %s", rrInternal.Body.String())
	}
	if !strings.Contains(logBuf.String(), "secret_table_path") {
		t.Fatalf("expected raw error logged server-side, got %q", logBuf.String())
	}

	cases := []struct {
		name string
		err  error
		want int
	}{
		{"not found", fmt.Errorf("lookup: %w", store.ErrNotFound), http.StatusNotFound},
		{"conflict", fmt.Errorf("insert: %w", store.ErrConflict), http.StatusConflict},
		{"bad read policy", fmt.Errorf("%w %q", store.ErrInvalidReadPolicy, "bogus"), http.StatusBadRequest},
		{"bad edit policy", fmt.Errorf("%w %q", store.ErrInvalidEditPolicy, "bogus"), http.StatusBadRequest},
		{"bad link mode", fmt.Errorf("%w %q", store.ErrInvalidLinkMode, "proxy"), http.StatusBadRequest},
		{"bad namespace", slug.ErrInvalidNamespace, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rr := httptest.NewRecorder()
		h.writeStoreError(rr, tc.err)
		if rr.Code != tc.want {
			t.Errorf("%s: code = %d, want %d (body=%s)", tc.name, rr.Code, tc.want, rr.Body.String())
		}
	}
}
