package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	_ "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/argon2"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var db *sql.DB
var adminHash []byte
var idRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }
func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func out(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, s int, m string) { out(w, s, map[string]string{"error": m}) }
func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	d := json.NewDecoder(r.Body)
	if d.Decode(v) != nil {
		fail(w, 400, "invalid JSON")
		return false
	}
	return true
}

// Background monitoring must still validate the session, but cannot extend it.
func passiveFleetRead(r *http.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("X-Vermon-Poll") != "1" {
		return false
	}
	if r.Pattern == "GET /api/v1/servers/{id}/monitor/{view}" || r.Pattern == "GET /api/v1/servers/{id}/overview" || r.Pattern == "GET /api/v1/servers/{id}/services" {
		return true
	}
	switch r.URL.Path {
	case "/api/v1/servers", "/api/v1/fleet/resources", "/api/v1/fleet/history", "/api/v1/audit", "/api/v1/alerts", "/api/v1/workspace":
		return true
	}
	return false
}

func auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var n int
		e := db.QueryRowContext(r.Context(), sessionCheckSQL, sessionHash(sessionToken(r))).Scan(&n)
		if e != nil {
			fail(w, 503, "database unavailable")
			return
		}
		if n != 1 {
			fail(w, 401, "unauthorized")
			return
		}
		if !passiveFleetRead(r) {
			if _, e := db.ExecContext(r.Context(), "UPDATE sessions SET last_seen=UTC_TIMESTAMP(6) WHERE token_hash=?", sessionHash(sessionToken(r))); e != nil {
				fail(w, 503, "database unavailable")
				return
			}
		}
		next(w, r)
	}
}
func login(w http.ResponseWriter, r *http.Request) {
	if !loginAllowed() {
		fail(w, 429, "try later")
		return
	}
	var p struct {
		Password string `json:"password"`
		OTP      string `json:"otp"`
	}
	if !decode(w, r, &p) {
		return
	}
	if subtle.ConstantTimeCompare(argon2.IDKey([]byte(p.Password), adminSalt, 3, 64*1024, 2, 32), adminHash) != 1 {
		fail(w, 401, "invalid credentials")
		return
	}
	if !checkOTP(p.OTP) {
		fail(w, 401, "invalid OTP")
		return
	}
	issueSession(w, r)
}

func issueSession(w http.ResponseWriter, r *http.Request) {
	t := token()
	_, e := db.ExecContext(r.Context(), "INSERT INTO sessions(token_hash,expires_at,last_seen) VALUES (?,UTC_TIMESTAMP(6)+INTERVAL ? SECOND,UTC_TIMESTAMP(6))", sessionHash(t), sessionSeconds)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "__Host-vermon_session", Value: t, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: sessionSeconds})
	out(w, 200, map[string]bool{"ok": true})
}
func create(w http.ResponseWriter, r *http.Request) {
	var p struct {
		ID   string `json:"agent_id"`
		Name string `json:"name"`
	}
	if !decode(w, r, &p) {
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == "" {
		p.ID = "vps-" + token()[:16]
	}
	if !idRE.MatchString(p.ID) || len(p.Name) == 0 || len(p.Name) > 255 {
		fail(w, 400, "invalid agent_id or name")
		return
	}
	t := token()
	_, e := db.ExecContext(r.Context(), "INSERT INTO servers(id,name,token_hash) VALUES(?,?,?)", p.ID, p.Name, hash(t))
	if e != nil {
		fail(w, 409, "cannot create server")
		return
	}
	r.SetPathValue("id", p.ID)
	audit(r, "server.registered")
	out(w, 201, map[string]string{"agent_id": p.ID, "token": t})
}
func ingest(w http.ResponseWriter, r *http.Request) {
	var p json.RawMessage
	if !decode(w, r, &p) {
		return
	}
	var meta struct {
		ID string `json:"agent_id"`
	}
	if json.Unmarshal(p, &meta) != nil || !idRE.MatchString(meta.ID) {
		fail(w, 400, "invalid agent_id")
		return
	}
	tx, e := db.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()
	var h []byte
	e = tx.QueryRowContext(r.Context(), "SELECT token_hash FROM servers WHERE id=? FOR UPDATE", meta.ID).Scan(&h)
	if errors.Is(e, sql.ErrNoRows) {
		fail(w, 401, "unauthorized")
		return
	}
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	if subtle.ConstantTimeCompare(h, hash(bearer(r))) != 1 {
		fail(w, 401, "unauthorized")
		return
	}
	_, e = tx.ExecContext(r.Context(), "INSERT INTO telemetry(server_id,payload) VALUES(?,?)", meta.ID, string(p))
	if e == nil {
		_, e = tx.ExecContext(r.Context(), "UPDATE servers SET last_seen=UTC_TIMESTAMP(6) WHERE id=?", meta.ID)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	out(w, 202, map[string]bool{"accepted": true})
}
func servers(w http.ResponseWriter, r *http.Request) {
	rows, e := db.QueryContext(r.Context(), "SELECT id,name,DATE_FORMAT(last_seen,'%Y-%m-%dT%H:%i:%sZ'),COALESCE(last_seen>UTC_TIMESTAMP()-INTERVAL 90 SECOND,0) FROM servers ORDER BY name")
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer rows.Close()
	a := []any{}
	for rows.Next() {
		var id, n string
		var seen sql.NullString
		var online bool
		if rows.Scan(&id, &n, &seen, &online) != nil {
			fail(w, 500, "scan failed")
			return
		}
		var last any
		if seen.Valid {
			last = seen.String
		}
		a = append(a, map[string]any{"id": id, "name": n, "last_seen": last, "online": online})
	}
	if rows.Err() != nil {
		fail(w, 503, "database unavailable")
		return
	}
	out(w, 200, a)
}
func metrics(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	if r.PathValue("mode") == "latest" {
		limit = 1
	}
	rows, e := db.QueryContext(r.Context(), "SELECT id,DATE_FORMAT(TIMESTAMPADD(SECOND,TIMESTAMPDIFF(SECOND,NOW(),UTC_TIMESTAMP()),received_at),'%Y-%m-%dT%H:%i:%sZ'),payload FROM telemetry WHERE server_id=? ORDER BY id DESC LIMIT ?", r.PathValue("id"), limit)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer rows.Close()
	a := []any{}
	for rows.Next() {
		var id int64
		var t string
		var p []byte
		if rows.Scan(&id, &t, &p) != nil {
			fail(w, 500, "scan failed")
			return
		}
		a = append(a, map[string]any{"id": id, "received_at": t, "payload": json.RawMessage(p)})
	}
	if rows.Err() != nil {
		fail(w, 503, "database unavailable")
		return
	}
	out(w, 200, a)
}
func centralAddress(port string) (string, error) {
	if port == "" {
		port = "8080"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1024 || n > 65535 || strconv.Itoa(n) != port {
		return "", errors.New("VERMON_PORT must be an integer from 1024 to 65535")
	}
	return "127.0.0.1:" + port, nil
}

func main() {
	addr, err := centralAddress(os.Getenv("VERMON_PORT"))
	if err != nil {
		log.Fatal(err)
	}
	pw := os.Getenv("VERMON_ADMIN_PASSWORD")
	if len(pw) < 24 {
		log.Fatal("VERMON_ADMIN_PASSWORD must be at least 24 characters")
	}
	adminSalt = make([]byte, 16)
	if _, e := rand.Read(adminSalt); e != nil {
		log.Fatal(e)
	}
	adminHash = argon2.IDKey([]byte(pw), adminSalt, 3, 64*1024, 2, 32)
	os.Unsetenv("VERMON_ADMIN_PASSWORD")
	if !validTOTPSecret() {
		log.Fatal("TOTP required")
	}
	if _, e := base64.StdEncoding.DecodeString(os.Getenv("VERMON_VAULT_KEY")); e != nil {
		log.Fatal("invalid vault key")
	}
	initOrigin()
	var e error
	db, e = sql.Open("mysql", os.Getenv("VERMON_MYSQL_DSN"))
	if e != nil {
		log.Fatal(e)
	}
	db.SetMaxOpenConns(20)
	db.SetConnMaxLifetime(5 * time.Minute)
	ctx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	if db.PingContext(ctx) != nil {
		log.Fatal("MySQL unavailable")
	}
	handler := routes()
	go cleanup()
	go pollAlerts()
	s := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(s.ListenAndServe())
}

func routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if db.PingContext(r.Context()) != nil {
			fail(w, 503, "database unavailable")
			return
		}
		out(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("POST /api/v1/auth/login", login)
	m.HandleFunc("POST /api/v1/auth/logout", auth(func(w http.ResponseWriter, r *http.Request) {
		_, e := db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash=?", sessionHash(sessionToken(r)))
		if e != nil {
			fail(w, 503, "database unavailable")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "__Host-vermon_session", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		out(w, 200, map[string]bool{"ok": true})
	}))
	m.HandleFunc("POST /api/v1/agent/telemetry", ingest)
	m.HandleFunc("POST /api/v1/servers/{id}/installer", auth(installerDownload))
	m.HandleFunc("POST /api/v1/agent/setup/{id}", enrollVPS)
	m.HandleFunc("GET /api/v1/workspace", auth(workspaceStatus))
	m.HandleFunc("GET /api/v1/servers/{id}/remote", auth(connectionStatus))
	m.HandleFunc("GET /api/v1/servers/{id}/monitor/{view}", auth(monitorSnapshot))
	m.HandleFunc("GET /api/v1/servers", auth(servers))
	m.HandleFunc("POST /api/v1/servers", auth(create))
	m.HandleFunc("GET /api/v1/servers/{id}/overview", auth(serverOverview))
	m.HandleFunc("GET /api/v1/servers/{id}/services", auth(serverServices))
	m.HandleFunc("GET /api/v1/servers/{id}/metrics/{mode}", auth(metrics))
	register(m)
	registerWeb(m)
	registerSecurity(m)
	return protect(m)
}
