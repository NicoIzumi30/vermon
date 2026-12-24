package main

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
)

func uptimeSeconds(s string) float64 {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// /proc/net/dev lists received and transmitted bytes eight columns apart.
func interfaces(raw string) map[string][2]uint64 {
	data := map[string][2]uint64{}
	for _, line := range strings.Split(raw, "\n") {
		name, values, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		fields := strings.Fields(values)
		if !ok || name == "lo" || name == "" || len(fields) < 16 {
			continue
		}
		rx, e1 := strconv.ParseUint(fields[0], 10, 64)
		tx, e2 := strconv.ParseUint(fields[8], 10, 64)
		if e1 == nil && e2 == nil {
			data[name] = [2]uint64{rx, tx}
		}
	}
	return data
}

func networkRate(a, b sample) *[2]float64 {
	start, end := uptimeSeconds(a.Uptime), uptimeSeconds(b.Uptime)
	if a.Host != b.Host || start == 0 || end-start < 0.01 {
		return nil
	}
	prior := interfaces(a.Network)
	var rate [2]float64
	found := false
	for name, pair := range interfaces(b.Network) {
		prev, ok := prior[name]
		if !ok || pair[0] < prev[0] || pair[1] < prev[1] {
			continue
		}
		found = true
		for i, n := range pair {
			rate[i] += float64(n-prev[i]) * 8 / 1e6 / (end - start)
		}
	}
	if !found {
		return nil
	}
	return &rate
}

func systemName(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(value, "\"' ")
		}
	}
	return ""
}

type serverEvent struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	At      int64  `json:"at"`
}

func serverOverview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rows, err := db.QueryContext(r.Context(), `SELECT payload FROM telemetry WHERE server_id=? ORDER BY received_at DESC,id DESC LIMIT 25`, id)
	if err != nil {
		fail(w, 503, "Telemetry unavailable")
		return
	}
	defer rows.Close()
	var samples [25]sample
	n := 0
	for rows.Next() {
		var raw []byte
		if rows.Scan(&raw) != nil {
			fail(w, 500, "Cannot read telemetry")
			return
		}
		if json.Unmarshal(raw, &samples[n]) != nil {
			samples[n] = sample{}
		}
		n++
	}
	if rows.Err() != nil {
		fail(w, 503, "Telemetry unavailable")
		return
	}
	points := make([]resources, 0, 24)
	for i := min(23, n-1); i >= 0; i-- {
		points = append(points, sampleUsage(samples[i+1], samples[i]))
	}
	latest := samples[0]
	result := map[string]any{"points": points, "os": systemName(latest.OS), "version": latest.Version, "uptime": uptimeSeconds(latest.Uptime), "network": networkRate(samples[1], latest)}
	events, err := db.QueryContext(r.Context(), `SELECT kind,message,CAST(UNIX_TIMESTAMP(created_at) AS UNSIGNED) FROM (
 (SELECT 'Audit' AS kind,action AS message,created_at FROM audit WHERE server_id=? ORDER BY id DESC LIMIT 8)
 UNION ALL
 (SELECT kind,message,created_at FROM alerts WHERE server_id=? ORDER BY id DESC LIMIT 8)
 ) AS recent ORDER BY created_at DESC LIMIT 8`, id, id)
	if err == nil {
		defer events.Close()
		list := []serverEvent{}
		for events.Next() {
			var e serverEvent
			if err = events.Scan(&e.Kind, &e.Message, &e.At); err != nil {
				break
			}
			list = append(list, e)
		}
		if err == nil && events.Err() == nil {
			result["events"] = list
		}
	}
	out(w, 200, result)
}
