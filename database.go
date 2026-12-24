package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
)

const socketAccount = "vermon-db-socket"

func (p remoteConfig) databaseAccount() string {
	if p.DBAuth == "socket" {
		return socketAccount
	}
	return "vermon-db-tunnel"
}

func (p *remoteConfig) prepareDatabase() error {
	switch p.DBAuth {
	case "socket":
		if p.DatabaseKey == "" {
			return errors.New("SSH key only requires a dedicated database key")
		}
		p.DBUser = socketAccount
		p.DBPassword = ""
	case "", "password":
		if (p.DatabaseKey != "" || p.DBUser != "" || p.DBPassword != "") && (p.DatabaseKey == "" || p.DBUser == "" || p.DBPassword == "") {
			return errors.New("Password mode requires the tunnel key, MySQL user and password")
		}
	default:
		return errors.New("Unknown database authentication mode")
	}
	return nil
}

// SSH channel connections do not implement deadlines. Let the MySQL driver
// set deadlines on its side of a pipe and close the channel on cancellation.
func bridgeDatabase(remote io.ReadWriteCloser) net.Conn {
	local, relay := net.Pipe()
	go func() { defer relay.Close(); io.Copy(relay, remote) }()
	go func() { defer remote.Close(); defer relay.Close(); io.Copy(remote, relay) }()
	return local
}

func dbTransport(ctx context.Context, c *ssh.Client, mode string) (net.Conn, error) {
	if mode != "socket" {
		tcp, err := c.DialContext(ctx, "tcp", "127.0.0.1:3306")
		if err != nil {
			return nil, err
		}
		return bridgeDatabase(tcp), nil
	}
	// The dedicated authorized_keys entry forces the fixed local socket relay.
	// No database name, SQL or socket path is sent as a shell command.
	ch, requests, err := c.OpenChannel("session", nil)
	if err != nil {
		return nil, err
	}
	go ssh.DiscardRequests(requests)
	ok, err := ch.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{"vermon-db-socket"}))
	if err != nil || !ok {
		ch.Close()
		return nil, errors.New("SSH socket relay unavailable")
	}
	go io.Copy(io.Discard, ch.Stderr())
	return bridgeDatabase(ch), nil
}

func openDatabase(c *ssh.Client, p remoteConfig, schema string) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = p.DBUser
	cfg.Passwd = p.DBPassword
	cfg.DBName = schema
	cfg.MultiStatements = false
	cfg.Timeout = 8 * time.Second
	cfg.ReadTimeout = 20 * time.Second
	cfg.WriteTimeout = 20 * time.Second
	cfg.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) { return dbTransport(ctx, c, p.DBAuth) }
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	d := sql.OpenDB(connector)
	d.SetMaxOpenConns(1)
	return d, nil
}
func databaseHint(p remoteConfig, err error) string {
	var sqlErr *mysql.MySQLError
	if errors.As(err, &sqlErr) {
		switch sqlErr.Number {
		case 1044, 1142, 1143, 1227:
			return "The MySQL account does not have permission for this operation."
		case 1045, 1698:
			if p.DBAuth != "socket" {
				return "MySQL rejected the username or password."
			}
		case 1049:
			return "Database not found."
		case 1064:
			return "SQL syntax error. Check the selected statement."
		default:
			return "MySQL rejected the query."
		}
	}
	if p.DBAuth == "socket" {
		return "Check the vermon-db-socket SSH key, local socket relay and MySQL socket account."
	}
	return "Check the database tunnel and MySQL connection."
}
