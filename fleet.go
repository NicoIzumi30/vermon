package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type sample struct {
	TailnetIP string `json:"tailnet_ip"`
	OS        string `json:"os"`
	Network   string `json:"network"`
	Version   string `json:"version"`
	CPU       string `json:"cpu_stat"`
	Memory    string `json:"memory"`
	Uptime    string `json:"uptime"`
	Host      string `json:"hostname"`
	Disk      struct {
		Total *uint64 `json:"total_bytes"`
		Free  *uint64 `json:"available_bytes"`
	} `json:"disk"`
}

type usage struct {
	Percent  float64 `json:"percent"`
	Capacity uint64  `json:"capacity"`
}

func utilization(total, free, capacity uint64) *usage {
	if total == 0 || free > total || capacity == 0 {
		return nil
	}
	return &usage{100 * float64(total-free) / float64(total), capacity}
}

func memoryUsage(raw string) *usage {
	var total, available uint64
	var found bool
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "kB" {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 53)
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total = n
		case "MemAvailable:":
			available = n
			found = true
		}
	}
	if !found {
		return nil
	}
	return utilization(total, available, total*1024)
}

// Linux guest time is already included in user and nice.
func ticks(raw string) ([8]uint64, uint64) {
	var values [8]uint64
	fields := strings.Fields(strings.SplitN(raw, "\n", 2)[0])
	if len(fields) < 9 || fields[0] != "cpu" {
		return values, 0
	}
	for i := range values {
		v, e := strconv.ParseUint(fields[i+1], 10, 60)
		if e != nil {
			return values, 0
		}
		values[i] = v
	}
	return values, uint64(strings.Count(raw, "\ncpu"))
}

func cpuUsage(previous, current sample) *usage {
	a, n := ticks(previous.CPU)
	b, m := ticks(current.CPU)
	if n != m || n == 0 || previous.Host != current.Host {
		return nil
	}
	if previous.Uptime != "" && current.Uptime != "" {
		before, err := strconv.ParseFloat(strings.Split(previous.Uptime, " ")[0], 64)
		after, e := strconv.ParseFloat(strings.Split(current.Uptime, " ")[0], 64)
		if err != nil || e != nil || after <= before {
			return nil
		}
	}
	var total, idle uint64
	for i, v := range b {
		if v < a[i] {
			return nil
		}
		delta := v - a[i]
		total += delta
		if i == 3 || i == 4 {
			idle += delta
		}
	}
	return utilization(total, idle, n)
}

type resources struct {
	IP   string `json:"ip,omitempty"`
	CPU  *usage `json:"cpu"`
	RAM  *usage `json:"ram"`
	Disk *usage `json:"disk"`
	Host string `json:"host"`
}

func readings(old, latest []byte) resources {
	var a, b sample
	var result resources
	if json.Unmarshal(latest, &b) != nil {
		return result
	}
	if json.Unmarshal(old, &a) != nil {
		a = sample{}
	}
	return sampleUsage(a, b)
}
func sampleUsage(a, b sample) resources {
	var result resources
	result.Host = b.Host
	result.IP = b.TailnetIP
	result.RAM = memoryUsage(b.Memory)
	if b.Disk.Total != nil && b.Disk.Free != nil {
		result.Disk = utilization(*b.Disk.Total, *b.Disk.Free, *b.Disk.Total)
	}
	result.CPU = cpuUsage(a, b)
	return result
}

// Use the (server_id,received_at,id) index for both samples. Only derived
// values leave the server, never the full process or network snapshots.
func fleetResources(w http.ResponseWriter, r *http.Request) {
	rows, err := db.QueryContext(r.Context(), `SELECT s.id,
 (SELECT payload FROM telemetry WHERE server_id=s.id ORDER BY received_at DESC,id DESC LIMIT 1),
 (SELECT payload FROM telemetry WHERE server_id=s.id ORDER BY received_at DESC,id DESC LIMIT 1 OFFSET 1)
 FROM servers s WHERE s.last_seen>UTC_TIMESTAMP()-INTERVAL 90 SECOND`)
	if err != nil {
		fail(w, 503, "Resource readings unavailable")
		return
	}
	defer rows.Close()
	data := map[string]resources{}
	for rows.Next() {
		var id string
		var latest, old []byte
		if rows.Scan(&id, &latest, &old) != nil {
			fail(w, 500, "Cannot read telemetry")
			return
		}
		data[id] = readings(old, latest)
	}
	if rows.Err() != nil {
		fail(w, 503, "Resource readings unavailable")
		return
	}
	out(w, 200, data)
}

func fleetHistory(w http.ResponseWriter, r *http.Request) {
	span := map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 168 * time.Hour}[r.URL.Query().Get("range")]
	if span == 0 {
		fail(w, 400, "Invalid range")
		return
	}
	end := time.Now().UTC().Truncate(time.Microsecond)
	start := end.Add(-span)
	step := span.Microseconds() / 48
	// Group by a fixed window, including the left edge and excluding the right.
	rows, err := db.QueryContext(r.Context(), `SELECT s.id,
 47 - ((TIMESTAMPDIFF(MICROSECOND,t.received_at,NOW(6))-1) DIV ?) AS slot, COUNT(*)
 FROM servers s JOIN telemetry t ON t.server_id=s.id
 WHERE t.received_at>=DATE_SUB(NOW(6),INTERVAL ? SECOND) AND t.received_at<NOW(6) GROUP BY s.id,slot`, step, int(span.Seconds()))
	if err != nil {
		fail(w, 503, "History unavailable")
		return
	}
	defer rows.Close()
	data := map[string][]int{}
	for rows.Next() {
		var id string
		var slot, count int
		if rows.Scan(&id, &slot, &count) != nil || slot < 0 || slot >= 48 {
			fail(w, 500, "Cannot read history")
			return
		}
		if data[id] == nil {
			data[id] = make([]int, 48)
		}
		data[id][slot] = count
	}
	if rows.Err() != nil {
		fail(w, 503, "History unavailable")
		return
	}
	out(w, 200, map[string]any{"start": start, "step": step / 1000, "reports": data})
}
