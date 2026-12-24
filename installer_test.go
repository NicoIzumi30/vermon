package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestInstallerFlow(t *testing.T) {
	oldDB, oldOrigin, oldVault := db, publicOrigin, vault
	store := &flowStore{}
	db = sql.OpenDB(flowConnector{store})
	publicOrigin = "https://test.ts.net"
	defer func() { db.Close(); db, publicOrigin, vault = oldDB, oldOrigin, oldVault }()
	t.Setenv("VERMON_VAULT_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("VERMON_ALLOWED_SSH_IPS", "100.64.1.1")
	h := routes()
	call := func(path string, body any, session bool, want int) string {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(b))
		req.Header.Set("Origin", publicOrigin)
		if session {
			req.AddCookie(&http.Cookie{Name: "__Host-vermon_session", Value: "test-session"})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	var reg map[string]string
	json.Unmarshal([]byte(call("servers", map[string]string{"name": "Test"}, true, 201)), &reg)
	id := reg["agent_id"]
	if !idRE.MatchString(id) || !strings.HasPrefix(id, "vps-") {
		t.Fatal("missing generated ID")
	}
	path := "servers/" + id + "/installer"
	call(path, reg, false, 401)
	call(path, map[string]string{"token": "wrong"}, true, 400)
	var github map[string]string
	if err := json.Unmarshal([]byte(call(path+"?format=github", reg, true, 200)), &github); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(github["code"])
	fields := strings.Split(string(decoded), "\n")
	if err != nil || len(fields) != 5 || fields[0] != publicOrigin || fields[1] != id || fields[2] != reg["token"] || !validInstallerTicket(id, fields[3]) {
		t.Fatal("invalid GitHub setup code")
	}
	if strings.Contains(github["command"], reg["token"]) || !strings.Contains(github["command"], "raw.githubusercontent.com/NicoIzumi30/vermon/main/install-vps.sh") {
		t.Fatal("invalid command")
	}
	if err := exec.Command("bash", "-n", "-c", github["command"]).Run(); err != nil {
		t.Fatal(err)
	}
	script := call(path, reg, true, 200)
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(script, "VERMON_ARCHIVE")
	if len(parts) != 3 {
		t.Fatal("missing archive")
	}
	packed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(parts[1], "'")))
	if err != nil || !bytes.Equal(packed, installerArchive) {
		t.Fatal("incorrect archive")
	}
	archive, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"install-all.sh", "managed-keys.sh", "setup-root.sh", "setup-remote.sh", "setup-database-socket.sh", "vermon-agent-amd64", "vermon-agent-arm64"} {
		f, err := archive.Open("vermon-agent-v1/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	match := regexp.MustCompile(`'([a-zA-Z0-9_-]+)' > enrollment`).FindStringSubmatch(parts[2])
	if len(match) != 2 || !validInstallerTicket(id, match[1]) || validInstallerTicket("other", match[1]) || validInstallerTicket(id, installerTicket(id, time.Now().Add(-time.Minute))) {
		t.Fatal("ticket binding")
	}
	setup := "agent/setup/" + id
	body := map[string]any{"ticket": match[1], "host": "100.64.1.1", "fingerprint": "SHA256:" + strings.Repeat("A", 43)}
	call(setup, body, false, 401)
	call(setup+"?verify=1", body, false, 401)
	body["token"] = reg["token"]
	initial := call(setup, body, false, 200)
	body["database"] = true
	keys := call(setup, body, false, 200)
	if !strings.HasPrefix(keys, "true\nssh-ed25519 ") || !strings.HasPrefix(keys, initial) || strings.Count(keys, "ssh-ed25519 ") != 2 || strings.Contains(keys, "PRIVATE") || strings.Contains(keys, reg["token"]) {
		t.Fatal("unexpected key response")
	}
	if call(setup, body, false, 200) != keys {
		t.Fatal("key rotation on rerun")
	}
	p, e := loadConfig(context.Background(), id)
	if e != nil || p.TerminalKey == p.DatabaseKey || p.DBAuth != "socket" || p.DBUser != socketAccount {
		t.Fatal("invalid socket credentials")
	}
	body["root"] = true
	call(setup, body, false, 403)
	var privileged map[string]string
	if err := json.Unmarshal([]byte(call(path+"?format=github", map[string]bool{"root": true}, true, 200)), &privileged); err != nil {
		t.Fatal(err)
	}
	code, err := base64.StdEncoding.DecodeString(privileged["code"])
	if err != nil || !strings.Contains(privileged["command"], " --root)") {
		t.Fatal("missing explicit root command")
	}
	ticket := strings.Split(string(code), "\n")[3]
	if validInstallerTicket(id, ticket) || !validInstallerTicket("root/"+id, ticket) {
		t.Fatal("incorrect ticket scope")
	}
	body["ticket"] = ticket
	rootKeys := call(setup, body, false, 200)
	if !strings.HasPrefix(rootKeys, keys) || strings.Count(rootKeys, "ssh-ed25519 ") != 3 || call(setup, body, false, 200) != rootKeys {
		t.Fatal("root key must be separate and stable")
	}
	pending, err := loadConfig(context.Background(), id)
	if err != nil || pending.username() != defaultSSHUser || pending.PendingRoot == "" || pending.PendingRoot == pending.TerminalKey || pending.PendingRoot == pending.DatabaseKey {
		t.Fatal("workspace changed before verification")
	}
	body["ticket"] = match[1]
	body["root"] = false
	body["host"] = "100.64.1.2"
	call(setup, body, false, 409)
	call(setup+"?verify=1", body, false, 409)
	if strings.Contains(call(path, map[string]string{}, true, 200), reg["token"]) {
		t.Fatal("settings leaked original token")
	}
}

func TestInstallerManagedKeys(t *testing.T) {
	cmd := exec.Command("bash", "-euc", `
 source VERMON-Agent-v1.0/vermon-agent-v1/managed-keys.sh
 opts=no-agent-forwarding,no-port-forwarding,no-X11-forwarding
 personal="ssh-ed25519 PERSONAL laptop"
 custom="$opts ssh-ed25519 OTHER custom"
 before=$(printf '%s\n' "$personal" "$opts ssh-ed25519 OLD" "$custom")
 after=$(remote_keys 'ssh-ed25519 NEW' <<< "$before")
 expected=$(printf '%s\n' "$personal" "$custom" "$opts ssh-ed25519 NEW vermon-managed")
 [[ $after == "$expected" ]]
 [[ $(remote_keys 'ssh-ed25519 NEW' <<< "$after") == "$expected" ]]
 [[ $(remote_keys 'ssh-ed25519 SECOND' <<< "$after") == "${expected/NEW/SECOND}" ]]
 managed=$(root_keys 100.66.176.121 'ssh-ed25519 NEW' <<< "$personal")
 [[ $managed == "$personal"$'\n''from="100.66.176.121",restrict,pty ssh-ed25519 NEW vermon-root-workspace' ]]
 [[ $(root_keys 100.66.176.121 'ssh-ed25519 NEW' <<< "$managed") == "$managed" ]]
 [[ $(root_keys '' '' <<< "$managed") == "$personal" ]]
 socket=/run/mysql.sock
 dbkey='restrict,command="/usr/bin/socat STDIO UNIX-CONNECT:/run/mysql.sock" ssh-ed25519 OLD'
 socket_key_matches "$socket" "$dbkey"
 if socket_key_matches /other "$dbkey" || socket_key_matches "$socket" "$dbkey"$'\n'"$personal" || socket_key_matches "$socket" "$personal"; then exit 1; fi
 `)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("managed keys: %v %s", err, out)
	}
}
