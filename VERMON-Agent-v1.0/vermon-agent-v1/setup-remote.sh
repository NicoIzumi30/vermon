#!/bin/bash
set -euo pipefail
# Configure a dedicated, non-root SSH account; no firewall or sshd changes.
[[ $EUID == 0 ]] || { echo 'Run with sudo'; exit 1; }
[[ -f ${1:-} && ( $# == 1 || ( $# == 2 && $2 == --reconcile ) ) ]] || { echo 'Usage: sudo bash setup-remote.sh /path/to/vermon.pub'; exit 1; }
command -v sshd >/dev/null || { echo 'Install openssh-server using your distribution package manager first.'; exit 1; }
key=$(cat "$1")
[[ $key != *$'\n'* && $key =~ ^ssh-ed25519\ [A-Za-z0-9+/=]+(\ .*)?$ ]] || { echo 'Provide one Ed25519 public key'; exit 1; }
ssh-keygen -l -f "$1" >/dev/null
if ! id vermon-remote >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash vermon-remote
fi
home=$(getent passwd vermon-remote | cut -d: -f6)
[[ $home == /home/vermon-remote ]] || { echo 'Unexpected account home'; exit 1; }
[[ ! -L $home && ! -L $home/.ssh && ! -L $home/.ssh/authorized_keys ]] || exit 1
source "$(dirname "$0")/managed-keys.sh"
as_remote(){ runuser -u vermon-remote -- "$@"; }
as_remote mkdir -p "$home/.ssh"
as_remote chmod 700 "$home/.ssh"
file="$home/.ssh/authorized_keys"
tmp=$(mktemp -d /run/vermon-keys.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
: > "$tmp/old"
if [[ -e $file ]]; then
 [[ -f $file ]] || exit 1
 as_remote cat "$file" > "$tmp/old"
 if [[ ${2:-} != --reconcile ]]; then
  awk -v blob="$(awk '{print $2}' "$1")" '($1=="ssh-ed25519" && $2==blob)||($2=="ssh-ed25519" && $3==blob){found=1} END{exit !found}' "$tmp/old" && exit 0
  echo 'Existing authorized_keys differs. Existing access unchanged.' >&2
  exit 1
 fi
fi
remote_keys "$key" < "$tmp/old" > "$tmp/new"
cmp -s "$tmp/old" "$tmp/new" && exit 0
if [[ -s $tmp/old ]]; then backup_keys vermon-remote "$tmp/old"; fi
as_remote bash -ec '
 f=$(mktemp "$1.XXXXXXXX")
 cat > "$f"
 chmod 600 "$f"
 mv -fT "$f" "$1"
' bash "$file" < "$tmp/new"
echo 'Terminal key installed.'
