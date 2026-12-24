package main

import (
	"database/sql"
	"encoding/json"
	"golang.org/x/crypto/ssh"
	"net/http"
	"os"
	"time"
)

// Each view receives just the subset of agent output it displays.
func monitorSnapshot(w http.ResponseWriter, r *http.Request) {
	var name string
	var online bool
	var last sql.NullString
	var raw []byte
	err := db.QueryRowContext(r.Context(), `SELECT name,COALESCE(last_seen>UTC_TIMESTAMP()-INTERVAL 90 SECOND,0),
 DATE_FORMAT(last_seen,'%Y-%m-%dT%H:%i:%sZ'),
 (SELECT payload FROM telemetry WHERE server_id=s.id ORDER BY received_at DESC,id DESC LIMIT 1)
 FROM servers s WHERE s.id=?`, r.PathValue("id")).Scan(&name, &online, &last, &raw)
	if err == sql.ErrNoRows {
		fail(w, 404, "Server not found")
		return
	}
	if err != nil {
		fail(w, 503, "Agent report unavailable")
		return
	}
	var data map[string]json.RawMessage
	if len(raw) > 0 && json.Unmarshal(raw, &data) != nil {
		fail(w, 502, "Invalid agent report")
		return
	}
	fields := []string{"processes", "load"}
	if r.PathValue("view") == "security" {
		fields = []string{"firewall_service", "fail2ban_service", "listening_ports", "ssh_events", "login_history", "connections"}
	} else if r.PathValue("view") != "processes" {
		fail(w, 404, "Unknown view")
		return
	}
	result := map[string]any{"online": online, "name": name, "last_seen": last.String}
	for _, field := range fields {
		result[field] = data[field]
	}
	out(w, 200, result)
}

func channelStatus() map[string]bool {
	return map[string]bool{
		"Telegram": os.Getenv("VERMON_TELEGRAM_TOKEN") != "" && os.Getenv("VERMON_TELEGRAM_CHAT_ID") != "",
		"FCM":      os.Getenv("VERMON_FCM_ACCESS_TOKEN") != "" && os.Getenv("VERMON_FCM_PROJECT") != "" && os.Getenv("VERMON_FCM_DEVICE_TOKEN") != "",
	}
}

func workspaceStatus(w http.ResponseWriter, r *http.Request) {
	var sessions int
	if db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM sessions WHERE expires_at>UTC_TIMESTAMP(6) AND last_seen>UTC_TIMESTAMP(6)-INTERVAL 15 MINUTE").Scan(&sessions) != nil {
		fail(w, 503, "Session count unavailable")
		return
	}
	out(w, 200, map[string]any{"sessions": sessions, "channels": channelStatus(), "origin": publicOrigin})
}

func connectionStatus(w http.ResponseWriter, r *http.Request) {
	p, err := loadConfig(r.Context(), r.PathValue("id"))
	if err != nil && err != sql.ErrNoRows {
		fail(w, 503, "Cannot read saved settings. Check the vault key.")
		return
	}
	out(w, 200, map[string]any{"host_key_type": p.HostKeyType, "host": p.Host, "port": p.Port, "fingerprint": p.Fingerprint, "ssh_user": p.username(), "start_dir": p.StartDir, "service_key": p.TerminalKey != "", "terminal": p.workspace().TerminalKey != "", "database": p.DatabaseKey != "", "db_auth": p.DBAuth, "db_user": p.DBUser, "allowed": allowedHost(p.Host)})
}

func checkRemote(w http.ResponseWriter, r *http.Request) {
	p, err := loadConfig(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, 404, "Save the connection first.")
		return
	}
	mode := r.URL.Query().Get("mode")
	database := mode == "database"
	unit, verb := r.URL.Query().Get("unit"), r.URL.Query().Get("action")
	if mode == "service" && !validServiceControl(unit, verb) {
		fail(w, 400, "Select a valid .service unit and action.")
		return
	}
	if mode == "terminal" {
		p = p.workspace()
	} else {
		p = p.serviceAccount()
	}
	c, err := connect(r.Context(), p, database)
	if err != nil {
		fail(w, 502, sshHint(p, database, err))
		return
	}
	defer c.Close()
	timer := time.AfterFunc(10*time.Second, func() { c.Close() })
	defer timer.Stop()
	if !database {
		session, e := c.NewSession()
		if e != nil {
			fail(w, 502, "SSH login succeeded but the account cannot open a session.")
			return
		}
		defer session.Close()
		if mode == "service" {
			if session.Run("sudo -n -l -- /usr/bin/systemctl "+verb+" "+unit) != nil {
				fail(w, 403, "SSH works. Cannot confirm passwordless sudo for "+verb+" "+unit+". Check the target service allowlist.")
				return
			}
			out(w, 200, true)
			return
		}
		if session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}) != nil {
			fail(w, 502, "SSH login succeeded but PTY allocation failed. Check PermitTTY and the account key restrictions.")
			return
		}
		if p.StartDir != "" && session.Run(startDirectoryCommand(p.StartDir)) != nil {
			fail(w, 409, "SSH works but the starting directory is unavailable. Check the path and permissions.")
			return
		}
	}
	if database {
		d, err := openDatabase(c, p, "")
		if err != nil {
			fail(w, 400, "Invalid MySQL configuration")
			return
		}
		defer d.Close()
		var account string
		if err = d.QueryRowContext(r.Context(), "SELECT CURRENT_USER()").Scan(&account); err != nil {
			fail(w, 502, databaseHint(p, err))
			return
		}
		if p.DBAuth == "socket" && account != socketAccount+"@localhost" {
			fail(w, 403, "Unexpected MySQL socket identity")
			return
		}
		out(w, 200, map[string]string{"account": account})
		return
	}
	out(w, 200, true)
}
