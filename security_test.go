package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestAllowedHost(t *testing.T) {
	t.Setenv("VERMON_ALLOWED_SSH_IPS", "100.64.1.2, 100.65.2.3")
	for _, x := range []string{"127.0.0.1", "169.254.169.254", "100.64.1.3", "example.com", "::1"} {
		if allowedHost(x) {
			t.Fatal(x)
		}
	}
	if !allowedHost("100.64.1.2") {
		t.Fatal("allowlist")
	}
}
func TestOrigin(t *testing.T) {
	publicOrigin = "https://vermon.test.ts.net"
	h := protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, origin := range []string{"", "https://evil.test", publicOrigin} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 403
		if origin == publicOrigin {
			want = 204
		}
		if w.Code != want {
			t.Fatal(origin, w.Code)
		}
	}
}

func TestTerminalStylePolicy(t *testing.T) {
	m := http.NewServeMux()
	registerWeb(m)
	var previous string
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		protect(m).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		policy := w.Header().Get("Content-Security-Policy")
		nonce := regexp.MustCompile(`nonce="([a-f0-9]+)"`).FindStringSubmatch(w.Body.String())
		if len(nonce) != 2 || nonce[1] == previous || !strings.Contains(policy, "'nonce-"+nonce[1]+"'") || strings.Contains(policy, "unsafe-inline") {
			t.Fatal("Invalid style policy")
		}
		previous = nonce[1]
	}
}
