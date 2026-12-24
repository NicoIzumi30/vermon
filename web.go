package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
)

//go:embed web/static
var assets embed.FS
var publicOrigin string
var adminSalt []byte

func initOrigin() {
	publicOrigin = os.Getenv("VERMON_ORIGIN")
	u, e := url.Parse(publicOrigin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Hostname(), ".ts.net") {
		log.Fatal("VERMON_ORIGIN must be https://hostname.tailnet.ts.net")
	}
}
func sessionToken(r *http.Request) string {
	c, e := r.Cookie("__Host-vermon_session")
	if e != nil {
		return ""
	}
	return c.Value
}

type styleNonceKey struct{}

func protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		stylePolicy := "style-src 'self'"
		if r.URL.Path == "/" {
			nonce := token()
			stylePolicy += " 'nonce-" + nonce + "'"
			r = r.WithContext(context.WithValue(r.Context(), styleNonceKey{}, nonce))
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; "+stylePolicy+"; connect-src 'self' "+strings.Replace(publicOrigin, "https://", "wss://", 1)+"; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/v1/agent/telemetry" && r.Header.Get("Origin") != publicOrigin {
			fail(w, 403, "origin rejected")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func registerWeb(m *http.ServeMux) {
	sub, _ := fs.Sub(assets, "web/static")
	files := http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
	m.HandleFunc("GET /static/assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !fs.ValidPath(name) || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		if info, err := fs.Stat(sub, "assets/"+name); err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
	m.HandleFunc("GET /static/index.html", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusTemporaryRedirect) })
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := assets.ReadFile("web/static/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		nonce, _ := r.Context().Value(styleNonceKey{}).(string)
		w.Write([]byte(strings.Replace(string(b), "<script ", `<script nonce="`+nonce+`" `, 1)))
	})
	m.HandleFunc("GET /api/v1/auth/session", auth(func(w http.ResponseWriter, r *http.Request) { out(w, 200, map[string]bool{"ok": true}) }))
}
