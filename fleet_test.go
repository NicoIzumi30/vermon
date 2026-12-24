package main

import (
	"net/http/httptest"
	"testing"
)

func TestAgentReadings(t *testing.T) {
	a := []byte(`{"cpu_stat":"cpu 10 0 0 100 0 0 0 0 0 0\ncpu0 0\ncpu1 0","uptime":"1.5 0"}`)
	b := []byte(`{"cpu_stat":"cpu 35 0 0 170 5 0 0 0 15 0\ncpu0 0\ncpu1 0","uptime":"3.0 1","memory":"MemTotal: 1024 kB\nMemAvailable: 256 kB","disk":{"total_bytes":100,"available_bytes":40}}`)
	x := readings(a, b)
	if x.CPU == nil || *x.CPU != (usage{25, 2}) || x.RAM == nil || *x.RAM != (usage{75, 1048576}) || x.Disk == nil || *x.Disk != (usage{60, 100}) {
		t.Fatalf("unexpected usage: %+v %+v %+v", x.CPU, x.RAM, x.Disk)
	}
	if readings(nil, b).CPU != nil || readings(b, a).CPU != nil || readings(b, b).CPU != nil {
		t.Fatal("invalid CPU interval")
	}
	if readings(nil, b).RAM == nil {
		t.Fatal("first RAM sample missing")
	}
}
func TestUnavailableReadings(t *testing.T) {
	for _, input := range []string{`{}`, `{"disk":{"total_bytes":50},"memory":"MemTotal: 1 kB"}`, `{"disk":{"total_bytes":1,"available_bytes":2},"memory":"MemTotal: 1 kB\nMemAvailable: 2 kB"}`} {
		if x := readings(nil, []byte(input)); x != (resources{}) {
			t.Errorf("unexpected metrics %+v", x)
		}
	}
}

func TestPassiveFleetRead(t *testing.T) {
	for _, path := range []string{"servers", "audit", "fleet/resources", "fleet/history?range=1h"} {
		r := httptest.NewRequest("GET", "/api/v1/"+path, nil)
		if passiveFleetRead(r) {
			t.Fatal("manual request marked passive")
		}
		r.Header.Set("X-Vermon-Poll", "1")
		if !passiveFleetRead(r) {
			t.Fatal(path)
		}
		r.Method = "POST"
		if passiveFleetRead(r) {
			t.Fatal("POST marked passive")
		}
	}
}
