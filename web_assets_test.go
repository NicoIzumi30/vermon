package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestVueAssets(t *testing.T) {
	m := http.NewServeMux()
	registerWeb(m)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		protect(m).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	html := get("/")
	if html.Header().Get("Cache-Control") != "no-store" || strings.Contains(html.Body.String(), "Terminal-") {
		t.Fatal("Unexpected initial asset policy")
	}
	entry := regexp.MustCompile(`/static/assets/index-[A-Za-z0-9_-]+\.js`).FindString(html.Body.String())
	if entry == "" {
		t.Fatal("No Vite entry for update.sh")
	}
	files, err := fs.Glob(assets, "web/static/assets/*")
	if err != nil || len(files) == 0 {
		t.Fatal("Missing frontend build", err)
	}
	found, terminal := false, false
	for _, file := range files {
		path := strings.TrimPrefix(file, "web")
		found = found || path == entry
		w := get(path)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") || w.Body.Len() == 0 {
			t.Fatalf("Cannot load asset %s", path)
		}
		if strings.Contains(path, "/Terminal-") && strings.HasSuffix(path, ".js") {
			terminal = true
			if strings.Count(w.Body.String(), "script[nonce]") != 2 {
				t.Fatal("Missing terminal CSP nonce handling")
			}
		}
	}
	if !found || !terminal {
		t.Fatal("Missing entry or separate terminal bundle")
	}
	if w := get("/static/assets/missing.js"); w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("Missing assets must not be cached")
	}
}
