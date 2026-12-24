#!/usr/bin/env bash
# Run from the per-server bundle issued by VERMON Central.
set +x
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
cd "$(dirname "$0")"
die(){ echo "VERMON: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || die 'Jalankan dengan sudo bash.'
[[ -f enrollment && ! -L enrollment && $(stat -c %u enrollment) == 0 ]] || die 'Unduh installer dari Fleet Overview atau Settings. File ini memerlukan enrollment khusus server.'
sha256sum --check --quiet SHA256SUMS
mapfile -t fields < enrollment
[[ ${#fields[@]} == 4 ]] || die 'Enrollment tidak lengkap.'
origin=${fields[0]}
agent_id=${fields[1]}
agent_token=${fields[2]}
ticket=${fields[3]}
unset fields
[[ $origin =~ ^https://[a-zA-Z0-9.-]+(:[0-9]+)?$ && $agent_id =~ ^[a-zA-Z0-9_-]{1,64}$ && $ticket =~ ^[a-zA-Z0-9_-]+$ ]] || die 'Enrollment tidak valid.'
endpoint="$origin/api/v1/agent/telemetry"
envfile=/etc/vermon/agent.env
case $(uname -m) in x86_64|aarch64|arm64) ;; *) die 'CPU tidak didukung.';; esac
[[ -d /run/systemd/system ]] || die 'Butuh systemd.'
exec 9>/run/vermon-install.lock
flock -n 9 || die 'Installer lain sedang berjalan.'
[[ ! -L /etc/vermon && ! -L $envfile ]] || die 'Periksa symlink konfigurasi.'
if [[ -e $envfile ]];then
 [[ -f $envfile && $(stat -c %u "$envfile") == 0 ]] || die 'Periksa pemilik agent.env.'
 grep -Fxq "VERMON_ID=$agent_id" "$envfile" && grep -Fxq "VERMON_ENDPOINT=$endpoint" "$envfile" || die 'Agent lain sudah terpasang. Identitas lama dipertahankan.'
 current=$(sed -n 's/^VERMON_TOKEN=//p' "$envfile")
 [[ -z $agent_token || $current == "$agent_token" ]] || die 'Token berbeda. Tidak ada konfigurasi yang ditimpa.'
 agent_token=$current
fi
[[ $agent_token =~ ^[a-f0-9]{64}$ ]] || die 'Butuh token awal dari Add server atau agent.env yang sudah terpasang.'
echo "VERMON · $agent_id · $origin"
command -v tailscale >/dev/null || die 'Pasang dan hubungkan Tailscale di VPS terlebih dahulu.'
ip=$(tailscale ip -4 | head -1) || die 'Jalankan sudo tailscale up lalu ulangi installer.'
[[ $ip =~ ^100\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$ ]] || die 'Tailscale IPv4 belum tersedia.'
database=false
if [[ -S /run/mysqld/mysqld.sock || -S /var/lib/mysql/mysql.sock || -S /tmp/mysql.sock ]] || systemctl is-active --quiet mysql.service mariadb.service mysqld.service || pgrep -x 'mysqld|mariadbd' >/dev/null; then
 database=true
fi
packages=()
command -v curl >/dev/null || packages+=(curl)
command -v sshd >/dev/null && command -v ssh-keygen >/dev/null || packages+=(openssh-server)
command -v visudo >/dev/null || packages+=(sudo)
if [[ $database == true ]];then
 command -v socat >/dev/null || packages+=(socat)
 if ! command -v mysql >/dev/null && ! command -v mariadb >/dev/null;then
  if command -v apt-get >/dev/null;then packages+=(default-mysql-client);else packages+=(mariadb);fi
 fi
fi
if ((${#packages[@]}));then
 if command -v apt-get >/dev/null;then
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y "${packages[@]}"
 elif command -v dnf >/dev/null;then
  dnf install -y "${packages[@]}"
 else die "Pasang dependensi: ${packages[*]}";fi
fi
echo '[1/5] Memeriksa SSH dan identitas VPS'
if ! systemctl is-active --quiet ssh.service sshd.service ssh.socket;then
 systemctl enable --now ssh.service || systemctl enable --now sshd.service
fi
sshd -t
fingerprint=$(ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}')
[[ $fingerprint =~ ^SHA256:[a-zA-Z0-9+/]{43}$ ]] || die 'Host key Ed25519 tidak tersedia.'
echo "$ip · $fingerprint"
work=$(mktemp -d /run/vermon-setup.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
root=false
pin=()
if [[ ${1:-} == --root ]];then
 root=true
 host=${origin#https://}
 host=${host%%:*}
 central=$(getent ahostsv4 "$host" | awk 'NR==1{print $1}') || die 'DNS Central gagal.'
 bash setup-root.sh --check "$central"
 port=443
 if [[ ${origin#https://} == *:* ]]; then port=${origin##*:};fi
 pin=(--noproxy '*' --resolve "$host:$port:$central")
 echo "Root Terminal & SFTP · akses penuh dari Central $central"
fi
echo '[2/5] Memasangkan kunci publik dengan Central'
request(){ printf '{"host":"%s","fingerprint":"%s","token":"%s","ticket":"%s","database":%s,"root":%s}' "$ip" "$fingerprint" "$agent_token" "$ticket" "$database" "$root" |
 curl -q "${pin[@]}" --silent --show-error --max-time 65 --proto '=https' -H "Origin: $origin" -H 'Content-Type: application/json' --data-binary @- -o "$work/$1" -w '%{http_code}' "$origin/api/v1/agent/setup/$agent_id$2"; }
status=$(request keys "") || die 'Central tidak dapat dijangkau via HTTPS.'
[[ $status == 200 ]] || { cat "$work/keys" >&2;die "Pairing gagal (HTTP $status)."; }
mapfile -t keys < "$work/keys"
[[ ${keys[0]} == true || ${keys[0]} == false ]] || die 'Respons Central tidak valid.'
count=1
if [[ $database == true ]];then count=2;fi
if [[ $root == true ]];then count=$((count+1));fi
[[ ${#keys[@]} == $((count+1)) ]] || die 'Versi Central tidak cocok dengan installer.'
for ((i=1;i<=count;i++));do
 [[ ${keys[i]} =~ ^ssh-ed25519\ [a-zA-Z0-9+/=]+$ ]] || die 'Kunci publik tidak valid.'
 printf '%s\n' "${keys[i]}" >"$work/$i.pub"
 ssh-keygen -lf "$work/$i.pub"
done
if [[ ! -e $envfile ]];then
 install -d -m 700 /etc/vermon
 printf 'VERMON_ENDPOINT=%s\nVERMON_TOKEN=%s\nVERMON_ID=%s\nVERMON_INTERVAL=30\n' "$endpoint" "$agent_token" "$agent_id" > "$work/agent.env"
 install -m 600 "$work/agent.env" "$envfile"
fi
failed=0
echo '[3/5] Mengaktifkan telemetry'
bash install-monitor.sh || { echo "Telemetry gagal"; failed=1; }
echo '[4/5] Mengatur Terminal, SFTP, log, dan kontrol service'
if [[ $root == true ]];then
 bash setup-root.sh "$work/$count.pub" "$central" || failed=1
fi
if bash setup-remote.sh "$work/1.pub" --reconcile; then
if getent group systemd-journal >/dev/null;then
 usermod -aG systemd-journal vermon-remote || failed=1
fi
rules=/etc/sudoers.d/vermon-services
if [[ ! -e $rules ]] || grep -Fxq '# VERMON all loaded services' "$rules";then
 systemctl list-units --type=service --all --no-legend --plain --no-pager --full |
 awk '$2=="loaded" && $1 ~ /^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$/ {print $1}' | sort -u > "$work/services" || failed=1
 mapfile -t units < "$work/services"
 if ((${#units[@]})) && VERMON_ALL_LOADED=1 bash setup-service-control.sh "${units[@]}"; then
  echo "${#units[@]} service dikonfigurasi."
 else failed=1; echo 'Setup izin service gagal.'; fi
else
 visudo -cf "$rules" || failed=1
 echo 'Mempertahankan aturan service yang sudah ada.'
fi
else
 echo 'Setup SSH gagal. Melanjutkan pemeriksaan database.'
 failed=1
fi
echo '[5/5] Database lokal'
if [[ $database == true ]];then
 echo 'FULL pada semua database aplikasi saat ini. Hak ini termasuk DROP.'
 bash setup-database-socket.sh "$work/2.pub" --full-all || { echo "Setup database gagal"; failed=1; }
else
 echo 'MySQL/MariaDB lokal aktif tidak ditemukan. Database dilewati.'
fi
if [[ ${keys[0]} != true ]];then
 echo "Remote belum diizinkan. Tambahkan $ip ke VERMON_ALLOWED_SSH_IPS di /etc/vermon/vermon.env pada Central dan restart vermon." >&2
 exit 2
fi
echo "Tes koneksi dari Central"
status=$(request report "?verify=1") || die 'Tes koneksi Central gagal. Periksa jaringan lalu ulangi installer.'
unset agent_token ticket current
if [[ $status == 200 || $status == 502 ]] && grep -q '^Terminal ' "$work/report"; then
 cat "$work/report"
else
 die "Tes tidak tersedia (HTTP $status). Periksa versi Central dan masa berlaku setup code."
fi
[[ $status == 200 && $failed == 0 ]] || die 'Setup sebagian berhasil. Periksa tahap yang gagal lalu jalankan ulang untuk server yang sama.'
echo "Selesai · $agent_id · $ip. Hapus file installer yang berisi token setelah berhasil."
