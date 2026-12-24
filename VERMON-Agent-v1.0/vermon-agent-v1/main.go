package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const version = "1.1.0"

func read(p string) string {
	f, e := os.Open(p)
	if e != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 65536))
	return string(b)
}

type limited struct {
	buffer    bytes.Buffer
	truncated bool
}

func (w *limited) Write(p []byte) (int, error) {
	n := len(p)
	if w.buffer.Len()+n > 65536 {
		w.truncated = true
	}
	if left := 65536 - w.buffer.Len(); left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		w.buffer.Write(p)
	}
	return n, nil
}
func cmd(n string, a ...string) map[string]any {
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	var b limited
	x := exec.CommandContext(ctx, n, a...)
	x.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=cat"}
	x.Stdout = &b
	x.Stderr = &b
	e := x.Run()
	r := map[string]any{"output": b.buffer.String(), "ok": e == nil, "truncated": b.truncated}
	if e != nil {
		r["error"] = e.Error()
	}
	return r
}
func tailnetIP() string {
	nic, err := net.InterfaceByName("tailscale0")
	if err != nil {
		return ""
	}
	addrs, _ := nic.Addrs()
	for _, addr := range addrs {
		ip, _, _ := net.ParseCIDR(addr.String())
		if v := ip.To4(); v != nil && v[0] == 100 && v[1] >= 64 && v[1] < 128 {
			return ip.String()
		}
	}
	return ""
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	endpoint := os.Getenv("VERMON_ENDPOINT")
	token := os.Getenv("VERMON_TOKEN")
	id := os.Getenv("VERMON_ID")
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || token == "" || !regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`).MatchString(id) || u.Path != "/api/v1/agent/telemetry" || u.RawQuery != "" || u.Fragment != "" {
		log.Fatal("HTTPS endpoint, token and ID required")
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	cert, key := os.Getenv("VERMON_CERT"), os.Getenv("VERMON_KEY")
	if cert != "" || key != "" {
		pair, e := tls.LoadX509KeyPair(cert, key)
		if e != nil {
			log.Fatal(e)
		}
		tc.Certificates = []tls.Certificate{pair}
	}
	if ca := os.Getenv("VERMON_CA"); ca != "" {
		pool, e := x509.SystemCertPool()
		if e != nil {
			log.Fatal(e)
		}
		if !pool.AppendCertsFromPEM([]byte(read(ca))) {
			log.Fatal("invalid CA")
		}
		tc.RootCAs = pool
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: tc}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	interval, _ := strconv.Atoi(os.Getenv("VERMON_INTERVAL"))
	if interval < 10 || interval > 60 {
		if interval > 60 {
			log.Print("Using 30s interval to stay within the 90s offline threshold")
		}
		interval = 30
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	host, _ := os.Hostname()
	ticker := time.NewTicker(time.Duration(interval) * time.Second)
	defer ticker.Stop()
	for {
		var fs syscall.Statfs_t
		disk := map[string]uint64{}
		if syscall.Statfs("/", &fs) == nil {
			disk["total_bytes"] = fs.Blocks * uint64(fs.Bsize)
			disk["available_bytes"] = fs.Bavail * uint64(fs.Bsize)
		}
		data := map[string]any{
			"tailnet_ip":       tailnetIP(),
			"agent_id":         id,
			"version":          version,
			"hostname":         host,
			"timestamp":        time.Now().UTC(),
			"cpu_stat":         read("/proc/stat"),
			"memory":           read("/proc/meminfo"),
			"load":             strings.TrimSpace(read("/proc/loadavg")),
			"uptime":           strings.TrimSpace(read("/proc/uptime")),
			"network":          read("/proc/net/dev"),
			"disk":             disk,
			"services":         cmd("systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend", "--plain", "--full"),
			"processes":        cmd("ps", "-eo", "pid,user:32,pcpu,pmem,comm", "--sort=-pcpu"),
			"listening_ports":  cmd("ss", "-lntu"),
			"os":               read("/etc/os-release"),
			"connections":      cmd("ss", "-tun"),
			"login_history":    cmd("last", "-n", "20"),
			"firewall_service": cmd("systemctl", "is-active", "ufw", "firewalld", "nftables"),
			"fail2ban_service": cmd("systemctl", "is-active", "fail2ban"),
		}
		if os.Getenv("VERMON_AUTH_LOGS") == "1" {
			data["ssh_events"] = cmd("journalctl", "--no-pager", "-u", "ssh.service", "-u", "sshd.service", "--since", "-5min", "-n", "100", "-o", "short-iso")
		}
		b, _ := json.Marshal(data)
		r, e := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(b))
		if e == nil {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", "application/json")
			res, e := client.Do(r)
			if e != nil {
				log.Print(e)
			} else {
				io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
				res.Body.Close()
				log.Printf("telemetry HTTP %d", res.StatusCode)
				if res.StatusCode == 401 {
					log.Print("Check VERMON_ID and VERMON_TOKEN against the same registration.")
				}
				if res.StatusCode == 404 {
					log.Print("Check VERMON_ENDPOINT and the Tailscale Serve route.")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
