package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"github.com/pkg/sftp"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

//go:embed VERMON-Agent-v1.1.zip
var installerArchive []byte

//go:embed install-vps.sh
var githubBootstrap []byte

func githubInstallCommand(flag string) string {
	return fmt.Sprintf(`(set -e; f=$(mktemp); trap 'rm -f "$f"' EXIT; curl -q -fsSL --proto '=https' --proto-redir '=https' https://raw.githubusercontent.com/NicoIzumi30/vermon/main/install-vps.sh -o "$f"; echo "%x  $f" | sha256sum -c -; sudo bash "$f" %x%s)`, sha256.Sum256(githubBootstrap), sha256.Sum256(installerArchive), flag)
}

// Tickets authorize the initial host binding, separately from telemetry.
func installerTicket(id string, expire time.Time) string {
	nonce := make([]byte, vault.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	data, _ := json.Marshal(expire.Unix())
	return base64.RawURLEncoding.EncodeToString(vault.Seal(nonce, nonce, data, []byte("vermon/setup/"+id)))
}
func validInstallerTicket(id, ticket string) bool {
	b, err := base64.RawURLEncoding.DecodeString(ticket)
	n := vault.NonceSize()
	if err != nil || len(b) <= n {
		return false
	}
	raw, err := vault.Open(nil, b[:n], b[n:], []byte("vermon/setup/"+id))
	var expires int64
	return err == nil && json.Unmarshal(raw, &expires) == nil && expires > time.Now().Unix()
}

func installerDownload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Token string
		Root  bool
	}
	if !decode(w, r, &body) {
		return
	}
	var expected []byte
	if !idRE.MatchString(id) || db.QueryRowContext(r.Context(), "SELECT token_hash FROM servers WHERE BINARY id=?", id).Scan(&expected) != nil {
		fail(w, 404, "Server not found")
		return
	}
	if body.Token != "" && (!regexp.MustCompile("^[a-f0-9]{64}$").MatchString(body.Token) || subtle.ConstantTimeCompare(hash(body.Token), expected) != 1) {
		fail(w, 400, "Token does not match registration")
		return
	}
	if !regexp.MustCompile(`^https://[a-zA-Z0-9.-]+(:[0-9]+)?$`).MatchString(publicOrigin) {
		fail(w, 500, "Invalid Central origin")
		return
	}
	scope, flag := id, ""
	if body.Root {
		scope = "root/" + id
		flag = " --root"
		audit(r, "installer.root.requested")
	}
	ticket := installerTicket(scope, time.Now().Add(24*time.Hour))
	audit(r, "installer.download")
	if r.URL.Query().Get("format") == "github" {
		payload := strings.Join([]string{publicOrigin, id, body.Token, ticket, ""}, "\n")
		out(w, 200, map[string]string{"command": githubInstallCommand(flag), "code": base64.StdEncoding.EncodeToString([]byte(payload))})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="install-vermon-`+id+`.sh"`)
	fmt.Fprintf(w, `#!/usr/bin/env bash
set +x
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
[[ $EUID == 0 ]] || { echo 'Use sudo bash to run this file.' >&2; exit 1; }
work=$(mktemp -d /var/tmp/vermon-install.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
if ! command -v unzip >/dev/null; then
 if command -v apt-get >/dev/null; then apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y unzip
 elif command -v dnf >/dev/null; then dnf install -y unzip
 else echo 'Install unzip first.' >&2; exit 1; fi
fi
base64 -d >"$work/agent.zip" <<'VERMON_ARCHIVE'
`)
	for start := 0; start < len(installerArchive); start += 3072 {
		end := min(start+3072, len(installerArchive))
		if _, err := fmt.Fprintln(w, base64.StdEncoding.EncodeToString(installerArchive[start:end])); err != nil {
			return
		}
	}
	fmt.Fprintf(w, `
VERMON_ARCHIVE
cd "$work"
echo '%x  agent.zip' | sha256sum --check --quiet
unzip -q agent.zip
cd vermon-agent-v1
printf '%%s\n' '%s' '%s' '%s' '%s' > enrollment
bash install-all.sh%s
`, sha256.Sum256(installerArchive), publicOrigin, id, body.Token, ticket, flag)
}

func newInstallerKey() (string, error) {
	_, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return "", e
	}
	block, e := ssh.MarshalPrivateKey(priv, "vermon")
	if e != nil {
		return "", e
	}
	return string(pem.EncodeToMemory(block)), nil
}

func enrollVPS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var q struct {
		Ticket, Token, Host, Fingerprint string
		Database, Root                   bool
	}
	if !decode(w, r, &q) {
		return
	}
	scope := id
	if q.Root {
		scope = "root/" + id
	}
	if !idRE.MatchString(id) || !validInstallerTicket(scope, q.Ticket) {
		fail(w, 403, "Invalid or expired installer. Download a fresh installer in Settings.")
		return
	}
	var expected []byte
	if db.QueryRowContext(r.Context(), "SELECT token_hash FROM servers WHERE BINARY id=?", id).Scan(&expected) != nil || subtle.ConstantTimeCompare(hash(q.Token), expected) != 1 {
		fail(w, 401, "Agent identity does not match this registration")
		return
	}
	addr, e := netip.ParseAddr(q.Host)
	if e != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(addr) || !regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`).MatchString(q.Fingerprint) {
		fail(w, 400, "Invalid Tailscale address or SSH host fingerprint")
		return
	}
	if q.Root && !allowedHost(q.Host) {
		fail(w, 403, "Allow the target IP in VERMON_ALLOWED_SSH_IPS before root setup.")
		return
	}
	if r.URL.Query().Get("verify") == "1" {
		var saved []byte
		if err := db.QueryRowContext(r.Context(), "SELECT secret FROM remote_config WHERE server_id=?", id).Scan(&saved); err != nil {
			fail(w, 409, "Missing configuration")
			return
		}
		p, err := decryptConfig(id, saved)
		if err != nil || p.Host != q.Host || p.Fingerprint != q.Fingerprint || p.Port != 22 || (q.Database && p.DBAuth != "socket") {
			fail(w, 409, "Periksa identitas SSH dan konfigurasi database di Settings.")
			return
		}
		if !allowedHost(p.Host) {
			fail(w, 403, "IP belum diizinkan di Central.")
			return
		}
		var activate func() bool
		if q.Root && p.username() != "root" {
			if p.PendingRoot == "" {
				fail(w, 409, "Repeat root enrollment")
				return
			}
			p.SSHUser, p.WorkspaceKey, p.PendingRoot, p.StartDir = "root", p.PendingRoot, "", "/"
			activate = func() bool {
				sealed, err := sealInstallerConfig(id, p)
				if err != nil {
					return false
				}
				res, err := db.ExecContext(r.Context(), "UPDATE remote_config SET secret=? WHERE server_id=? AND secret=?", sealed, id, saved)
				if err != nil {
					return false
				}
				count, err := res.RowsAffected()
				if err != nil || count != 1 {
					return false
				}
				audit(r, "installer.root.activated")
				return true
			}
		}
		verifyInstallation(w, r, p, q.Database, activate)
		return
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 503, "Cannot open configuration")
		return
	}
	defer tx.Rollback()
	var secret []byte
	err = tx.QueryRowContext(r.Context(), "SELECT secret FROM remote_config WHERE server_id=? FOR UPDATE", id).Scan(&secret)
	var p remoteConfig
	fresh := err == sql.ErrNoRows
	if fresh {
		p = remoteConfig{Host: q.Host, Port: 22, SSHUser: defaultSSHUser, HostKeyType: ssh.KeyAlgoED25519, Fingerprint: q.Fingerprint}
	} else if err == nil {
		p, err = decryptConfig(id, secret)
	}
	if !fresh && err != nil {
		fail(w, 409, "Cannot read saved configuration")
		return
	}
	if p.Host != q.Host || p.Fingerprint != q.Fingerprint || p.Port != 22 {
		fail(w, 409, "SSH destination or fingerprint changed. Check Settings on Central.")
		return
	}
	if q.Database && p.DBAuth != "socket" && (p.DatabaseKey != "" || p.DBPassword != "" || p.DBUser != "") {
		fail(w, 409, "Existing database credentials preserved. Configure socket access in Settings first.")
		return
	}
	changed := false
	if p.TerminalKey == "" {
		changed = true
		p.TerminalKey, e = newInstallerKey()
	}
	if e == nil && q.Database && p.DatabaseKey == "" {
		changed = true
		p.DBAuth = "socket"
		p.DatabaseKey, e = newInstallerKey()
		if e == nil {
			e = p.prepareDatabase()
		}
	}
	rootKey := p.WorkspaceKey
	if q.Root && e == nil && p.username() != "root" {
		if p.PendingRoot == "" {
			p.PendingRoot, e = newInstallerKey()
			changed = true
		}
		rootKey = p.PendingRoot
	}
	if e != nil {
		fail(w, 500, "Could not generate credentials")
		return
	}
	keys := ""
	keyList := []string{p.TerminalKey}
	if q.Database {
		keyList = append(keyList, p.DatabaseKey)
	}
	if q.Root {
		keyList = append(keyList, rootKey)
	}
	for _, k := range keyList {
		signer, err := ssh.ParsePrivateKey([]byte(k))
		if err != nil || signer.PublicKey().Type() != ssh.KeyAlgoED25519 {
			fail(w, 409, "Installer requires Ed25519 keys")
			return
		}
		keys += string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	}
	if changed {
		sealed, err := sealInstallerConfig(id, p)
		if err != nil {
			fail(w, 500, "Could not seal credentials")
			return
		}
		var res sql.Result
		if fresh {
			res, e = tx.ExecContext(r.Context(), "INSERT INTO remote_config(server_id,secret) SELECT id,? FROM servers WHERE BINARY id=? AND token_hash=?", sealed, id, expected)
		} else {
			res, e = tx.ExecContext(r.Context(), "UPDATE remote_config SET secret=? WHERE server_id=?", sealed, id)
		}
		if e != nil {
			fail(w, 409, "Cannot initialize settings")
			return
		}
		if count, err := res.RowsAffected(); err != nil || count != 1 {
			fail(w, 409, "Registration changed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "Could not save settings")
		return
	}
	audit(r, "installer.enrolled")
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "%t\n%s", allowedHost(q.Host), keys)
}

func sealInstallerConfig(id string, p remoteConfig) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	n := make([]byte, vault.NonceSize())
	if _, err = rand.Read(n); err != nil {
		return nil, err
	}
	return vault.Seal(n, n, b, []byte(id)), nil
}

// Probe the saved destination only. Never execute a service action during setup.
func verifyInstallation(w http.ResponseWriter, r *http.Request, p remoteConfig, database bool, activate func() bool) {
	var report strings.Builder
	code := 200
	probe := func(name string, cfg remoteConfig, dbMode bool, test func(context.Context, *ssh.Client) bool) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		c, err := connect(ctx, cfg, dbMode)
		if err == nil {
			defer c.Close()
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			if test(ctx, c) {
				fmt.Fprintln(&report, name, "OK")
				return
			}
		}
		code = 502
		fmt.Fprintln(&report, name, "GAGAL")
	}
	probe("Terminal", p.workspace(), false, func(_ context.Context, c *ssh.Client) bool {
		s, e := c.NewSession()
		if e != nil {
			return false
		}
		defer s.Close()
		if s.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}) != nil {
			return false
		}
		command := "true"
		if p.StartDir != "" {
			command = startDirectoryCommand(p.StartDir)
		}
		if p.username() == "root" {
			command += ` && test "$(id -u)" = 0`
		}
		return s.Run(command) == nil
	})
	probe("SFTP", p.workspace(), false, func(_ context.Context, c *ssh.Client) bool {
		f, e := sftp.NewClient(c)
		if e != nil {
			return false
		}
		defer f.Close()
		if p.username() == "root" {
			_, e = f.ReadDir("/root")
			return e == nil
		}
		_, e = f.Getwd()
		return e == nil
	})
	if activate != nil && code == 200 {
		if !activate() {
			code = 409
			fmt.Fprintln(&report, "Settings changed. Repeat setup.")
		} else {
			fmt.Fprintln(&report, "Root Terminal & SFTP aktif")
		}
	}
	probe("Izin restart vermon-agent.service", p.serviceAccount(), false, func(_ context.Context, c *ssh.Client) bool {
		s, e := c.NewSession()
		if e != nil {
			return false
		}
		defer s.Close()
		return s.Run("sudo -n -l -- /usr/bin/systemctl restart vermon-agent.service") == nil
	})
	if database {
		probe("Database", p, true, func(ctx context.Context, c *ssh.Client) bool {
			d, e := openDatabase(c, p, "")
			if e != nil {
				return false
			}
			defer d.Close()
			var user string
			return d.QueryRowContext(ctx, "SELECT CURRENT_USER()").Scan(&user) == nil && user == socketAccount+"@localhost"
		})
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprint(w, report.String())
}
