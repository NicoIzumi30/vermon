#!/usr/bin/env bash
set -euo pipefail
/usr/local/bin/vermon-agent --version
systemctl is-active vermon-agent
systemctl is-enabled vermon-agent
invocation=$(systemctl show vermon-agent -p InvocationID --value)
[[ -n $invocation ]] || exit 1
for i in {1..75}; do
 status=$(journalctl "_SYSTEMD_INVOCATION_ID=$invocation" -o cat --no-pager -n 12 | sed -n 's/.*telemetry HTTP \([0-9]*\)$/\1/p' | tail -1)
 case "$status" in
  202) echo 'Telemetry accepted (HTTP 202)'; exit 0;;
  401) echo 'Agent rejected. Check the registered ID and token in /etc/vermon/agent.env'; exit 1;;
  4*) echo "Telemetry rejected (HTTP $status). Check endpoint and configuration."; exit 1;;
 esac
 sleep 1
done
echo 'No accepted report. Check journalctl -u vermon-agent -n 30'
exit 1
