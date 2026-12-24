package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

func sendAlert(message string) map[string]bool {
	result := map[string]bool{}
	configured := channelStatus()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(url string, p any, auth string) bool {
		b, _ := json.Marshal(p)
		r, e := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
		if e != nil {
			return false
		}
		r.Header.Set("Content-Type", "application/json")
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		res, e := client.Do(r)
		if e == nil {
			res.Body.Close()
			return res.StatusCode >= 200 && res.StatusCode < 300
		}
		return false
	}
	if t := os.Getenv("VERMON_TELEGRAM_TOKEN"); configured["Telegram"] {
		result["Telegram"] = send("https://api.telegram.org/bot"+t+"/sendMessage", map[string]string{"chat_id": os.Getenv("VERMON_TELEGRAM_CHAT_ID"), "text": message}, "")
	}
	if t := os.Getenv("VERMON_FCM_ACCESS_TOKEN"); configured["FCM"] {
		result["FCM"] = send("https://fcm.googleapis.com/v1/projects/"+os.Getenv("VERMON_FCM_PROJECT")+"/messages:send", map[string]any{"message": map[string]any{"token": os.Getenv("VERMON_FCM_DEVICE_TOKEN"), "notification": map[string]string{"title": "VERMON", "body": message}}}, t)
	}
	return result
}
func checkAlerts() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, e := db.QueryContext(ctx, "SELECT id,name,COALESCE(last_seen>UTC_TIMESTAMP()-INTERVAL 90 SECOND,0) FROM servers WHERE last_seen IS NOT NULL")
	if e != nil {
		return
	}
	type state struct {
		id, name string
		online   bool
	}
	var a []state
	for rows.Next() {
		var s state
		if rows.Scan(&s.id, &s.name, &s.online) == nil {
			a = append(a, s)
		}
	}
	rows.Close()
	for _, s := range a {
		var old bool
		e := db.QueryRowContext(ctx, "SELECT online FROM alert_state WHERE server_id=?", s.id).Scan(&old)
		if e != nil && e != sql.ErrNoRows {
			continue
		}
		if e == nil && old == s.online {
			continue
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			continue
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO alert_state VALUES (?,?) ON DUPLICATE KEY UPDATE online=VALUES(online)", s.id, s.online)
		kind := "offline"
		if s.online {
			kind = "online"
		}
		msg := fmt.Sprintf("%s: %s", s.name, kind)
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO alerts(server_id,kind,message) VALUES (?,?,?)", s.id, kind, msg)
		}
		if e != nil {
			tx.Rollback()
			continue
		}
		if tx.Commit() == nil {
			go sendAlert(msg)
		}
	}
}
func pollAlerts() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		checkAlerts()
	}
}
func registerAlerts(m *http.ServeMux) {
	for _, kind := range []string{"alerts", "audit"} {
		k := kind
		m.HandleFunc("GET /api/v1/"+k, auth(func(w http.ResponseWriter, r *http.Request) {
			q := "SELECT id,server_id,action,DATE_FORMAT(TIMESTAMPADD(SECOND,TIMESTAMPDIFF(SECOND,NOW(),UTC_TIMESTAMP()),created_at),'%Y-%m-%dT%H:%i:%sZ') FROM audit ORDER BY id DESC LIMIT 200"
			if k == "alerts" {
				q = "SELECT id,server_id,CONCAT(kind,': ',message),DATE_FORMAT(TIMESTAMPADD(SECOND,TIMESTAMPDIFF(SECOND,NOW(),UTC_TIMESTAMP()),created_at),'%Y-%m-%dT%H:%i:%sZ') FROM alerts ORDER BY id DESC LIMIT 200"
			}
			rows, e := db.QueryContext(r.Context(), q)
			if e != nil {
				fail(w, 503, "database unavailable")
				return
			}
			defer rows.Close()
			a := []any{}
			for rows.Next() {
				var id int64
				var server sql.NullString
				var action, at string
				if rows.Scan(&id, &server, &action, &at) == nil {
					a = append(a, map[string]any{"id": id, "server_id": server.String, "message": action, "created_at": at})
				}
			}
			if rows.Err() != nil {
				fail(w, 503, "Cannot load events")
				return
			}
			out(w, 200, a)
		}))
	}
	m.HandleFunc("POST /api/v1/notifications/test", auth(func(w http.ResponseWriter, r *http.Request) {
		result := sendAlert("VERMON test notification")
		audit(r, "notification.test")
		out(w, 200, result)
	}))
	m.HandleFunc("GET /api/v1/fleet", auth(servers))
	m.HandleFunc("GET /api/v1/fleet/resources", auth(fleetResources))
	m.HandleFunc("GET /api/v1/fleet/history", auth(fleetHistory))
	m.HandleFunc("PATCH /api/v1/servers/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Name string }
		if !decode(w, r, &p) {
			return
		}
		if strings.TrimSpace(p.Name) == "" || len(p.Name) > 255 {
			fail(w, 400, "invalid name")
			return
		}
		_, e := db.ExecContext(r.Context(), "UPDATE servers SET name=? WHERE id=?", p.Name, r.PathValue("id"))
		if e != nil {
			fail(w, 503, "update failed")
			return
		}
		audit(r, "server.renamed")
		out(w, 200, true)
	}))
	m.HandleFunc("DELETE /api/v1/servers/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("confirm") != "true" {
			fail(w, 400, "confirmation required")
			return
		}
		_, e := db.ExecContext(r.Context(), "DELETE FROM servers WHERE id=?", r.PathValue("id"))
		if e != nil {
			fail(w, 503, "delete failed")
			return
		}
		audit(r, "server.removed")
		out(w, 200, true)
	}))
}
