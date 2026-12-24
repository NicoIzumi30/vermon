#!/bin/bash
set -euo pipefail
[[ $EUID == 0 && $# -gt 0 ]] || { echo 'Usage: sudo bash setup-service-control.sh nginx.service [other.service]'; exit 1; }
id vermon-remote >/dev/null
command -v visudo >/dev/null
[[ $(command -v systemctl) == /usr/bin/systemctl ]] || exit 1
f=$(mktemp); trap 'rm -f "$f"' EXIT
if [[ ${VERMON_ALL_LOADED:-} == 1 ]]; then echo "# VERMON all loaded services" > "$f"; fi
for unit in "$@"; do
 [[ $unit =~ ^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$ ]] || exit 1
 [[ $(systemctl show -p LoadState --value "$unit") == loaded ]] || exit 1
 for action in start stop restart reload; do printf 'vermon-remote ALL=(root) NOPASSWD: /usr/bin/systemctl %s %s\n' "$action" "$unit" >> "$f"; done
done
visudo -cf "$f"
install -o root -g root -m 0440 "$f" /etc/sudoers.d/vermon-services
