package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Exercise the actual HTTP routes without touching any installed VERMON database.
// This adapter verifies request/response wiring, not MySQL SQL syntax.
type flowStore struct {
	driver.Conn
	key        []byte
	secret     []byte
	payload    string
	touches    int
	sessionKey []byte
	lifetime   int64
}
type flowConnector struct{ store *flowStore }

func (c flowConnector) Connect(context.Context) (driver.Conn, error) { return c.store, nil }
func (c flowConnector) Driver() driver.Driver                        { return nil }
func (c *flowStore) Close() error                                    { return nil }

type flowTx struct{}

func (flowTx) Commit() error                   { return nil }
func (flowTx) Rollback() error                 { return nil }
func (c *flowStore) Begin() (driver.Tx, error) { return flowTx{}, nil }

type flowRow struct {
	values []driver.Value
	done   bool
}

func (r *flowRow) Columns() []string { return make([]string, len(r.values)) }
func (r *flowRow) Close() error      { return nil }
func (r *flowRow) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	copy(dest, r.values)
	r.done = true
	return nil
}
func row(values ...driver.Value) (driver.Rows, error) { return &flowRow{values: values}, nil }
func (c *flowStore) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	switch {
	case strings.HasPrefix(q, "INSERT INTO remote_config"), strings.HasPrefix(q, "UPDATE remote_config"):
		c.secret = bytes.Clone(args[0].Value.([]byte))
	case strings.HasPrefix(q, "INSERT INTO sessions"):
		c.sessionKey = bytes.Clone(args[0].Value.([]byte))
		c.lifetime = args[1].Value.(int64)
	case strings.HasPrefix(q, "INSERT INTO servers"):
		c.key = args[2].Value.([]byte)
	case strings.HasPrefix(q, "INSERT INTO telemetry"):
		c.payload = args[1].Value.(string)
	case strings.HasPrefix(q, "UPDATE sessions"):
		c.touches++
	case strings.HasPrefix(q, "UPDATE servers"), strings.HasPrefix(q, "INSERT INTO audit"):
	default:
		return nil, fmt.Errorf("unknown statement %s", q)
	}
	return driver.RowsAffected(1), nil
}
func (c *flowStore) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	switch {
	case strings.Contains(q, "COUNT(*) FROM sessions"):
		if len(args) > 0 && !bytes.Equal(args[0].Value.([]byte), sessionHash("test-session")) {
			return row(int64(0))
		}
		return row(int64(1))
	case strings.HasPrefix(q, "SELECT secret FROM remote_config"):
		if len(c.secret) == 0 {
			return &flowRow{values: []driver.Value{nil}, done: true}, nil
		}
		return row(bytes.Clone(c.secret))
	case strings.HasPrefix(q, "SELECT token_hash"):
		return row(c.key)
	case strings.Contains(q, "JSON_EXTRACT"):
		var p map[string]json.RawMessage
		if err := json.Unmarshal([]byte(c.payload), &p); err != nil {
			return nil, err
		}
		return row("Demo", true, "2026-12-01T00:00:00Z", []byte(p["services"]))
	case strings.HasPrefix(q, "SELECT name,"):
		return row("Demo", true, "2026-12-01T00:00:00Z", c.payload)
	case strings.HasPrefix(q, "SELECT payload"):
		return row(c.payload)
	case strings.HasPrefix(q, "SELECT kind,message"):
		return row("Audit", "server.registered", int64(1796083200))
	case strings.HasPrefix(q, "SELECT s.id,"):
		return row("demo", c.payload, nil)
	}
	return nil, fmt.Errorf("unexpected query %s", q)
}
func TestMonitoringFlow(t *testing.T) {
	oldDB, oldOrigin, oldVault := db, publicOrigin, vault
	store := &flowStore{}
	db = sql.OpenDB(flowConnector{store})
	publicOrigin = "https://test.ts.net"
	defer func() { db.Close(); db, publicOrigin, vault = oldDB, oldOrigin, oldVault }()
	t.Setenv("VERMON_VAULT_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("VERMON_TELEGRAM_TOKEN", "")
	t.Setenv("VERMON_FCM_ACCESS_TOKEN", "")
	h := routes()
	call := func(method, path, data, agentToken string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(data))
		if agentToken != "" {
			req.Header.Set("Authorization", "Bearer "+agentToken)
		} else {
			req.Header.Set("Origin", publicOrigin)
			if path != "auth/session" {
				req.AddCookie(&http.Cookie{Name: "__Host-vermon_session", Value: "test-session"})
			}
			if method == "GET" {
				req.Header.Set("X-Vermon-Poll", "1")
			}
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	call("GET", "auth/session", "", "", 401)
	var registered map[string]string
	if err := json.Unmarshal([]byte(call("POST", "servers", `{"name":"Demo","agent_id":"demo"}`, "", 201)), &registered); err != nil || registered["token"] == "" {
		t.Fatal(err)
	}
	payload := `{"agent_id":"demo","hostname":"demo-host","tailnet_ip":"100.64.0.1","memory":"MemTotal: 100 kB\nMemAvailable: 20 kB","services":{"ok":true,"output":"nginx.service loaded active running Web server"},"processes":{"ok":true,"output":"12 app 1.0 2.0 worker"},"listening_ports":{"ok":true,"output":"tcp LISTEN 0 128 127.0.0.1:80 0.0.0.0:*"}}`
	call("POST", "agent/telemetry", payload, "wrong", 401)
	if store.payload != "" {
		t.Fatal("unauthorized telemetry stored")
	}
	call("POST", "agent/telemetry", payload, registered["token"], 202)
	count := store.touches
	for path, want := range map[string]string{"fleet/resources": "100.64.0.1", "servers/demo/services": "nginx.service", "servers/demo/overview": "demo-host", "servers/demo/monitor/processes": "worker", "servers/demo/monitor/security": "127.0.0.1:80", "workspace": "sessions"} {
		if got := call("GET", path, "", "", 200); !strings.Contains(got, want) {
			t.Errorf("%s missing %s: %s", path, want, got)
		}
	}
	if store.touches != count {
		t.Fatal("passive refresh extended login")
	}
	if got := strings.TrimSpace(call("POST", "notifications/test", "{}", "", 200)); got != "{}" {
		t.Fatal(got)
	}
}

func TestFixedSessionLifetime(t *testing.T) {
	old := db
	store := &flowStore{}
	db = sql.OpenDB(flowConnector{store})
	defer func() { db.Close(); db = old }()
	w := httptest.NewRecorder()
	issueSession(w, httptest.NewRequest("POST", "/api/v1/auth/login", nil))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != 259200 || store.lifetime != 259200 {
		t.Fatal("login must last three days in browser and database")
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || !bytes.Equal(store.sessionKey, sessionHash(cookie.Value)) || bytes.Equal(store.sessionKey, hash(cookie.Value)) {
		t.Fatal("session protections or legacy token isolation lost")
	}
	if strings.Contains(sessionCheckSQL, "last_seen") || !strings.Contains(sessionCheckSQL, "expires_at>UTC_TIMESTAMP(6)") {
		t.Fatal("only absolute expiry should limit an unrevoked session")
	}
}
