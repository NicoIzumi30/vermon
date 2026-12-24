# VERMON Agent v1.1 — Linux server package
Ubuntu/Debian, AMD64/ARM64. Use sudo bash install-monitor.sh for monitoring alone or to update an existing monitoring agent. No MySQL installation, firewall changes, database changes or root remote login.

## Instalasi via GitHub

Sesudah Central diperbarui, buka Fleet Overview → Add server untuk VPS baru atau Settings → VPS installer untuk VPS yang sudah terpasang. Pilih **Get GitHub install command**. Salin perintah curl ke terminal VPS lalu tempel **Copy setup code** saat diminta. Input kode disembunyikan. Perintah memverifikasi SHA-256 bootstrap dan ZIP menggunakan nilai dari Central. Kode pemasangan bersifat rahasia dan berlaku 24 jam. Jangan masukkan kode ke Git, argumen perintah, atau riwayat shell.

Jalur curl memerlukan akses publik ke branch main di NicoIzumi30/vermon dan paket yang sama dengan Central. Jika repositori privat, versi berbeda atau GitHub tidak tersedia, pilih **Install without GitHub → Download VPS installer**. Syarat Tailscale, allowlist SSH, akses database dan service di bawah berlaku untuk kedua jalur.

## Installer VPS satu file

1. Hubungkan VPS Linux systemd (amd64 atau arm64) ke Tailscale. Di Central, masukkan IP Tailscale VPS dalam daftar VERMON_ALLOWED_SSH_IPS di /etc/vermon/vermon.env dan restart vermon jika daftar berubah.
2. Untuk VPS baru, pilih Fleet Overview → Add server. Isi Name. Kosongkan Agent ID agar Central membuatnya. Klik Download VPS installer sebelum menutup dialog. Hanya file pertama dari dialog registrasi yang membawa token awal. Untuk server yang sudah punya /etc/vermon/agent.env, gunakan Settings → VPS installer.
3. Salin file lewat SSH atau SFTP ke direktori privat VPS. Jalankan perintah yang muncul di dashboard, misalnya `sudo bash install-vermon-web-01.sh`. Tidak perlu unzip atau menjalankan skrip lain. Installer memerlukan akses HTTPS ke Central. Tiket setup berlaku 24 jam. Token telemetry tetap aktif setelah tiket kedaluwarsa. Hapus salinan installer dari kedua mesin setelah berhasil.
4. Tunggu HTTP 202 dan ringkasan akhir. Cocokkan fingerprint dengan host VPS. Verifikasi koneksi di Settings. Jika setup berhenti setelah telemetry diterima, ulangi installer yang sama atau unduh dari Settings. Identitas dan kunci yang cocok dipakai ulang. Installer tidak menimpa tujuan SSH, fingerprint, akun database berbasis password, atau authorized_keys yang berbeda.

Installer mengaktifkan SSH jika diperlukan, memasang dependensi yang kurang lewat apt atau dnf, dan memberi vermon-remote akses jurnal systemd jika grup tersedia. Instalasi baru mengizinkan start, stop, restart dan reload untuk unit service yang dimuat saat setup melalui sudoers. Aturan yang sudah ada dipertahankan. Terminal dan SFTP baru menggunakan vermon-remote. Akses berkas mengikuti izin akun Linux itu.

Jika MySQL atau MariaDB lokal aktif, mode SSH key only memberikan FULL termasuk DROP untuk ALL database aplikasi yang ada saat itu. mysql, sys, information_schema dan performance_schema dikecualikan. Nama database didukung berupa huruf ASCII, angka, garis bawah dan tanda hubung. Plugin auth_socket atau unix_socket harus aktif. Bila login lokal admin ditolak, installer meminta password root MySQL secara tersembunyi. Tidak ada instalasi server database baru. Jalankan ulang setelah menambah database agar grant baru diterapkan. Untuk monitoring saja, gunakan install-monitor.sh.

## Manual installation
On trusted management host generate separate keys:

    ssh-keygen -t ed25519 -f ~/.ssh/vermon_terminal
    ssh-keygen -t ed25519 -f ~/.ssh/vermon_database

Copy only public keys to the server. Keep private keys on management host. Ensure OpenSSH server and systemd are available. Keep existing SSH session open while testing. Run:

    sudo bash install.sh /absolute/path/vermon_terminal.pub /absolute/path/vermon_database.pub

First register in Fleet Overview. Enter the HTTPS origin, the exact registered Agent ID and the matching one-time token. Backend must implement telemetry ingestion. For an existing v0.2 installation, keep existing monitoring and terminal setup; run only `sudo bash setup-database.sh /absolute/path/vermon_database.pub`. Existing accounts are not overwritten. Installation is staged, not atomic; if a step fails earlier successful steps remain.

## Test
Verify server host key independently before connecting. Terminal and SFTP use non-root account `vermon-remote` and existing Linux permissions. Database uses separate account `vermon-db-tunnel`, no shell or subsystem sessions, forwarding restricted to 127.0.0.1:3306.

    ssh -i ~/.ssh/vermon_terminal vermon-remote@SERVER
    sftp -i ~/.ssh/vermon_terminal vermon-remote@SERVER
    ssh -N -o ExitOnForwardFailure=yes -i ~/.ssh/vermon_database -L 127.0.0.1:13306:127.0.0.1:3306 vermon-db-tunnel@SERVER

In another terminal:

    mysql -h 127.0.0.1 -P 13306 -u YOUR_DB_USER -p

Use an existing authorized MySQL account or create a dedicated account manually with only required database privileges. MySQL must listen on local TCP port 3306. Do not expose 3306 publicly. Database privileges determine CRUD, DDL and backup capabilities. No automatic database account creation.

## Monitoring
`sudo systemctl status vermon-agent`; `sudo journalctl -u vermon-agent -f`. Agent sends raw CPU/memory/network counters, root filesystem usage, uptime, OS, service/process lists and listening ports every 30 seconds. No dedicated live application log stream or backup engine in this package.

## Backend integration
HTTPS telemetry POST with Bearer token; SSH PTY for terminal; SFTP for files; SSH local forwarding plus MySQL driver for database. Backend must verify SSH host keys, encrypt credentials, enforce session isolation and authorization. UI and backend integration are not included.

## Rollback
Database setup prints original sshd_config backup path. Review changes before restoring it, validate with `sshd -t` and reload ssh. Remove dedicated accounts only after checking files and active sessions. Disable monitoring with `sudo systemctl disable --now vermon-agent`.

## Verification
Shell syntax and ZIP integrity checked; real VPS installation and SSH/MySQL connectivity not tested. Existing SSH policies may prevent login or forwarding; installer checks effective database SSH policy before reload.

## v1.1 additions and upgrade
Run `sudo bash install-monitor.sh` on an existing v0.3 server; existing endpoint, ID and token retained. Verify the existing ID matches the dashboard before upgrading. `sudo bash health.sh` checks the local service and looks for HTTP 202 in its current journal. `sudo bash uninstall-monitor.sh` removes monitoring only. Updates are manual: verify release provenance before running installer. SHA256 manifest detects corruption, not authenticity.

Optional mTLS: provision a unique client certificate and private key from your own CA, readable only by vermon-agent (e.g. under /var/lib/vermon-agent with directory 0700 and key 0600). Set VERMON_CERT, VERMON_KEY and optionally VERMON_CA in /etc/vermon/agent.env, then restart service. Backend must enforce certificate identity and token binding. Automatic enrollment and signed updates are not implemented. VERMON_INTERVAL accepts 10–60 seconds, default 30. Older longer values fall back to 30 to avoid a false offline alarm.

Security telemetry includes active connections, last login records and firewall/fail2ban service status (not actual firewall rules). Optional VERMON_AUTH_LOGS=1 sends up to 100 recent SSH journal entries per cycle; requires explicit journal read permission, may include sensitive IPs/usernames and duplicates. Do not grant broad journal access without reviewing privacy. Command errors are reported explicitly. Service/process/port fields now contain output/ok/error objects; backend must adapt. Live logs can be followed via SSH (`journalctl -f -u nginx.service` or `tail -F /path/to/log`) only when account has read access; no dedicated streaming protocol. Process termination via SSH is limited to Linux permissions. File integrity monitoring is not implemented.

Optional service control: `sudo bash setup-service-control.sh nginx.service` installs an exact sudoers allowlist (replaces previous VERMON allowlist). Only authorize trusted units whose executable/configuration cannot be modified by vermon-remote; otherwise root escalation may be possible. Remove /etc/sudoers.d/vermon-services to revoke. Example: `sudo -n /usr/bin/systemctl restart nginx.service` as vermon-remote. No arbitrary root shell granted.

Fresh install is staged; existing SSH accounts should be preserved by using monitoring-only upgrade. Ubuntu/Debian SSH service name assumed. End-to-end tests on a real VPS, automatic registration, signed update, dedicated live log stream, and advanced security collector remain pending.

## Optional passwordless database connection

For a local MySQL or MariaDB socket, use sudo bash setup-database-socket.sh /path/to/database.pub with a separate Ed25519 public key. Requires socat, the local database client with administrator access via sudo, and an active auth_socket or unix_socket plugin. The installer creates a separate vermon-db-socket Linux and database identity and grants READ (SELECT) or FULL (all schema privileges including DROP) on one application database or ALL currently listed application databases. Existing matching accounts can receive additional permissions. READ does not revoke previous privileges. New databases require another run. Use Settings → SSH key only with the matching database private key. The password-based setup-database.sh is independent.

If socket login as the database administrator fails with error 1045 or 1698, the socket installer prompts once for the MySQL root password, uses a temporary root-only client option file under /run, and removes it on exit. It does not send this password to Central.
