#!/usr/bin/env bash
# Run on Central as the operator. Never send the private key to the target.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
[[ $EUID != 0 ]] || { echo "Jalankan tanpa sudo."; exit 1; }
[[ $# == 1 && $1 =~ ^[a-zA-Z_][a-zA-Z0-9_.-]*@100\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'Usage: bash scripts/prepare-db-key.sh user@100.x.y.z'; exit 1; }
target=$1
ip=${target#*@}
python3 - "$ip" <<'PY'
import ipaddress,sys
if ipaddress.ip_address(sys.argv[1]) not in ipaddress.ip_network("100.64.0.0/10"): sys.exit("Gunakan alamat IPv4 Tailscale.")
PY
key="$HOME/.ssh/vermon-db-socket-$ip"
installer=VERMON-Agent-v1.0/vermon-agent-v1/setup-database-socket.sh
mkdir -p "$HOME/.ssh"
if [[ ! -e $key && ! -e $key.pub ]]; then
 ssh-keygen -q -t ed25519 -N '' -f "$key" -C "vermon-db-socket-$ip"
fi
[[ -f $key && -O $key && ! -L $key ]] || { echo "Periksa kunci lama."; exit 1; }
chmod 600 "$key"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ssh-keygen -y -P '' -f "$key" > "$tmp/database.pub"
ssh-keygen -lf "$tmp/database.pub"
echo "Kunci privat untuk Settings: $key"
echo 'Hanya installer dan kunci publik yang akan disalin via SSH.'
dir=$(ssh "$target" 'umask 077; mktemp -d /tmp/vermon-db.XXXXXXXXXX')
[[ $dir =~ ^/tmp/vermon-db\.[a-zA-Z0-9]+$ ]] || exit 1
scp "$tmp/database.pub" "$installer" "$target:$dir/"
echo "Jalankan di $target setelah memeriksa installer:"
printf 'cd %s && sudo bash setup-database-socket.sh database.pub\n' "$dir"
