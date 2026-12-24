package main

import (
	"context"
	"encoding/base32"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	sessionLifetime  = 24 * time.Hour
	sessionSeconds   = int(sessionLifetime / time.Second)
	activeSessionSQL = "expires_at>UTC_TIMESTAMP(6)"
	sessionCheckSQL  = "SELECT COUNT(*) FROM sessions WHERE token_hash=? AND " + activeSessionSQL
)

// Keep cookies expired under the former idle policy from becoming valid again.
func sessionHash(token string) []byte { return hash("vermon/session/v2/" + token) }

func validTOTPSecret() bool {
	b, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(os.Getenv("VERMON_TOTP_SECRET")))
	return e == nil && len(b) >= 20
}
func watchSession(r *http.Request, closeFn func()) func() {
	ctx, cancel := context.WithCancel(r.Context())
	t := sessionToken(r)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				var n int
				q, c := context.WithTimeout(ctx, 2*time.Second)
				e := db.QueryRowContext(q, sessionCheckSQL, sessionHash(t)).Scan(&n)
				c()
				if e != nil || n != 1 {
					closeFn()
					return
				}
			}
		}
	}()
	return cancel
}
func registerSecurity(m *http.ServeMux) {
	m.HandleFunc("POST /api/v1/auth/revoke-all", auth(func(w http.ResponseWriter, r *http.Request) {
		if _, e := db.ExecContext(r.Context(), "DELETE FROM sessions"); e != nil {
			fail(w, 503, "database unavailable")
			return
		}
		audit(r, "sessions.revoke_all")
		out(w, 200, true)
	}))
}
func cleanup() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		db.Exec("DELETE FROM sessions WHERE expires_at<=UTC_TIMESTAMP(6)")
		db.Exec("DELETE FROM otp_used WHERE step<?", time.Now().Unix()/30-10)
		db.Exec("DELETE FROM telemetry WHERE received_at<UTC_TIMESTAMP()-INTERVAL 30 DAY LIMIT 10000")
		<-t.C
	}
}
