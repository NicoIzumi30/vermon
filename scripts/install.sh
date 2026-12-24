#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $EUID == 0 ]] || { echo 'Run with sudo'; exit 1; }
for c in go mysql tailscale systemctl openssl curl; do command -v "$c" >/dev/null || { echo "Missing $c"; exit 1; }; done
[[ -f /etc/vermon/vermon.env ]] || { echo 'Create /etc/vermon/vermon.env first (see DEPLOY.md)'; exit 1; }
[[ $(stat -c '%a:%u' /etc/vermon/vermon.env) == 600:0 ]] || { echo 'Environment must be root-owned mode 600'; exit 1; }
port=$(sed -n 's/^VERMON_PORT=//p' /etc/vermon/vermon.env)
port=${port:-8080}
[[ $port =~ ^[1-9][0-9]{3,4}$ && $port -ge 1024 && $port -le 65535 ]] || { echo "Invalid VERMON_PORT"; exit 1; }
bash scripts/build-assets.sh
go mod tidy
go test ./...
go build -buildvcs=false -trimpath -o /tmp/vermon-build-$$ .
trap 'rm -f /tmp/vermon-build-$$' EXIT
mysql -u root -p vermon < schema.sql
# Existing preview databases require the explicit migration before installation.
mysql -u root -p vermon -N -e "SELECT last_seen FROM sessions LIMIT 0" >/dev/null
getent passwd vermon >/dev/null || useradd --system --no-create-home --shell /usr/sbin/nologin vermon
install -d -m 0755 /opt/vermon
if [[ -f /opt/vermon/vermon ]]; then cp -p /opt/vermon/vermon /opt/vermon/vermon.previous; fi
install -m 0755 /tmp/vermon-build-$$ /opt/vermon/vermon.new
mv /opt/vermon/vermon.new /opt/vermon/vermon
install -m 0644 vermon.service /etc/systemd/system/vermon.service
systemctl daemon-reload
systemctl enable vermon
systemctl restart vermon
for i in {1..20}; do if curl -fsS http://127.0.0.1:${port}/health; then echo; echo 'Local health passed. Configure Tailscale Serve per DEPLOY.md.'; exit 0; fi; sleep 1; done
systemctl stop vermon
 echo 'Health failed; service stopped. Inspect journalctl -u vermon.' >&2
exit 1
