package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestBoundedReport(t *testing.T) {
	var w limited
	if n, err := io.Copy(&w, io.LimitReader(strings.NewReader(strings.Repeat("a", 70000)), 70000)); err != nil || n != 70000 || w.buffer.Len() != 65536 || !w.truncated {
		t.Fatal(n, err, w.buffer.Len(), w.truncated)
	}
}
func TestCommand(t *testing.T) {
	r := cmd("printf", "example")
	if r["ok"] != true || r["output"] != "example" {
		t.Fatal(r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
