package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

type serviceUnit struct {
	Name        string `json:"name"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
	Control     bool   `json:"control"`
}

var serviceLine = regexp.MustCompile(`^(?:[●○×*]\s+)?(\S+\.service)\s+(\S+)\s+(\S+)\s+(\S+)(?:\s+(.*))?$`)
var ansiColor = regexp.MustCompile("\x1b\\[[0-9;]*m")

func parseServices(output string) []serviceUnit {
	units := []serviceUnit{}
	for _, line := range strings.Split(output, "\n") {
		fields := serviceLine.FindStringSubmatch(strings.TrimSpace(ansiColor.ReplaceAllString(line, "")))
		if fields == nil {
			continue
		}
		units = append(units, serviceUnit{fields[1], fields[2], fields[3], fields[4], fields[5], unitRE.MatchString(fields[1]) && fields[2] == "loaded"})
	}
	return units
}

func serverServices(w http.ResponseWriter, r *http.Request) {
	var name string
	var online bool
	var last sql.NullString
	var raw []byte
	err := db.QueryRowContext(r.Context(), `SELECT name,COALESCE(last_seen>UTC_TIMESTAMP()-INTERVAL 90 SECOND,0),
 DATE_FORMAT(last_seen,'%Y-%m-%dT%H:%i:%sZ'),
 (SELECT JSON_EXTRACT(payload,'$.services') FROM telemetry WHERE server_id=s.id ORDER BY received_at DESC,id DESC LIMIT 1)
 FROM servers s WHERE s.id=?`, r.PathValue("id")).Scan(&name, &online, &last, &raw)
	if err == sql.ErrNoRows {
		fail(w, 404, "Server not found")
		return
	}
	if err != nil {
		fail(w, 503, "Service data unavailable")
		return
	}
	var report struct {
		OK     bool   `json:"ok"`
		Output string `json:"output"`
	}
	var warning string
	switch {
	case len(raw) == 0:
		warning = "Waiting for the first service report."
	case json.Unmarshal(raw, &report) != nil || !report.OK:
		warning = "The agent could not list system services."
	case len(report.Output) >= 65536:
		warning = "The agent reached its output limit. Only complete entries are shown."
		report.Output = report.Output[:strings.LastIndexByte(report.Output, '\n')+1]
	}
	units := parseServices(report.Output)
	if warning == "" && len(units) == 0 && strings.TrimSpace(report.Output) != "" {
		warning = "The service report could not be parsed."
	}
	out(w, 200, map[string]any{"name": name, "online": online, "last_seen": last.String, "units": units, "warning": warning, "ok": report.OK})
}
