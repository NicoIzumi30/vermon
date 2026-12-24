package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/gorilla/websocket"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var gate sync.Mutex
var attempts []time.Time

func loginAllowed() bool {
	gate.Lock()
	defer gate.Unlock()
	now := time.Now()
	for len(attempts) > 0 && now.Sub(attempts[0]) > time.Minute {
		attempts = attempts[1:]
	}
	if len(attempts) >= 5 {
		return false
	}
	attempts = append(attempts, now)
	return true
}
func checkOTP(code string) bool {
	secret := os.Getenv("VERMON_TOTP_SECRET")
	if secret == "" {
		return false
	}
	key, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if e != nil {
		return false
	}
	for i := int64(-1); i <= 1; i++ {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().Unix()/30+i))
		h := hmac.New(sha1.New, key)
		h.Write(b[:])
		v := h.Sum(nil)
		o := v[len(v)-1] & 15
		n := binary.BigEndian.Uint32(v[o:o+4]) & 0x7fffffff
		if hmac.Equal([]byte(fmt.Sprintf("%06d", n%1000000)), []byte(code)) {
			_, e := db.Exec("INSERT INTO otp_used(step) VALUES (?)", time.Now().Unix()/30+i)
			return e == nil
		}
	}
	return false
}

type remoteConfig struct {
	SSHUser      string `json:"ssh_user"`
	StartDir     string `json:"start_dir"`
	WorkspaceKey string `json:"workspace_key"`
	PendingRoot  string `json:"pending_root,omitempty"`

	HostKeyType string `json:"host_key_type"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	TerminalKey string `json:"terminal_key"`
	DBAuth      string `json:"db_auth"`
	DatabaseKey string `json:"database_key"`
	DBUser      string `json:"db_user"`
	DBPassword  string `json:"db_password"`
}

const defaultSSHUser = "vermon-remote"

var sshUserRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)

func (p remoteConfig) username() string {
	if p.SSHUser == "" {
		return defaultSSHUser
	}
	return p.SSHUser
}

// Only the interactive terminal and SFTP use the operator's selected account.
func (p remoteConfig) workspace() remoteConfig {
	p.SSHUser = p.username()
	if p.SSHUser != defaultSSHUser {
		p.TerminalKey = p.WorkspaceKey
	}
	return p
}
func (p remoteConfig) serviceAccount() remoteConfig {
	p.SSHUser = defaultSSHUser
	p.StartDir = ""
	return p
}
func (p *remoteConfig) prepareWorkspace(old remoteConfig) error {
	p.SSHUser = strings.TrimSpace(p.SSHUser)
	p.StartDir = strings.TrimSpace(p.StartDir)
	user := p.username()
	if user == "root" {
		if old.username() != "root" || old.WorkspaceKey == "" || p.WorkspaceKey != "" {
			return fmt.Errorf("Use the root option in VPS installer to authorize this server")
		}
		p.WorkspaceKey = old.WorkspaceKey
	}
	if !sshUserRE.MatchString(user) || user == "vermon-db-tunnel" || user == socketAccount {
		return fmt.Errorf("Choose a non-root Linux login account")
	}
	if p.StartDir != "" && (!path.IsAbs(p.StartDir) || len(p.StartDir) > 4096 || strings.ContainsAny(p.StartDir, "\x00\r\n")) {
		return fmt.Errorf("Use an absolute starting directory or leave it empty")
	}

	if user == defaultSSHUser {
		p.WorkspaceKey = ""
	} else {
		if p.WorkspaceKey == "" && old.username() == user {
			p.WorkspaceKey = old.WorkspaceKey
		}
		if p.WorkspaceKey == "" {
			return fmt.Errorf("Enter the private key authorized for %s", user)
		}

	}
	return nil
}
func startDirectoryCommand(dir string) string {
	return "cd '" + strings.ReplaceAll(dir, "'", "'\\''") + "'"
}

var vault cipher.AEAD

func config(w http.ResponseWriter, r *http.Request) {
	var p remoteConfig
	if !decode(w, r, &p) {
		return
	}
	if !allowedHost(p.Host) {
		fail(w, 400, "Add this Tailscale IPv4 address to VERMON_ALLOWED_SSH_IPS first")
		return
	}
	if (p.HostKeyType != "" && p.HostKeyType != ssh.KeyAlgoED25519) || p.Port != 22 || !regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`).MatchString(p.Fingerprint) {
		fail(w, 400, "invalid host, port or fingerprint")
		return
	}
	old, err := loadConfig(r.Context(), r.PathValue("id"))
	if err != nil && err != sql.ErrNoRows {
		fail(w, 503, "Cannot read previous configuration")
		return
	}
	if err == nil {
		if p.Host == old.Host && p.Fingerprint == old.Fingerprint {
			if p.TerminalKey == "" {
				p.TerminalKey = old.TerminalKey
			}
			if p.DatabaseKey == "" {
				p.DatabaseKey = old.DatabaseKey
			}
			if p.DBPassword == "" && p.DBUser == old.DBUser {
				p.DBPassword = old.DBPassword
			}
		} else if (old.TerminalKey != "" && p.TerminalKey == "") || (old.DatabaseKey != "" && p.DatabaseKey == "") {
			fail(w, 400, "Enter new keys when changing the SSH destination or fingerprint")
			return
		}
	}
	if old.Host != p.Host || old.Fingerprint != p.Fingerprint {
		old = remoteConfig{}
	}
	p.PendingRoot = ""
	if err := p.prepareWorkspace(old); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if p.TerminalKey == "" && p.DatabaseKey == "" && p.WorkspaceKey == "" {
		fail(w, 400, "Provide at least one SSH key")
		return
	}
	if err := p.prepareDatabase(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	var databasePublic []byte
	for index, k := range []string{p.DatabaseKey, p.TerminalKey, p.WorkspaceKey} {
		if k == "" {
			continue
		}
		signer, err := ssh.ParsePrivateKey([]byte(k))
		if err != nil {
			fail(w, 400, "Enter a valid unencrypted private key")
			return
		}
		if string(signer.PublicKey().Marshal()) == string(databasePublic) {
			fail(w, 400, "Use separate keys for terminal and database")
			return
		}
		if index == 0 {
			databasePublic = signer.PublicKey().Marshal()
		}

	}
	b, _ := json.Marshal(p)
	n := make([]byte, vault.NonceSize())
	if _, e := rand.Read(n); e != nil {
		fail(w, 500, "random failure")
		return
	}
	id := r.PathValue("id")
	sealed := vault.Seal(n, n, b, []byte(id))
	_, e := db.ExecContext(r.Context(), "INSERT INTO remote_config VALUES (?,?) ON DUPLICATE KEY UPDATE secret=VALUES(secret)", id, sealed)
	if e != nil {
		fail(w, 400, "cannot save config")
		return
	}
	audit(r, "settings.remote.saved")
	out(w, 200, map[string]bool{"ok": true})
}
func loadConfig(ctx context.Context, id string) (p remoteConfig, e error) {
	var b []byte
	e = db.QueryRowContext(ctx, "SELECT secret FROM remote_config WHERE server_id=?", id).Scan(&b)
	if e != nil {
		return
	}
	return decryptConfig(id, b)
}
func decryptConfig(id string, b []byte) (p remoteConfig, e error) {
	n := vault.NonceSize()
	if len(b) < n {
		return p, fmt.Errorf("invalid config")
	}
	b, e = vault.Open(nil, b[:n], b[n:], []byte(id))
	if e == nil {
		e = json.Unmarshal(b, &p)
	}
	return
}
func connect(ctx context.Context, p remoteConfig, database bool) (*ssh.Client, error) {
	if !allowedHost(p.Host) || p.Port != 22 {
		return nil, fmt.Errorf("remote destination denied")
	}
	user, key := p.username(), p.TerminalKey
	if database {
		user, key = p.databaseAccount(), p.DatabaseKey
	}
	signer, e := ssh.ParsePrivateKey([]byte(key))
	if e != nil {
		return nil, e
	}
	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != p.Fingerprint {
			return fmt.Errorf("host key mismatch")
		}
		return nil
	}}
	if p.HostKeyType == ssh.KeyAlgoED25519 {
		cfg.HostKeyAlgorithms = []string{ssh.KeyAlgoED25519}
	}
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	c, e := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", addr)
	if e != nil {
		return nil, e
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	cc, ch, req, e := ssh.NewClientConn(c, addr, cfg)
	if e != nil {
		c.Close()
		return nil, e
	}
	c.SetDeadline(time.Time{})
	return ssh.NewClient(cc, ch, req), nil
}
func sshHint(p remoteConfig, database bool, err error) string {
	user, key := p.username(), p.TerminalKey
	if database {
		user, key = p.databaseAccount(), p.DatabaseKey
	}
	if key == "" {
		return "Save the private key for " + user + " in Settings first."
	}
	if !allowedHost(p.Host) || p.Port != 22 {
		return "Destination denied. Check VERMON_ALLOWED_SSH_IPS on Central and restart vermon after changing it."
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "host key mismatch"), strings.Contains(message, "host key algorithm"):
		return "Host key mismatch. Verify the SSH host fingerprint and host key type in Settings."
	case strings.Contains(message, "unable to authenticate"):
		return "SSH authentication rejected. Check the " + user + " account and its authorized_keys on the target."
	case strings.Contains(message, "connection refused"):
		return "SSH refused port 22. Check the OpenSSH service on the target."
	case strings.Contains(message, "timeout"), strings.Contains(message, "unreachable"), strings.Contains(message, "no route"):
		return "Central cannot reach SSH on port 22. Check the Tailscale address, access rules and connectivity."
	case strings.Contains(message, "no key found"), strings.Contains(message, "passphrase"):
		return "Check the saved unencrypted SSH private key in Settings."
	default:
		return "SSH handshake failed. Check the target SSH server and saved account in Settings."
	}
}
func remote(w http.ResponseWriter, r *http.Request, fn func(*ssh.Client, remoteConfig)) {
	p, e := loadConfig(r.Context(), r.PathValue("id"))
	if e != nil {
		fail(w, 404, "remote not configured")
		return
	}
	if r.Pattern == "GET /api/v1/servers/{id}/terminal" || strings.HasSuffix(r.Pattern, "/files/{op}") {
		p = p.workspace()
	} else {
		p = p.serviceAccount()
	}
	if p.TerminalKey == "" {
		fail(w, 409, "Set up the SSH key for "+p.username()+" in Settings")
		return
	}
	c, e := connect(r.Context(), p, false)
	if e != nil {
		fail(w, 502, sshHint(p, false, e))
		return
	}
	defer c.Close()
	// Keep SFTP available for removing a partial upload after an HTTP disconnect.
	if r.Method == "PUT" && strings.HasSuffix(r.Pattern, "/files/{op}") && r.PathValue("op") == "upload" {
		fn(c, p)
		return
	}
	stop := context.AfterFunc(r.Context(), func() { c.Close() })
	defer stop()
	fn(c, p)
}
func audit(r *http.Request, action string) {
	db.ExecContext(r.Context(), "INSERT INTO audit(server_id,action) VALUES (?,?)", r.PathValue("id"), action)
}

var up = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == publicOrigin }}

var terminalSlots = make(chan struct{}, 4)

func terminal(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != publicOrigin {
		fail(w, 403, "origin rejected")
		return
	}
	select {
	case terminalSlots <- struct{}{}:
		defer func() { <-terminalSlots }()
	default:
		fail(w, 429, "terminal limit reached")
		return
	}
	remote(w, r, func(c *ssh.Client, cfg remoteConfig) {
		s, e := c.NewSession()
		if e != nil {
			fail(w, 502, "session failed")
			return
		}
		defer s.Close()
		in, e := s.StdinPipe()
		if e != nil {
			fail(w, 502, "pipe failed")
			return
		}
		if e = s.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}); e != nil {
			fail(w, 502, "PTY failed")
			return
		}
		ws, e := up.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		stopWatch := watchSession(r, func() { ws.Close(); s.Close() })
		defer stopWatch()
		ws.SetReadLimit(65536)
		var mu sync.Mutex
		writer := &socketWriter{ws: ws, mu: &mu}
		s.Stdout = writer
		s.Stderr = writer
		if cfg.StartDir == "" {
			e = s.Shell()
		} else {
			e = s.Start(startDirectoryCommand(cfg.StartDir) + ` || { printf '%s\n' 'Starting folder unavailable. Check Settings.'; exit 1; }; exec "$SHELL" -i`)
		}
		if e != nil {
			return
		}
		audit(r, "terminal.open")
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			db.ExecContext(ctx, "INSERT INTO audit(server_id,action) VALUES (?,?)", r.PathValue("id"), "terminal.close")
		}()
		timer := time.AfterFunc(sessionLifetime, func() { ws.Close(); s.Close() })
		defer timer.Stop()
		go func() { s.Wait(); ws.Close() }()
		for {
			typ, b, e := ws.ReadMessage()
			if e != nil {
				return
			}
			if typ == websocket.BinaryMessage {
				if _, e = in.Write(b); e != nil {
					return
				}
			} else {
				var p struct{ Rows, Cols int }
				if json.Unmarshal(b, &p) == nil && p.Rows > 0 && p.Rows <= 500 && p.Cols > 0 && p.Cols <= 500 {
					s.WindowChange(p.Rows, p.Cols)
				}
			}
		}
	})
}

type socketWriter struct {
	ws *websocket.Conn
	mu *sync.Mutex
}

func (s *socketWriter) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if e := s.ws.WriteMessage(websocket.BinaryMessage, b); e != nil {
		return 0, e
	}
	return len(b), nil
}

// Renew the HTTP deadlines on progress, independently of total transfer duration.
func streamFile(w http.ResponseWriter, c io.Closer, dst io.Writer, src io.Reader) (int64, error) {
	const idle = 2 * time.Minute
	rc := http.NewResponseController(w)
	timer := time.AfterFunc(idle, func() { c.Close() })
	defer timer.Stop()
	buf := make([]byte, 128<<10)
	var total int64
	for {
		deadline := time.Now().Add(idle)
		rc.SetReadDeadline(deadline)
		rc.SetWriteDeadline(deadline)
		timer.Reset(idle)
		n, err := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			total += int64(written)
			if writeErr != nil {
				return total, writeErr
			}
			if written != n {
				return total, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

func uploadFile(w http.ResponseWriter, r *http.Request, f *sftp.Client, p string) error {
	if _, err := f.Lstat(p); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	dir, _ := path.Split(p)
	tmp := dir + ".vermon-" + token() + ".part"
	x, err := f.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = f.Remove(tmp)
		}
	}()
	n, err := streamFile(w, f, x, r.Body)
	closeErr := x.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if r.ContentLength >= 0 && n != r.ContentLength {
		return io.ErrUnexpectedEOF
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	// Standard SFTP RENAME refuses existing destinations, unlike POSIX rename.
	if err = f.Rename(tmp, p); err != nil {
		return err
	}
	published = true
	return nil
}

func files(w http.ResponseWriter, r *http.Request) {
	remote(w, r, func(c *ssh.Client, _ remoteConfig) {
		f, e := sftp.NewClient(c)
		if e != nil {
			fail(w, 502, "SFTP failed")
			return
		}
		defer f.Close()
		p := r.URL.Query().Get("path")
		if p == "" {
			p = "."
		}
		switch r.PathValue("op") {
		case "list", "browse":
			if r.PathValue("op") == "browse" {
				canonical, err := f.RealPath(p)
				if err != nil {
					fail(w, 400, "Cannot resolve remote directory")
					return
				}
				p = canonical
			}
			a, e := f.ReadDir(p)
			if e != nil {
				fail(w, 400, "list failed")
				return
			}
			v := []any{}
			for _, x := range a {
				v = append(v, map[string]any{"name": x.Name(), "size": x.Size(), "directory": x.IsDir(), "mode": x.Mode().String(), "modified": x.ModTime()})
			}
			if r.PathValue("op") == "browse" {
				out(w, 200, map[string]any{"path": p, "entries": v})
			} else {
				out(w, 200, v)
			}
		case "download":
			x, e := f.Open(p)
			if e != nil {
				fail(w, 400, "open failed")
				return
			}
			defer x.Close()
			st, e := x.Stat()
			if e != nil || !st.Mode().IsRegular() {
				fail(w, 400, "Only regular files can be downloaded")
				return
			}
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
			if n, err := streamFile(w, c, w, io.LimitReader(x, st.Size())); err != nil || n != st.Size() {
				panic(http.ErrAbortHandler)
			}
		case "upload":
			if r.Method != "PUT" {
				fail(w, 405, "PUT required")
				return
			}
			if e = uploadFile(w, r, f, p); e != nil {
				if os.IsExist(e) {
					fail(w, 409, "File already exists. Rename it before uploading.")
					return
				}
				fail(w, 400, "Upload failed. Check permissions, free space and the connection.")
				return
			}
			audit(r, "files.upload")
			out(w, 200, true)
		case "mkdir", "rename", "delete":
			if r.Method != "POST" {
				fail(w, 405, "POST required")
				return
			}
			switch r.PathValue("op") {
			case "mkdir":
				e = f.Mkdir(p)
			case "rename":
				dest := r.URL.Query().Get("destination")
				if dest == "" {
					fail(w, 400, "destination required")
					return
				}
				e = f.Rename(p, dest)
			case "delete":
				if r.URL.Query().Get("confirm") != "true" {
					fail(w, 400, "confirmation required")
					return
				}
				st, statErr := f.Lstat(p)
				if statErr != nil || st.IsDir() {
					fail(w, 400, "Select a file, not a directory")
					return
				}
				e = f.Remove(p)
			}
			if e != nil {
				fail(w, 400, "operation failed")
				return
			}
			audit(r, "files."+r.PathValue("op"))
			out(w, 200, true)
		default:
			fail(w, 404, "unknown operation")
		}
	})
}

var unitRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$`)

func validServiceControl(unit, action string) bool {
	return unitRE.MatchString(unit) && (action == "start" || action == "stop" || action == "restart" || action == "reload")
}
func control(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Action, Unit string
		PID          int
	}
	if !decode(w, r, &p) {
		return
	}
	var cmd string
	if p.Action == "terminate" && p.PID > 1 {
		cmd = fmt.Sprintf("kill -TERM %d", p.PID)
	} else if validServiceControl(p.Unit, p.Action) {
		cmd = "sudo -n /usr/bin/systemctl " + p.Action + " " + p.Unit
	} else {
		fail(w, 400, "invalid action")
		return
	}
	remote(w, r, func(c *ssh.Client, _ remoteConfig) {
		s, e := c.NewSession()
		if e != nil {
			fail(w, 502, "session failed")
			return
		}
		defer s.Close()
		e = s.Run(cmd)
		target := p.Unit
		if p.Action == "terminate" {
			target = strconv.Itoa(p.PID)
		}
		status := "ok"
		if e != nil {
			status = "failed"
		}
		audit(r, fmt.Sprintf("control.%s.%s %.60s", p.Action, status, target))
		if e != nil {
			if p.Action == "terminate" {
				fail(w, 403, "SIGTERM failed. Check the process owner and whether the PID still exists.")
				return
			}
			check, err := c.NewSession()
			if err != nil {
				fail(w, 502, "The SSH session closed. Check the service state before retrying.")
				return
			}
			defer check.Close()
			if check.Run("sudo -n -l -- /usr/bin/systemctl "+p.Action+" "+p.Unit) != nil {
				fail(w, 403, "Check the non-interactive sudo permission for vermon-remote on "+p.Unit+". Review setup-service-control.sh on the target.")
			} else {
				fail(w, 409, "systemctl failed for "+p.Unit+". Review its status and journal on the target before retrying.")
			}
			return
		}
		out(w, 200, true)
	})
}
func logs(w http.ResponseWriter, r *http.Request) {
	unit := r.URL.Query().Get("unit")
	file := r.URL.Query().Get("file")
	cmd := "journalctl --no-pager -n 100 -f"
	if unit != "" {
		if !unitRE.MatchString(unit) {
			fail(w, 400, "invalid unit")
			return
		}
		cmd += " -u " + unit
	}
	if file != "" {
		if !strings.HasPrefix(file, "/") || path.Clean(file) != file || strings.ContainsAny(file, "\n\r\x00") {
			fail(w, 400, "invalid path")
			return
		}
		cmd = "tail -n 100 -F -- '" + strings.ReplaceAll(file, "'", "'\\''") + "'"
	}
	remote(w, r, func(c *ssh.Client, _ remoteConfig) {
		s, e := c.NewSession()
		if e != nil {
			fail(w, 502, "session failed")
			return
		}
		defer s.Close()
		ws, e := up.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		stopWatch := watchSession(r, func() { ws.Close(); s.Close() })
		defer stopWatch()
		ws.SetReadLimit(1024)
		timer := time.AfterFunc(sessionLifetime, func() { ws.Close(); s.Close() })
		defer timer.Stop()
		go func() {
			for {
				if _, _, e := ws.ReadMessage(); e != nil {
					s.Close()
					return
				}
			}
		}()
		writer := &socketWriter{ws: ws, mu: &sync.Mutex{}}
		s.Stdout = writer
		s.Stderr = writer
		audit(r, "logs.open")
		s.Run(cmd)
	})
}
func query(w http.ResponseWriter, r *http.Request) {
	var q struct {
		SQL      string
		Database string
		Confirm  bool
		Args     []any
	}
	if !decode(w, r, &q) {
		return
	}
	if !q.Confirm || strings.TrimSpace(q.SQL) == "" {
		fail(w, 400, "query confirmation required")
		return
	}
	for _, arg := range q.Args {
		if _, ok := arg.(string); !ok {
			fail(w, 400, "Expected text parameters")
			return
		}
	}
	p, e := loadConfig(r.Context(), r.PathValue("id"))
	if e != nil {
		fail(w, 404, "not configured")
		return
	}
	if p.DatabaseKey == "" {
		fail(w, 409, "Set up the database tunnel in Settings")
		return
	}
	c, e := connect(r.Context(), p, true)
	if e != nil {
		fail(w, 502, sshHint(p, true, e))
		return
	}
	defer c.Close()
	stopWatch := watchSession(r, func() { c.Close() })
	defer stopWatch()
	stopCancel := context.AfterFunc(r.Context(), func() { c.Close() })
	defer stopCancel()
	d, e := openDatabase(c, p, q.Database)
	if e != nil {
		fail(w, 400, "Invalid database configuration")
		return
	}
	defer d.Close()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	audit(r, "database.query")
	first := strings.ToUpper(strings.Fields(q.SQL)[0])
	if first == "SELECT" || first == "SHOW" || first == "DESCRIBE" || first == "EXPLAIN" || first == "WITH" {
		rows, e := d.QueryContext(ctx, q.SQL, q.Args...)
		if e != nil {
			fail(w, 400, databaseHint(p, e))
			return
		}
		defer rows.Close()
		cols, e := rows.Columns()
		if e != nil {
			fail(w, 400, "columns failed")
			return
		}
		a := [][]any{}
		size := 0
		truncated := false
		for rows.Next() {
			if len(a) >= 500 {
				truncated = true
				break
			}
			v := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for i := range v {
				ptr[i] = &v[i]
			}
			if rows.Scan(ptr...) != nil {
				fail(w, 400, "scan failed")
				return
			}
			for i, x := range v {
				if b, ok := x.([]byte); ok {
					v[i] = string(b)
					size += len(b)
				}
			}
			if size > 4<<20 {
				truncated = true
				break
			}
			a = append(a, v)
		}
		if e = rows.Err(); e != nil {
			fail(w, 400, databaseHint(p, e))
			return
		}
		out(w, 200, map[string]any{"columns": cols, "rows": a, "truncated": truncated})
	} else {
		res, e := d.ExecContext(ctx, q.SQL, q.Args...)
		if e != nil {
			fail(w, 400, databaseHint(p, e))
			return
		}
		n, _ := res.RowsAffected()
		last, _ := res.LastInsertId()
		out(w, 200, map[string]any{"affected_rows": n, "last_insert_id": last})
	}
}
func register(m *http.ServeMux) {
	key, e := base64.StdEncoding.DecodeString(os.Getenv("VERMON_VAULT_KEY"))
	if e != nil || len(key) != 32 {
		panic("VERMON_VAULT_KEY must be base64 32 bytes")
	}
	b, _ := aes.NewCipher(key)
	vault, _ = cipher.NewGCM(b)
	m.HandleFunc("PUT /api/v1/servers/{id}/remote", auth(config))
	m.HandleFunc("POST /api/v1/servers/{id}/remote/check", auth(checkRemote))
	m.HandleFunc("GET /api/v1/servers/{id}/terminal", auth(terminal))
	m.HandleFunc("GET /api/v1/servers/{id}/logs", auth(logs))
	m.HandleFunc("GET /api/v1/servers/{id}/files/{op}", auth(files))
	m.HandleFunc("POST /api/v1/servers/{id}/files/{op}", auth(files))
	m.HandleFunc("PUT /api/v1/servers/{id}/files/{op}", auth(files))
	m.HandleFunc("POST /api/v1/servers/{id}/control", auth(control))
	m.HandleFunc("POST /api/v1/servers/{id}/database/query", auth(query))
	registerAlerts(m)
}

func allowedHost(host string) bool {
	a, e := netip.ParseAddr(host)
	if e != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(a) {
		return false
	}
	for _, v := range strings.Split(os.Getenv("VERMON_ALLOWED_SSH_IPS"), ",") {
		if strings.TrimSpace(v) == host {
			return true
		}
	}
	return false
}
