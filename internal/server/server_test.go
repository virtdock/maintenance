package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/virtdock/maintenance/internal/rollout"
	"github.com/virtdock/maintenance/internal/updates"
)

func userHdr(role string) string {
	b, _ := json.Marshal(User{ID: "local:x", Login: "x", Role: role})
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestAuth(t *testing.T) {
	upd := updates.NewService(nil)
	runs, err := rollout.NewManager(nil, upd, upd.Sim, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, upd, runs, "s3cret", "test").Handler()

	cases := []struct {
		name, method, path, secret, role string
		want                             int
	}{
		{"no secret", "GET", "/healthz", "", "", http.StatusForbidden},
		{"wrong secret", "GET", "/runs", "nope", "admin", http.StatusForbidden},
		{"health", "GET", "/healthz", "s3cret", "", http.StatusOK},
		{"not signed in", "GET", "/runs", "s3cret", "", http.StatusUnauthorized},
		{"viewer reads", "GET", "/runs", "s3cret", "viewer", http.StatusOK},
		{"viewer can't start", "POST", "/runs", "s3cret", "viewer", http.StatusForbidden},
		{"operator can't check", "POST", "/check", "s3cret", "operator", http.StatusForbidden},
		{"pending can't read", "GET", "/runs", "s3cret", "pending", http.StatusForbidden},
		{"admin acts", "POST", "/runs/none/abort", "s3cret", "admin", http.StatusConflict},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		if c.secret != "" {
			req.Header.Set(secretHeader, c.secret)
		}
		if c.role != "" {
			req.Header.Set(userHeader, userHdr(c.role))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %s %s = %d, want %d (%s)", c.name, c.method, c.path, rec.Code, c.want, rec.Body)
		}
	}
}
