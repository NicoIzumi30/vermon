package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOverviewNetwork(t *testing.T) {
	a := sample{Uptime: "30.0 0", Network: "lo: 500 0 0 0 0 0 0 0 600 0 0 0 0 0 0 0\neth0: 50 0 0 0 0 0 0 0 60 0 0 0 0 0 0 0"}
	b := sample{Uptime: "40.0 0", Network: "lo: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\neth0: 1250050 0 0 0 0 0 0 0 2500060 0 0 0 0 0 0 0"}
	if rate := networkRate(a, b); rate == nil || *rate != [2]float64{1, 2} {
		t.Fatal(rate)
	}
	if networkRate(b, a) != nil || networkRate(a, a) != nil || networkRate(sample{}, b) != nil {
		t.Fatal("invalid interval")
	}
	a.Uptime = "50"
	if networkRate(b, a) != nil {
		t.Fatal("counter reset")
	}
	if systemName("ID=ubuntu\nPRETTY_NAME=\"Ubuntu Linux\"\n") != "Ubuntu Linux" {
		t.Fatal("OS")
	}
}
func TestOverviewPolling(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/servers/{id}/overview", func(w http.ResponseWriter, r *http.Request) {
		if !passiveFleetRead(r) {
			t.Error("overview polling would extend session")
		}
	})
	req := httptest.NewRequest("GET", "/api/v1/servers/node-01/overview", nil)
	req.Header.Set("X-Vermon-Poll", "1")
	mux.ServeHTTP(httptest.NewRecorder(), req)
}
