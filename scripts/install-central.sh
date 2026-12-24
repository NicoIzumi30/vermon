#!/usr/bin/env bash
# Fresh Central from a Git checkout or standalone archive.
set +x
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
cd "$(dirname "$0")"
die(){ echo "$*" >&2; exit 1; }
case $(uname -m) in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) die 'CPU belum didukung.';; esac
if [[ -f ../go.mod && -f ../vermon.service ]]; then
 cd ..
 binary=vermon-ui
 if [[ $arch == arm64 ]]; then binary=vermon-ui-arm64; fi
 sha256sum --check "$binary.sha256"
else
 binary="vermon-$arch"
 sha256sum --check --quiet SHA256SUMS
fi
[[ -f $binary && -f schema.sql && -f vermon.service ]] || die 'Paket Central tidak lengkap.'
if [[ ${1:-} == --check ]]; then echo "Central $arch siap dipasang."; exit 0; fi
[[ $EUID == 0 ]] || die 'Jalankan installer dengan sudo bash.'
[[ -d /run/systemd/system && -f /etc/os-release ]] || die 'Butuh Ubuntu dengan systemd.'
. /etc/os-release
[[ $ID == ubuntu ]] || die 'Installer ini khusus Ubuntu.'
for item in /etc/vermon/vermon.env /opt/vermon/vermon /etc/systemd/system/vermon.service;do
 [[ ! -e $item && ! -L $item ]] || die "Sudah ada $item. Gunakan update untuk Central lama."
done
command -v tailscale >/dev/null || die 'Pasang Tailscale dan jalankan sudo tailscale up.'
if ! command -v mysql >/dev/null;then
 apt-get update
 DEBIAN_FRONTEND=noninteractive apt-get install -y mysql-server
fi
for tool in python3 openssl curl; do command -v "$tool" >/dev/null || die "Butuh $tool";done
host=$(tailscale status --json | python3 -c 'import json,sys;s=json.load(sys.stdin); print(s["Self"]["DNSName"].rstrip(".") if s["BackendState"]=="Running" else "")')
[[ $host =~ ^[a-zA-Z0-9.-]+\.ts\.net$ ]] || die 'Periksa tailscale up dan MagicDNS.'
port=$(python3 - <<'PYPORT'
import socket
for port in range(8080,8100):
    with socket.socket() as listener:
        try:
            listener.bind(("127.0.0.1",port))
        except OSError:
            continue
        print(port)
        break
else:
    raise SystemExit("Tidak ada port lokal tersedia di 8080–8099.")
PYPORT
)
echo "VERMON Central: 127.0.0.1:$port"
systemctl enable --now mysql
mysql -uroot -NBe 'SELECT 1' >/dev/null || die 'Butuh akses sudo mysql lokal.'
[[ $(mysql -uroot -NBe "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name='vermon'") == 0 ]] || die 'Database vermon sudah ada. Instalasi dibatalkan.'
[[ $(mysql -uroot -NBe "SELECT COUNT(*) FROM mysql.user WHERE User='vermon'") == 0 ]] || die 'User MySQL vermon sudah ada.'
read -rp 'IPv4 Tailscale agent, pisahkan dengan koma (Enter untuk nanti): ' ips
ips=$(python3 - "$ips" <<'PY'
import sys,ipaddress
ips=[ipaddress.ip_address(s.strip()) for s in sys.argv[1].split(",") if s.strip()]
if not all(ip in ipaddress.ip_network("100.64.0.0/10") for ip in ips):sys.exit("Gunakan IPv4 Tailscale.")
print(",".join(map(str,ips)))
PY
)
if id vermon >/dev/null 2>&1;then die 'Akun Linux vermon sudah ada. Periksa instalasi sebelumnya.';fi
install -d -m 0700 /etc/vermon
install -d -m 0755 /opt/vermon
secret=$(openssl rand -hex 24)Aa9!
admin=$(openssl rand -hex 24)
otp=$(python3 -c 'import secrets,base64;print(base64.b32encode(secrets.token_bytes(20)).decode())')
vault=$(openssl rand -base64 32)
envfile=/etc/vermon/vermon.env
cat >"$envfile" <<ENV
VERMON_ORIGIN=https://$host
VERMON_PORT=$port
VERMON_MYSQL_DSN=vermon:$secret@tcp(127.0.0.1:3306)/vermon?parseTime=true&timeout=5s&readTimeout=15s&writeTimeout=15s
VERMON_ADMIN_PASSWORD=$admin
VERMON_TOTP_SECRET=$otp
VERMON_VAULT_KEY=$vault
VERMON_ALLOWED_SSH_IPS=$ips
ENV
chmod 600 "$envfile"
mysql -uroot <<SQL
CREATE DATABASE vermon CHARACTER SET utf8mb4;
CREATE USER 'vermon'@'127.0.0.1' IDENTIFIED BY '$secret';
GRANT SELECT, INSERT, UPDATE, DELETE ON vermon.* TO 'vermon'@'127.0.0.1';
SQL
mysql -uroot vermon <schema.sql
useradd --system --user-group --no-create-home --shell /usr/sbin/nologin vermon
install -m 0755 "$binary" /opt/vermon/vermon
install -m 0644 vermon.service /etc/systemd/system/vermon.service
systemctl daemon-reload
systemctl enable --now vermon
for i in {1..20}; do
 if curl -fs --max-time 3 http://127.0.0.1:$port/health >/dev/null;then
  echo 'Central aktif. Kredensial ada di /etc/vermon/vermon.env.'
  echo "Dashboard: https://$host"
  tailscale serve --bg http://127.0.0.1:$port
  tailscale serve status
  exit 0
 fi
 sleep 1
done
die 'Periksa journalctl -u vermon -n 50. Konfigurasi sudah dibuat, jangan jalankan ulang.'
