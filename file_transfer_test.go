package main

import (
	"context"
	"github.com/pkg/sftp"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestSFTPStreaming(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	srv, err := sftp.NewServer(a)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	client, err := sftp.NewClientPipe(b, b)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "large file.bin")
	const size = 65 << 20
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/", io.LimitReader(zeros{}, size))
	r.ContentLength = size
	if err = uploadFile(w, r, client, file); err != nil {
		t.Fatal(err)
	}
	if err = uploadFile(w, r, client, file); !os.IsExist(err) {
		t.Fatalf("overwrite: %v", err)
	}
	f, err := client.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	n, err := streamFile(w, b, io.Discard, f)
	f.Close()
	if err != nil || n != size {
		t.Fatalf("read %d: %v", n, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, request := range []*http.Request{httptest.NewRequest("PUT", "/", io.LimitReader(zeros{}, 12)), httptest.NewRequest("PUT", "/", io.LimitReader(zeros{}, 123)).WithContext(ctx)} {
		request.ContentLength = 123
		if uploadFile(w, request, client, filepath.Join(dir, "broken")) == nil {
			t.Fatal("published incomplete file")
		}
	}
	items, err := os.ReadDir(dir)
	if err != nil || len(items) != 1 || items[0].Name() != "large file.bin" {
		t.Fatal(items, err)
	}
}
