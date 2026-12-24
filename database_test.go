package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"testing"
	"time"
)

func TestDatabaseModes(t *testing.T) {
	p := remoteConfig{DBUser: "legacy", DBPassword: "test", DatabaseKey: "dedicated"}
	if p.prepareDatabase() != nil || p.databaseAccount() != "vermon-db-tunnel" || p.DBPassword != "test" {
		t.Fatal("legacy auth")
	}
	p.DBAuth = "socket"
	if p.prepareDatabase() != nil || p.databaseAccount() != socketAccount || p.DBUser != socketAccount || p.DBPassword != "" {
		t.Fatal("socket identity")
	}
	p.DBAuth = "password"
	if p.prepareDatabase() == nil {
		t.Fatal("password missing")
	}
	p.DBAuth = "socket"
	p.DatabaseKey = ""
	if p.prepareDatabase() == nil {
		t.Fatal("key missing")
	}
	p.SSHUser = socketAccount
	if p.prepareWorkspace(remoteConfig{}) == nil {
		t.Fatal("terminal cannot use socket identity")
	}
}

// Exercise the SSH request and full-duplex relay entirely in memory.
func TestSocketTransport(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{NoClientAuth: true}
	server.AddHostKey(signer)
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	deadline := time.Now().Add(5 * time.Second)
	a.SetDeadline(deadline)
	b.SetDeadline(deadline)
	finished := make(chan error, 1)
	go func() {
		conn, channels, requests, e := ssh.NewServerConn(a, server)
		if e != nil {
			finished <- e
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(requests)
		channel := <-channels
		if channel == nil || channel.ChannelType() != "session" {
			finished <- io.ErrUnexpectedEOF
			return
		}
		stream, reqs, e := channel.Accept()
		if e != nil {
			finished <- e
			return
		}
		defer stream.Close()
		req := <-reqs
		var command struct{ Command string }
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &command) != nil || command.Command != "vermon-db-socket" {
			finished <- io.ErrUnexpectedEOF
			return
		}
		req.Reply(true, nil)
		_, e = io.Copy(stream, stream)
		finished <- e
	}()
	clientSide := bridgeDatabase(b)
	defer clientSide.Close()
	clientSide.SetDeadline(deadline)
	conn, chans, reqs, err := ssh.NewClientConn(clientSide, "localhost:22", &ssh.ClientConfig{User: socketAccount, HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	client := ssh.NewClient(conn, chans, reqs)
	defer client.Close()
	connDB, err := dbTransport(context.Background(), client, "socket")
	if err != nil {
		t.Fatal(err)
	}
	connDB.SetDeadline(deadline)
	if _, err = connDB.Write([]byte("sample")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 6)
	if _, err = io.ReadFull(connDB, buf); err != nil || string(buf) != "sample" {
		t.Fatal(err)
	}
	connDB.Close()
	select {
	case err = <-finished:
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not close")
	}
}
