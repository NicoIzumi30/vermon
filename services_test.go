package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServiceReport(t *testing.T) {
	units := parseServices("  nginx.service loaded active running Web server\n● broken.service loaded failed failed Broken\n× old.service not-found inactive dead Old\n\x1b[31mbackup@daily.service\x1b[0m loaded active exited Done\nweird;unit.service loaded active running Invalid\nwarning: access denied\ntruncated.service loaded\n")
	if len(units) != 5 || units[0].Description != "Web server" || !units[0].Control || units[1].Active != "failed" || units[2].Control || units[3].Sub != "exited" || units[4].Control {
		t.Fatalf("wrong service rows: %+v", units)
	}
}

func TestServicePolling(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/servers/{id}/services", func(w http.ResponseWriter, r *http.Request) {
		if !passiveFleetRead(r) {
			t.Error("service polling would extend session")
		}
	})
	req := httptest.NewRequest("GET", "/api/v1/servers/node-01/services", nil)
	req.Header.Set("X-Vermon-Poll", "1")
	mux.ServeHTTP(httptest.NewRecorder(), req)
}

func TestServicePermissionInput(t *testing.T) {
	if !validServiceControl("nginx.service", "stop") || validServiceControl("nginx", "stop") || validServiceControl("nginx.service", "terminate") {
		t.Fatal("service permission check must use the same validation as control")
	}
}
