#!/usr/bin/env bash
# Dedicated MySQL/MariaDB socket identity. Run on the database host.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
die(){ echo "$*" >&2; exit 1; }
[[ $EUID == 0 && -f ${1:-} && ( $# -eq 1 || ( $# -eq 2 && $2 == --full-all ) ) ]] || die 'Usage: sudo bash setup-database-socket.sh database.pub'
for tool in ssh-keygen sshd runuser useradd userdel socat; do
 command -v "$tool" >/dev/null || die "Missing $tool. Install it first."
done
[[ -x /usr/bin/socat ]] || die 'Expected /usr/bin/socat.'
client=$(command -v mysql || command -v mariadb) || die 'Install the MySQL or MariaDB client.'
account=vermon-db-socket
home=/var/lib/vermon-db-socket
key=$(cat "$1")
[[ $key != *$'\n'* && $key =~ ^ssh-ed25519\ ([A-Za-z0-9+/=]+)(\ .*)?$ ]] || die 'Provide one dedicated Ed25519 public key.'
key="ssh-ed25519 ${BASH_REMATCH[1]}"
ssh-keygen -lf <(printf '%s\n' "$key") || die 'Invalid public key.'
existing=0
if id "$account" >/dev/null 2>&1; then
 [[ $(getent passwd "$account" | cut -d: -f6) == "$home" && ! -L $home && ! -L $home/.ssh ]] || die 'Unexpected Linux account home.'
 existing=1
elif [[ -e $home || -L $home ]]; then die 'Existing home without account. No change made.'
fi
sshd -t
# Keep the initial socket login for hosts where sudo mysql already works.
set +x
admin_options=()
admin_file=''
cleanup_admin(){
 if [[ -n $admin_file ]]; then rm -f -- "$admin_file"; fi
}
trap cleanup_admin EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
admin(){ "$client" "${admin_options[@]}" --protocol=SOCKET -uroot --batch --skip-column-names --raw -e "$1"; }
if ! socket=$(admin 'SELECT @@socket' 2>&1); then
 case "$socket" in
  *'ERROR 1045 '*|*'ERROR 1698 '*) ;;
  *) die "$socket";;
 esac
 echo 'Login otomatis root MySQL ditolak. Password hanya digunakan selama setup lokal.' >&2
 IFS= read -rs -p 'Password root MySQL (bukan password sudo): ' admin_password || die 'Input dibatalkan.'
 printf '\n' >&2
 [[ -n $admin_password ]] || die 'Password kosong. Setup dibatalkan.'
 admin_file=$(mktemp /run/vermon-mysql.XXXXXXXX)
 # Quote option values, including literal backslashes, spaces, quotes and #.
 admin_password=${admin_password//\\/\\\\}
 admin_password=${admin_password//\"/\\\"}
 printf '[client]\npassword="%s"\n' "$admin_password" > "$admin_file"
 unset admin_password
 admin_options=("--defaults-extra-file=$admin_file")
 socket=$(admin 'SELECT @@socket') || die 'Login MySQL gagal. Periksa dengan sudo mysql -u root -p. Tidak ada akun dibuat.'
fi
[[ -S $socket && $socket =~ ^/[a-zA-Z0-9_./-]+$ ]] || die 'A local Unix socket on this host is required.'
[[ $(admin "SELECT COUNT(*) FROM mysql.user WHERE User='$account'") == "$existing" ]] || die 'Database and Linux identities do not match. No change made.' 
plugin=$(admin "SELECT PLUGIN_NAME FROM INFORMATION_SCHEMA.PLUGINS WHERE PLUGIN_NAME IN ('auth_socket','unix_socket') AND PLUGIN_STATUS='ACTIVE' LIMIT 1")
case "$plugin" in
 auth_socket) auth="WITH auth_socket";;
 unix_socket) auth="VIA unix_socket";;
 *) die 'No active auth_socket (MySQL) or unix_socket (MariaDB) plugin. Enable the appropriate plugin first. No changes made.';;
esac
echo "Local socket: $socket ($plugin)"
authorized="restrict,command=\"/usr/bin/socat STDIO UNIX-CONNECT:$socket\" $key"
rotate=0
if ((existing)); then
 [[ $(admin "SELECT COUNT(*) FROM mysql.user WHERE User='$account' AND Host='localhost' AND plugin='$plugin'") == 1 ]] || die 'Existing database identity is not the expected socket account.'
 file=$home/.ssh/authorized_keys
 for path in "$home" "$home/.ssh" "$file"; do
  [[ ! -L $path && $(stat -c %u "$path") == 0 && $(stat -c %a "$path") =~ ^[0-7][0145][0145]$ ]] || die 'Unsafe socket account permissions.'
 done
 [[ -f $file ]] || die 'Missing database key.'
 old=$(cat "$file")
 if [[ $old != "$authorized" ]]; then
  [[ ${2:-} == --full-all ]] || die "Existing database key preserved."
  source "$(dirname "$0")/managed-keys.sh"
  [[ ${2:-} == --full-all ]] && socket_key_matches "$socket" "$old" || die 'Custom database key or socket preserved.'
  backup_keys vermon-db-socket "$file"
  rotate=1
 fi
fi
listing=$(admin "SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE LOWER(SCHEMA_NAME) NOT IN ('mysql','information_schema','performance_schema','sys') ORDER BY SCHEMA_NAME")
[[ -n $listing ]] || die 'No application databases found.'
printf '%s\n' "$listing"
if [[ ${2:-} == --full-all ]];then
 mode=FULL
 schema=ALL
else
 read -rp 'Access mode [READ/FULL]: ' mode
 read -rp 'Database name or ALL for all listed databases: ' schema
fi
case ${mode^^} in
 READ) privileges=SELECT;;
 FULL) privileges='ALL PRIVILEGES';;
 *) die 'Choose READ or FULL.';;
esac
if [[ $schema == ALL ]]; then
 mapfile -t schemas <<<"$listing"
else
 schemas=("$schema")
fi
partial=$(admin "SHOW VARIABLES LIKE 'partial_revokes'")
grants=()
for schema in "${schemas[@]}"; do
 [[ $schema =~ ^[a-zA-Z0-9_-]{1,64}$ ]] || die 'Use database names with letters, digits, hyphens or underscores.'
 case ${schema,,} in mysql|information_schema|performance_schema|sys) die 'Choose an application database.';; esac
 [[ $(admin "SELECT COUNT(*) FROM INFORMATION_SCHEMA.SCHEMATA WHERE BINARY SCHEMA_NAME='$schema'") == 1 ]] || die 'Unknown database.'
 grantname=$schema
 if [[ $partial != *$'\tON' ]]; then grantname=${schema//_/\\_}; fi
 grants+=("GRANT $privileges ON \`$grantname\`.* TO '$account'@'localhost'")
done
echo "Grant $privileges to $account on:"
printf '  %s\n' "${schemas[@]}"
if [[ $privileges != SELECT ]]; then
 echo 'WARNING: FULL allows changing data and dropping tables or selected databases.'
fi
if [[ ${2:-} != --full-all ]];then
 read -rp 'Type YES to continue: ' answer
 [[ $answer == YES ]] || die 'Cancelled.'
fi
linux_created=0
db_created=0
home_created=0
rollback(){
 result=$?
 trap - EXIT
 if ((result!=0));then
  if ((home_created));then
   rm -f "$home/.ssh/authorized_keys" "$home/.ssh/key.new"
   rmdir "$home/.ssh" "$home" || true
  fi
  if ((db_created));then admin "DROP USER '$account'@'localhost'" || echo 'Check database rollback.' >&2;fi
  if ((linux_created));then userdel "$account" || echo 'Check Linux account rollback.' >&2;fi
 fi
 cleanup_admin
 exit "$result"
}
trap rollback EXIT
if ((!existing)); then
useradd --system --no-create-home --home-dir "$home" --shell /bin/sh "$account"
linux_created=1
mkdir -m 755 "$home"
home_created=1
mkdir -m 755 "$home/.ssh"
admin "CREATE USER '$account'@'localhost' IDENTIFIED $auth"
db_created=1
fi
for i in "${!schemas[@]}"; do
 schema=${schemas[$i]}
 admin "${grants[$i]}" || die "Grant failed on $schema. Review any permissions already added to an existing account."
 identity=$(runuser -u "$account" -- "$client" --no-defaults --protocol=SOCKET --socket="$socket" --user="$account" --database="$schema" -NBe 'SELECT CURRENT_USER()')
 [[ $identity == "$account@localhost" ]] || die 'Socket identity check failed.'
 echo "Verified: $identity on $schema"
done
if ((!existing || rotate));then
 staged=$(mktemp "$home/.ssh/key.XXXXXXXX")
 printf '%s\n' "$authorized" > "$staged"
 chmod 0644 "$staged"
 mv -fT "$staged" "$home/.ssh/authorized_keys"
fi
admin "SHOW GRANTS FOR '$account'@'localhost'"
echo "Ready: $privileges on ${#schemas[@]} database(s). In VERMON select SSH key only."
