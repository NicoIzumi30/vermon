#!/usr/bin/env bash
# Run as the operator on Central. Only the public key goes into the target command.
set -euo pipefail
umask 077
ip=${1:-}
if ((EUID==0)); then echo 'Jalankan tanpa sudo dari akun pengguna Central.'; exit 1; fi
python3 - "$ip" <<'PY'
import ipaddress, sys
if ipaddress.ip_address(sys.argv[1]) not in ipaddress.ip_network('100.64.0.0/10'):
    sys.exit("Gunakan IPv4 Tailscale target.")
PY
key="$HOME/.ssh/vermon-$ip"
mkdir -p "$HOME/.ssh"
if [[ ! -e $key && ! -e $key.pub ]]; then
  ssh-keygen -q -t ed25519 -N '' -C "vermon-$ip" -f "$key"
fi
[[ -f $key && ! -L $key && -O $key ]] || { echo 'Periksa file kunci lama.'; exit 1; }
chmod 600 "$key"
pub=$(ssh-keygen -y -P '' -f "$key" | awk '{print $1,$2}')
[[ $pub =~ ^ssh-ed25519\ [A-Za-z0-9+/=]+$ ]] || exit 1
echo "Kunci privat untuk Settings saja: $key"
echo "Salin seluruh blok berikut ke terminal target $ip di folder vermon-agent-v1:"
printf "bash <<'VERMON_SETUP'\nset -eu\n"
printf 'tailscale ip -4 | grep -Fxq "%s" || { echo "Salah mesin target"; exit 1; }\n' "$ip"
printf "pub='%s'\n" "$pub"
cat <<'TARGET'
file=$(mktemp)
trap 'rm -f "$file"' EXIT
printf '%s\n' "$pub" > "$file"
if sudo test -f /home/vermon-remote/.ssh/authorized_keys; then
  sudo grep -Fq -- "$pub" /home/vermon-remote/.ssh/authorized_keys || { echo 'Kunci berbeda. File lama dipertahankan.'; exit 1; }
  ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
else
  sudo bash ./setup-remote.sh "$file"
fi
echo 'Pilih hanya unit tepercaya yang program dan konfigurasinya tidak bisa diubah vermon-remote.'
read -rp 'Nama service untuk izin Start dan Stop (contoh nginx.service, Enter untuk lewati): ' unit </dev/tty
[[ -n $unit ]] || exit 0
[[ $unit =~ ^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$ ]] || { echo 'Nama unit tidak valid.'; exit 1; }
[[ $(systemctl show -p LoadState --value "$unit") == loaded ]] || { echo 'Unit tidak dimuat.'; exit 1; }
sudo bash -s -- "$unit" <<'RULES'
set -eu
unit=$1
dest="/etc/sudoers.d/vermon-$(printf %s "$unit" | sha256sum | cut -c1-16)"
rules=$(mktemp)
trap 'rm -f "$rules"' EXIT
for action in start stop; do
  printf 'vermon-remote ALL=(root) NOPASSWD: /usr/bin/systemctl %s %s\n' "$action" "$unit"
done >"$rules"
visudo -cf "$rules"
if [[ -e $dest ]]; then
  cmp -s "$rules" "$dest" || { echo 'Aturan lama berbeda, tidak diubah.'; exit 1; }
else
  install -o root -g root -m 0440 "$rules" "$dest"
  if ! visudo -cq; then rm -f "$dest"; echo 'Validasi sudoers gagal.'; exit 1; fi
fi
echo "File izin: $dest"
runuser -u vermon-remote -- sudo -n -l -- /usr/bin/systemctl stop "$unit"
echo "Izin diperiksa tanpa menghentikan $unit."
RULES
VERMON_SETUP
TARGET
echo 'Bagian di bawah ini hanya untuk Central.'
sudo python3 - "$ip" <<'PY'
import os,sys,re,tempfile,time,subprocess
from pathlib import Path
ip=sys.argv[1]
p=Path('/etc/vermon/vermon.env')
if not p.is_file() or p.is_symlink() or p.stat().st_uid:
    sys.exit("File environment Central tidak ditemukan atau pemiliknya salah.")
s=p.read_text()
port=next((line.split('=',1)[1] for line in s.splitlines() if line.startswith("VERMON_PORT=")), "8080")
if not re.fullmatch("[1-9][0-9]{3,4}",port) or not 1024<=int(port)<=65535:sys.exit("Invalid VERMON_PORT")
matches=list(re.finditer(r'(?m)^[ \t]*VERMON_ALLOWED_SSH_IPS[ \t]*=[ \t]*(.*)$',s))
if len(matches)>1: sys.exit("Periksa entri VERMON_ALLOWED_SSH_IPS ganda.")
raw=matches[0][1].strip() if matches else ''
if len(raw)>1 and raw[0] in chr(34)+chr(39) and raw[-1]==raw[0]: raw=raw[1:-1]
if not re.fullmatch(r'[0-9., \t]*',raw): sys.exit("Format daftar IP khusus. Periksa manual.")
ips=[v.strip() for v in raw.split(',') if v.strip()]
if ip in ips: sys.exit(0)
line='VERMON_ALLOWED_SSH_IPS='+','.join(ips+[ip])
updated=s[:matches[0].start()]+line+s[matches[0].end():] if matches else s.rstrip('\n')+'\n'+line+'\n'
print("Tambah",ip,"dan restart Central? Koneksi aktif akan terputus. Ketik YA:",flush=True)
with open('/dev/tty') as tty:
    if tty.readline().strip()!='YA':sys.exit('Konfigurasi Central tidak diubah.')
backup=p.with_name('vermon.env.backup.'+str(time.time_ns()))
def save(path,body):
    with tempfile.NamedTemporaryFile(dir=p.parent,mode='w',delete=False) as f:
        f.write(body)
    os.replace(f.name,path)
save(backup,s)
save(p,updated)
try:
    subprocess.run(['systemctl','restart','vermon'],check=True)
    for i in range(20):
        if subprocess.run(['curl','-fs','--max-time','2',f'http://127.0.0.1:{port}/health'],stdout=subprocess.DEVNULL).returncode==0:
            print('Backup:',backup)
            break
        time.sleep(1)
    else: raise RuntimeError('Health check gagal')
except BaseException:
    save(p,s)
    subprocess.run(['systemctl','restart','vermon'])
    sys.exit('Central gagal. Konfigurasi lama dikembalikan.')
PY
echo "IP $ip sudah diizinkan di Central."
