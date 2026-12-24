#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
[[ $EUID == 0 ]] || { echo 'Run with sudo'; exit 1; }
case $(uname -m) in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) echo "Unsupported CPU"; exit 1;; esac
sha256sum --check --quiet SHA256SUMS
umask 077
envfile=/etc/vermon/agent.env
install -d -m 700 /etc/vermon
if [[ ! -f $envfile ]]; then
  read -rp 'VERMON HTTPS origin or telemetry URL: ' endpoint
  endpoint=${endpoint%/}
  [[ $endpoint == */api/v1/agent/telemetry ]] || endpoint+=/api/v1/agent/telemetry
  read -rp 'Agent ID registered in Fleet Overview: ' agent_id
  read -rsp 'Agent token from the same registration: ' token; echo
  [[ $endpoint =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?/api/v1/agent/telemetry$ && $agent_id =~ ^[a-zA-Z0-9_-]{1,64}$ && $token =~ ^[A-Za-z0-9._~-]+$ ]] || { echo 'Invalid endpoint, ID or token'; exit 1; }
  printf 'VERMON_ENDPOINT=%s\nVERMON_TOKEN=%s\nVERMON_ID=%s\nVERMON_INTERVAL=30\n' "$endpoint" "$token" "$agent_id" > "$envfile"
else
  for key in VERMON_ID VERMON_ENDPOINT VERMON_TOKEN; do grep -Eq "^${key}=.+" "$envfile" || { echo "Missing $key in $envfile"; exit 1; }; done
  echo "Keeping existing agent identity and settings."
fi
chmod 600 "$envfile"
id vermon-agent >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin vermon-agent
bin=/usr/local/bin/vermon-agent
if [[ -f $bin ]]; then cp -p "$bin" "$bin.previous"; fi
install -m 755 "vermon-agent-$arch" "$bin.new"
mv "$bin.new" "$bin"
install -m 644 vermon-agent.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable vermon-agent
systemctl restart vermon-agent
bash health.sh
