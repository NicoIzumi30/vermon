package main

import "testing"

func TestCentralAddress(t *testing.T) {
	for port, want := range map[string]string{"": "127.0.0.1:8080", "8081": "127.0.0.1:8081", "65535": "127.0.0.1:65535"} {
		got, err := centralAddress(port)
		if err != nil || got != want {
			t.Fatal(port, got, err)
		}
	}
	for _, bad := range []string{"0", "443", "65536", "0.0.0.0:8080", "08080", "abc"} {
		if _, err := centralAddress(bad); err == nil {
			t.Fatal(bad)
		}
	}
}
