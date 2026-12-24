#!/usr/bin/env bash
# Upgrade an existing central installation only. Leave the environment and schema untouched.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $EUID == 0 ]] || { echo "Run sudo bash scripts/update.sh"; exit 1; }
bin=/opt/vermon/vermon
[[ -x "$bin" && -f /etc/vermon/vermon.env ]] || { echo "Existing central installation required."; exit 1; }
[[ $(systemctl show vermon.service -p ExecStart --value) == *"path=$bin ;"* ]] || { echo "Check the systemd executable path. No change made."; exit 1; }
port=$(sed -n 's/^VERMON_PORT=//p' /etc/vermon/vermon.env)
port=${port:-8080}
[[ $port =~ ^[1-9][0-9]{3,4}$ && $port -ge 1024 && $port -le 65535 ]] || { echo "Invalid VERMON_PORT"; exit 1; }
case $(uname -m) in
 x86_64) binary=vermon-ui;;
 aarch64|arm64) binary=vermon-ui-arm64;;
 *) echo 'Unsupported CPU'; exit 1;;
esac
sha256sum --check "$binary.sha256"
if cmp -s "$binary" "$bin" && systemctl is-active --quiet vermon && curl --max-time 3 -fsS http://127.0.0.1:${port}/health; then echo "Already up to date.";exit 0;fi
backup="$bin.backup.$(date +%Y%m%d-%H%M%S).$$"
cp -p "$bin" "$backup"
echo "Backup: $backup"
stage=$(mktemp /opt/vermon/.update.XXXXXX)
trap 'rm -f "$stage"' EXIT
install -m 0755 "$binary" "$stage"
[[ $(sha256sum "$stage" | cut -d' ' -f1) == $(cut -d' ' -f1 "$binary.sha256") ]]
mv -f "$stage" "$bin"
if systemctl restart vermon; then
 for i in {1..20}; do
  if systemctl is-active --quiet vermon &&
   curl -fsS --max-time 3 http://127.0.0.1:${port}/health >/dev/null &&
   entry=$(curl -fsS --max-time 3 http://127.0.0.1:${port}/ | grep -oE '/static/assets/index-[A-Za-z0-9_-]+\.js') &&
   [[ -n "$entry" ]] &&
   curl -fsS --max-time 3 "http://127.0.0.1:${port}$entry" >/dev/null; then
   echo 'Central health and embedded UI checks passed.'
   exit 0
  fi
  sleep 1
 done
fi
echo "Update failed. Restoring $backup" >&2
cp -p "$backup" "$stage"
mv -f "$stage" "$bin"
systemctl restart vermon
echo 'Previous binary restored. Inspect journalctl -u vermon -n 50.' >&2
exit 1
