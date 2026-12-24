#!/bin/bash
set -euo pipefail
[[ $EUID == 0 && $# == 1 && -f $1 ]] || { echo 'Usage: sudo bash setup-database.sh database.pub'; exit 1; }
key=$(cat "$1")
[[ $key != *$'\n'* && $key =~ ^ssh-ed25519\ [A-Za-z0-9+/=]+(\ .*)?$ ]] || exit 1
ssh-keygen -lf "$1" >/dev/null
command -v sshd >/dev/null
sshd -t
if id vermon-db-tunnel >/dev/null 2>&1; then echo 'Existing tunnel account: review manually; no changes made'; exit 1; fi
conf=/etc/ssh/sshd_config
[[ -f $conf && ! -L $conf ]] || exit 1
backup=$(mktemp /etc/ssh/sshd_config.vermon.XXXXXX)
cp -p "$conf" "$backup"
created=0
rollback(){ cp -p "$backup" "$conf"; if [[ $created == 1 ]]; then userdel -r vermon-db-tunnel || true; fi; echo 'Setup failed; SSH configuration restored' >&2; }
trap rollback ERR
useradd --create-home --shell /bin/bash vermon-db-tunnel
created=1
home=/home/vermon-db-tunnel
install -d -m 700 -o vermon-db-tunnel -g "$(id -gn vermon-db-tunnel)" "$home/.ssh"
printf 'restrict,port-forwarding,permitopen="127.0.0.1:3306" %s\n' "$key" | install -m 600 -o vermon-db-tunnel -g "$(id -gn vermon-db-tunnel)" /dev/stdin "$home/.ssh/authorized_keys"
cat >> "$conf" <<'CONFIG'

# VERMON database-only SSH account
Match User vermon-db-tunnel
    AuthenticationMethods publickey
    PasswordAuthentication no
    KbdInteractiveAuthentication no
    AllowTcpForwarding local
    PermitOpen 127.0.0.1:3306
    AllowStreamLocalForwarding no
    AllowAgentForwarding no
    X11Forwarding no
    PermitTTY no
    PermitTunnel no
    MaxSessions 0
    ForceCommand /bin/false
Match all
CONFIG
sshd -t
actual=$(sshd -T -C user=vermon-db-tunnel,host=localhost,addr=127.0.0.1)
for rule in 'allowtcpforwarding local' 'permitopen 127.0.0.1:3306' 'maxsessions 0' 'authenticationmethods publickey' 'allowstreamlocalforwarding no'; do grep -Fxq "$rule" <<< "$actual"; done
systemctl reload ssh
trap - ERR
printf 'Database tunnel configured. Original SSH config: %s\n' "$backup"
