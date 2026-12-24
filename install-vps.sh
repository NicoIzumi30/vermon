#!/usr/bin/env bash
# Public bootstrap. Get the pinned command and private setup code from VERMON.
set +x
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
[[ $EUID == 0 ]] || { echo 'Run the command from VERMON with sudo.' >&2; exit 1; }
[[ ${1:-} =~ ^[a-f0-9]{64}$ ]] || { echo 'Missing archive checksum. Copy the command from Fleet Overview or Settings.' >&2; exit 1; }
work=$(mktemp -d /var/tmp/vermon-install.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
cd "$work"
curl -q -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 --retry 2 -o agent.zip https://raw.githubusercontent.com/NicoIzumi30/vermon/main/VERMON-Agent-v1.1.zip
printf '%s  agent.zip\n' "$1" | sha256sum --check --quiet || {
 echo 'The GitHub package differs from Central. Use the bundled installer from the dashboard.' >&2
 exit 1
}
if ! command -v unzip >/dev/null; then
 if command -v apt-get >/dev/null;then
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y unzip
 elif command -v dnf >/dev/null;then dnf install -y unzip
 else echo 'Install unzip first.' >&2;exit 1;fi
fi
unzip -q agent.zip
cd vermon-agent-v1
IFS= read -rsp 'Paste VERMON setup code: ' code </dev/tty
printf '\n'
printf '%s' "$code" | base64 -d >enrollment
unset code
bash install-all.sh "${2:-}"
