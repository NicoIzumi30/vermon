#!/usr/bin/env bash
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
die(){ echo "$*" >&2; exit 1; }
[[ $EUID == 0 && $(getent passwd root | cut -d: -f6) == /root ]] || die 'Expected root with home /root.'
source "$(dirname "$0")/managed-keys.sh"
ip=${2:-}
key=''
if [[ ${1:-} != --revoke ]];then
 [[ $ip =~ ^100\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]] || die 'Central must use Tailscale IPv4.'
 (( 10#${BASH_REMATCH[1]} >= 64 && 10#${BASH_REMATCH[1]} <= 127 && 10#${BASH_REMATCH[2]} <= 255 && 10#${BASH_REMATCH[3]} <= 255 )) || die 'Invalid Tailscale IP.'
 cfg=$(sshd -T -C "user=root,host=$ip,addr=$ip")
 grep -Eq '^permitrootlogin (yes|prohibit-password|without-password)$' <<<"$cfg" || die 'Root SSH key login disabled by sshd. No SSH policy changed.'
 grep -Fxq 'pubkeyauthentication yes' <<<"$cfg" || die 'SSH public key login disabled.'
 grep -Eq "^authorizedkeysfile (.* )?(%h/|/root/)?\.ssh/authorized_keys( |$)" <<<"$cfg" || die "Custom AuthorizedKeysFile preserved."
 [[ $1 != --check ]] || exit 0
 key=$(cat "$1")
 [[ $key =~ ^ssh-ed25519\ [A-Za-z0-9+/=]+$ ]] || die 'Expected a single Ed25519 public key.'
 ssh-keygen -lf "$1"
fi
file=/root/.ssh/authorized_keys
for path in /root /root/.ssh "$file"; do
 [[ ! -L $path ]] || die "Symlink refused: $path"
 if [[ -e $path ]];then
  [[ $(stat -c %u "$path") == 0 && $(stat -c %a "$path") =~ ^[0-7][0145][0145]$ ]] || die "Unexpected ownership or permissions: $path"
 fi
done
[[ ! -e $file || -f $file ]] || die 'Invalid authorized_keys.'
[[ -n $key || -e $file ]] || exit 0
[[ -d /root/.ssh ]] || mkdir -m 700 /root/.ssh
tmp=$(mktemp /root/.ssh/.vermon.XXXXXXXX)
trap 'rm -f -- "$tmp"' EXIT
old=/dev/null
if [[ -e $file ]];then old=$file;fi
root_keys "$ip" "$key" < "$old" > "$tmp"
cmp -s "$tmp" "$old" && exit 0
if [[ -s $file ]];then backup_keys root "$file";fi
mv -fT "$tmp" "$file"
if command -v restorecon >/dev/null; then restorecon "$file"; fi
echo 'Updated VERMON root SSH authorization.'
