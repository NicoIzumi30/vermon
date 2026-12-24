package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceAccounts(t *testing.T) {
	old := remoteConfig{TerminalKey: "service", DatabaseKey: "db"}
	if old.workspace().username() != "vermon-remote" || old.workspace().TerminalKey != "service" {
		t.Fatal("legacy settings")
	}
	custom := old
	custom.SSHUser = "test-user"
	custom.WorkspaceKey = "personal"
	custom.StartDir = "/home/test-user"
	if err := custom.prepareWorkspace(old); err != nil {
		t.Fatal(err)
	}
	if x := custom.workspace(); x.username() != "test-user" || x.TerminalKey != "personal" || x.DatabaseKey != "db" {
		t.Fatal("incorrect workspace identity")
	}
	if x := custom.serviceAccount(); x.username() != "vermon-remote" || x.TerminalKey != "service" || x.StartDir != "" {
		t.Fatal("incorrect service identity")
	}
	edited := custom
	edited.WorkspaceKey = ""
	if err := edited.prepareWorkspace(custom); err != nil || edited.WorkspaceKey != "personal" {
		t.Fatal("lost previous key")
	}
	edited.SSHUser = "other"
	edited.WorkspaceKey = ""
	if edited.prepareWorkspace(custom) == nil {
		t.Fatal("reused key after user change")
	}
	for _, u := range []string{"root", "vermon-db-tunnel", "invalid username"} {
		p := remoteConfig{SSHUser: u, WorkspaceKey: "k"}
		if p.prepareWorkspace(old) == nil {
			t.Fatal(u)
		}
	}
	authorized := remoteConfig{SSHUser: "root", WorkspaceKey: "dedicated", TerminalKey: "service"}
	saved := remoteConfig{SSHUser: "root", TerminalKey: "service"}
	if err := saved.prepareWorkspace(authorized); err != nil || saved.workspace().TerminalKey != "dedicated" || saved.serviceAccount().TerminalKey != "service" {
		t.Fatal("incorrect root key separation")
	}
	for _, d := range []string{"relative", "/folder\nline", "/folder\x00"} {
		p := remoteConfig{StartDir: d}
		if p.prepareWorkspace(old) == nil {
			t.Fatal(d)
		}
	}
}

func TestStartingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "team's shared files")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("sh", "-c", startDirectoryCommand(dir)+" && pwd").Output()
	if err != nil || strings.TrimSpace(string(b)) != dir {
		t.Fatal(err, string(b))
	}
}
