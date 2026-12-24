#!/bin/bash
set -euo pipefail
# Configure a dedicated, non-root SSH account; no firewall or sshd changes.
[[ $EUID == 0 ]] || { echo 'Run with sudo'; exit 1; }
[[ $# == 1 && -f $1 ]] || { echo 'Usage: sudo bash setup-remote.sh /path/to/vermon.pub'; exit 1; }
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
install -d -m 700 -o vermon-remote -g "$(id -gn vermon-remote)" "$home/.ssh"
file="$home/.ssh/authorized_keys"
if [[ -e $file ]]; then
 [[ -f $file ]] || exit 1
 if runuser -u vermon-remote -- awk -v blob="$(awk '{print $2}' "$1")" '($1=="ssh-ed25519" && $2==blob)||($2=="ssh-ed25519" && $3==blob){found=1} END{exit !found}' "$file";then
  echo 'Existing SSH key verified.'
  exit 0
 fi
 echo 'Existing authorized_keys differs. Existing access unchanged.' >&2;exit 1
fi
printf 'no-agent-forwarding,no-port-forwarding,no-X11-forwarding %s\n' "$key" | install -m 600 -o vermon-remote -g "$(id -gn vermon-remote)" /dev/stdin "$file"
echo 'SSH host key fingerprint (verify independently on the client):'
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
echo 'Account configured. Verify SSH service and existing network access; no firewall changes were made.'
