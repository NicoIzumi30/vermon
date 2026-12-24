# VERMON · Pembaruan dashboard dan agent 1.1

Instalasi baru memilih port loopback pertama yang tersedia dari 8080 sampai 8099. Periksa dengan `sudo grep "^VERMON_PORT=" /etc/vermon/vermon.env`. Instalasi lama tanpa VERMON_PORT tetap memakai 8080.

## Central yang sudah terpasang

Jalankan di mesin central dari direktori proyek. Restart menghentikan sesi SSH dan transfer aktif. Selesaikan pekerjaan tersebut terlebih dahulu.

```bash
sudo bash scripts/update.sh
```

Skrip memeriksa checksum, menyalin binary lama ke /opt/vermon/vermon.backup.<waktu>.<pid>, lalu memeriksa service, /health dan aset dashboard. Jika restart atau pemeriksaan gagal, skrip mengembalikan binary sebelumnya dan mencoba restart. Environment, konfigurasi Tailscale dan tabel RC2 tetap digunakan. Sesudah berhasil, muat ulang halaman dengan Ctrl+Shift+R.

## Instalasi via GitHub

Sesudah Central diperbarui, buka Fleet Overview → Add server untuk VPS baru atau Settings → VPS installer untuk VPS yang sudah terpasang. Pilih **Get GitHub install command**. Salin perintah curl ke terminal VPS lalu tempel **Copy setup code** saat diminta. Input kode disembunyikan. Perintah memverifikasi SHA-256 bootstrap dan ZIP menggunakan nilai dari Central. Kode pemasangan bersifat rahasia dan berlaku 24 jam. Jangan masukkan kode ke Git, argumen perintah, atau riwayat shell.

Jalur curl memerlukan akses publik ke branch main di NicoIzumi30/vermon dan paket yang sama dengan Central. Jika repositori privat, versi berbeda atau GitHub tidak tersedia, pilih **Install without GitHub → Download VPS installer**. Syarat Tailscale, allowlist SSH, akses database dan service di bawah berlaku untuk kedua jalur.

## Installer VPS satu file

1. Hubungkan VPS Linux systemd (amd64 atau arm64) ke Tailscale. Di Central, masukkan IP Tailscale VPS dalam daftar VERMON_ALLOWED_SSH_IPS di /etc/vermon/vermon.env dan restart vermon jika daftar berubah.
2. Untuk VPS baru, pilih Fleet Overview → Add server. Isi Name. Kosongkan Agent ID agar Central membuatnya. Klik Download VPS installer sebelum menutup dialog. Hanya file pertama dari dialog registrasi yang membawa token awal. Untuk server yang sudah punya /etc/vermon/agent.env, gunakan Settings → VPS installer.
3. Salin file lewat SSH atau SFTP ke direktori privat VPS. Jalankan perintah yang muncul di dashboard, misalnya `sudo bash install-vermon-web-01.sh`. Tidak perlu unzip atau menjalankan skrip lain. Installer memerlukan akses HTTPS ke Central. Tiket setup berlaku 24 jam. Token telemetry tetap aktif setelah tiket kedaluwarsa. Hapus salinan installer dari kedua mesin setelah berhasil.
4. Tunggu HTTP 202 dan ringkasan akhir. Cocokkan fingerprint dengan host VPS. Central otomatis menguji Terminal, SFTP, izin restart vermon-agent.service tanpa menjalankan restart, dan login database jika terdeteksi. Jika setup berhenti setelah telemetry diterima, ulangi installer yang sama atau unduh dari Settings. Identitas dan kunci yang cocok dipakai ulang. Installer tidak menimpa tujuan SSH, fingerprint, akun database berbasis password, atau akun SSH pribadi. Installer mencadangkan authorized_keys yang berubah di /var/backups/vermon. Pada vermon-remote, entri Ed25519 dengan tiga pembatasan bawaan installer tanpa komentar atau bertanda vermon-managed diganti. Entri lain tetap ada. Kunci database hanya diganti bila akun khusus dan perintah socat cocok dengan socket lokal yang sama.

Installer mengaktifkan SSH jika diperlukan, memasang dependensi yang kurang lewat apt atau dnf, dan memberi vermon-remote akses jurnal systemd jika grup tersedia. Instalasi baru mengizinkan start, stop, restart dan reload untuk unit service yang dimuat saat setup melalui sudoers. Saat diulang, daftar bertanda VERMON all loaded services diperbarui. Aturan lama tanpa penanda tetap dipertahankan. Terminal dan SFTP baru menggunakan vermon-remote. Akses berkas mengikuti izin akun Linux itu.

Jika MySQL atau MariaDB lokal aktif, mode SSH key only memberikan FULL termasuk DROP untuk ALL database aplikasi yang ada saat itu. mysql, sys, information_schema dan performance_schema dikecualikan. Nama database didukung berupa huruf ASCII, angka, garis bawah dan tanda hubung. Plugin auth_socket atau unix_socket harus aktif. Bila login lokal admin ditolak, installer meminta password root MySQL secara tersembunyi. Tidak ada instalasi server database baru. Jalankan ulang setelah menambah database agar grant baru diterapkan. Untuk monitoring saja, gunakan install-monitor.sh.

## Frontend Vue 3

Pembaruan antarmuka ini cukup dipasang di Central. Agent dan skema database tetap sama. Sumber Vue berada di `frontend/src`. Vite membuat aset di `web/static` saat build. Berkas yang sudah diberi hash dapat disimpan browser. HTML dan respons API tetap memakai `no-store`.

Jika membangun sendiri, gunakan Node 22.22.x dan npm pada mesin build. Jalankan `bash scripts/build-assets.sh`, `npm test`, `go test ./...`, lalu `go build -buildvcs=false -trimpath -o vermon-ui .` dan `sha256sum vermon-ui > vermon-ui.sha256`. Langkah ini tidak diperlukan untuk update dari binary yang sudah disiapkan.

## Agent per server Linux

Salin VERMON-Agent-v1.1.zip ke server tujuan melalui jalur tepercaya. Ekstrak di direktori baru.

```bash
unzip VERMON-Agent-v1.1.zip
cd vermon-agent-v1
sudo bash install-monitor.sh
```

- Instalasi baru menggunakan Fleet Overview → Add server. Simpan ID dan token dari registrasi yang sama. Masukkan URL HTTPS central, ID dan token saat installer memintanya. Jangan tempel token dalam perintah shell.
- Update menyimpan /etc/vermon/agent.env. Jika muncul HTTP 401, cek pasangan VERMON_ID dan VERMON_TOKEN. Perbaiki melalui sudoedit /etc/vermon/agent.env dan jalankan sudo systemctl restart vermon-agent. Installer lama bisa membuat ID acak. Jangan hapus registrasi lama untuk mengatasi mismatch karena riwayat dapat terhapus.
- Periksa sudo bash health.sh. Tunggu dua laporan untuk CPU dan throughput. Interval default 30 detik, rentang 10–60 detik. IP hanya muncul jika tailscale0 memiliki alamat IPv4. SSH events bersifat opsional dan memerlukan VERMON_AUTH_LOGS=1 serta akses ke jurnal.
- Untuk rollback agent setelah update, jika tersedia salin /usr/local/bin/vermon-agent.previous ke /usr/local/bin/vermon-agent.new lalu pindahkan ke /usr/local/bin/vermon-agent dan restart vermon-agent. Periksa jurnal dan pengiriman laporan kembali.

## Verifikasi dari browser

1. Login dengan password dan OTP. Pastikan status Live diperbarui dan data antarmesin tidak tertukar saat berpindah server. Interval riwayat tanpa laporan tidak otomatis berarti downtime.
2. Cocokkan nilai Processes, Services dan Server Security dengan laporan pada host. Layanan keamanan aktif hanya menunjukkan status unit. CPU proses merupakan rata-rata sepanjang umur proses.
3. Monitoring tidak memerlukan kunci remote. Untuk remote, ikuti README agent dan siapkan akun SSH terpisah. Di central, pastikan IP target tercantum di VERMON_ALLOWED_SSH_IPS, lalu simpan fingerprint yang diverifikasi secara independen di Settings. Pilih Ed25519 untuk kunci host dari installer. Kunci privat tidak boleh memiliki passphrase. Gunakan kunci khusus terpisah untuk tunnel database.
4. Uji koneksi tersimpan. Uji tunnel memastikan port MySQL dapat dijangkau. Gunakan Refresh databases untuk memeriksa login MySQL. Perintah Terminal, File Manager, Live Logs dan kontrol proses mengikuti izin akun vermon-remote. Service memerlukan allowlist spesifik. Uji perubahan hanya di server pengujian.
5. Periksa Audit Logs dan Notifications. Tombol Send test mengirim pesan sungguhan ke kanal terkonfigurasi. Diterima penyedia belum menjamin sampai ke perangkat.
6. Jika gagal, periksa sudo journalctl -u vermon -n 50 di central atau sudo journalctl -u vermon-agent -n 30 di host. Jangan kirim isi file environment atau kunci privat.

## Pengujian lokal

```bash
go test -race ./...
go vet ./...
node --test tests/*.cjs
```

Tes alur menggunakan simulasi DOM, WebSocket dan adapter SQL dalam memori. Uji browser, MySQL, SSH, SFTP, WebSocket dan kanal notifikasi langsung tetap perlu dilakukan pada instalasi yang sesuai.

## Akun SSH untuk Terminal dan File Manager

Di Settings pilih SSH username yang benar pada server target. Periksa dengan whoami dan pwd saat login sebagai pengguna yang diinginkan. Nama host dan username bisa berbeda. Kosongkan Starting directory untuk membuka home akun tersebut, atau isi path absolut yang bisa diakses, misalnya /home/operator/project. File Manager membuka direktori itu saat masuk. Tombol Home selalu membuka home pengguna.

Untuk akun khusus, gunakan pasangan kunci khusus VERMON. Contoh di Central jika akun Linux tujuan memang operator dan SSH biasa ke akun itu sudah tersedia:

```bash
ssh-keygen -t ed25519 -N '' -f ~/.ssh/vermon-operator
ssh-copy-id -i ~/.ssh/vermon-operator.pub operator@100.64.1.2
```

Jangan timpa kunci yang sudah ada. Cocokkan fingerprint host dengan server sebelum menyetujui sambungan. Jika ssh-copy-id tidak dapat login, pasang isi file .pub lewat akun tujuan di ~/.ssh/authorized_keys tanpa menghapus entri sebelumnya. Jangan salin kunci privat ke server target. Di Settings, pilih file privat tanpa ekstensi .pub pada kolom akun khusus. Save connection lalu Test saved SSH connection. Akses dashboard memberikan akses sesuai izin akun yang dipilih.

Kolom kunci vermon-remote dapat dibiarkan kosong untuk mempertahankan kunci layanan yang sudah tersimpan pada host dan fingerprint yang sama. Services, kontrol proses dan Live Logs tetap menggunakan vermon-remote. Tunnel MySQL tetap memakai vermon-db-tunnel. Mengembalikan username ke vermon-remote menghapus kunci akun khusus dari konfigurasi tersimpan.

## Terminal multi-tab

Masuk ke Terminal untuk membuka sesi SSH otomatis dengan profil tersimpan. Pilih + New tab untuk sesi lain pada server yang sama. Memilih server lain di sidebar membuka tab server tersebut atau kembali ke tab yang sudah ada. Tombol Disconnect, Reconnect, Clear dan Ctrl+C hanya berlaku pada tab aktif. Tombol × menutup satu sesi. Keluar dari halaman Terminal, logout atau memuat ulang halaman menutup semua tab terminal di halaman itu. Simpan pekerjaan sebelum pindah menu.

Batas Central tetap empat sesi terminal bersamaan untuk seluruh pengguna. Sesi login berlaku 24 jam sejak masuk, termasuk saat tidak ada aktivitas. Terminal dan Live Logs mengikuti sisa masa login. Setelah pembaruan dari versi dengan batas idle, masuk kembali satu kali. Gunakan Sign out saat meninggalkan perangkat bersama.

## Database tanpa password MySQL di dashboard

Mode **SSH key only · Unix socket** memakai akun khusus vermon-db-socket dan satu kunci Ed25519 per host. Koneksi lama melalui vermon-db-tunnel dan port 3306 tetap tersedia. Central menyimpan kunci privat terenkripsi. Saat mode socket disimpan, password MySQL sebelumnya dihapus dari profil. Untuk kembali ke mode password, masukkan kembali kredensial tunnel lama.

1. Di mesin Central, jalankan sudo bash scripts/update.sh lalu bash scripts/prepare-db-key.sh operator@100.64.1.2 dari direktori proyek. Sesuaikan user dan IP dengan akun SSH biasa yang bisa menyalin berkas ke server. Verifikasi fingerprint host. Skrip menampilkan lokasi kunci privat dan hanya menyalin installer serta kunci publik.
2. Di host database, pastikan OpenSSH, klien MySQL/MariaDB dan socat tersedia. Untuk Ubuntu/Debian, bila perlu jalankan sudo apt install socat. Diperlukan akses admin MySQL lokal. Jika sudo mysql ditolak (1045 atau 1698), installer meminta password root MySQL satu kali dan menghapus file opsi sementara saat keluar. Plugin auth_socket untuk MySQL atau unix_socket untuk MariaDB harus aktif. Installer tidak mengubah plugin atau autentikasi root.
3. Periksa skrip yang disalin, lalu jalankan perintah yang dicetak di langkah pertama di server target. Pilih READ untuk baca saja atau FULL untuk hak penuh termasuk DROP. Masukkan nama database aplikasi atau ALL untuk semua yang tercantum saat itu. Periksa daftar, lalu ketik YES. Menjalankan ulang dengan key dan akun yang sama menambahkan hak tanpa mencabut izin lama. Skrip memeriksa akses lokal dan membuat aturan authorized_keys yang membatasi kunci ke socket tersebut. Tidak mengubah sshd_config, tidak membuka port database dan tidak memerlukan restart agent. Unit database harus berada di host yang sama dengan akun Linux dan menyediakan Unix socket lokal. Port TCP Docker saja tidak cukup.
4. Pilih server di Settings → Database authentication → SSH key only. Pilih file kunci privat yang ditampilkan pada langkah pertama, bukan file .pub. Simpan dan jalankan Test saved database tunnel. Harus tampil vermon-db-socket@localhost. Buka Databases untuk memuat daftar otomatis. Uji SELECT CURRENT_USER(). Hak mengikuti mode yang dipilih saat instalasi. Tampilan information_schema dapat muncul sesuai aturan database.
5. Untuk mencabut akses baru, hapus entri kunci pemasangan ini dari /var/lib/vermon-db-socket/.ssh/authorized_keys pada host, cabut hak akun MySQL tersebut dan periksa sesi yang masih aktif. Beralih mode di dashboard tidak mencabut kunci di host.

### Root Terminal & SFTP

Di Settings → VPS installer, centang **Root Terminal & SFTP** untuk server yang dipilih. Buat perintah dan setup code baru, lalu jalankan di host target. Untuk server terdaftar, pertahankan /etc/vermon/agent.env. Proses ini juga menjalankan konfigurasi service dan grant database seperti instalasi biasa.

Opsi ini memberi pengguna dashboard kendali penuh atas host. Central perlu terhubung langsung melalui IP Tailscale IPv4. Target harus menerima login root dengan public key melalui /root/.ssh/authorized_keys. Installer memeriksa kebijakan sshd tanpa mengubahnya. Kunci khusus ini dibatasi ke alamat Tailscale Central dan diberi penanda vermon-root-workspace. Hanya satu entri root terkelola per mesin. Login workspace sebelumnya diganti setelah tes Terminal dan SFTP berhasil. Buka ulang Terminal dan File Manager untuk menggunakan akun baru. Periksa hasil id -u di Terminal, seharusnya 0.

Untuk mencabut akses, jalankan perintah berikut dari checkout tepercaya di host target.

```bash
sudo bash VERMON-Agent-v1.0/vermon-agent-v1/setup-root.sh --revoke
```

Alternatifnya, hapus hanya baris bertanda vermon-root-workspace di /root/.ssh/authorized_keys. Tutup sesi root aktif. Di Settings, kembalikan SSH username ke vermon-remote dan kosongkan Starting directory, lalu simpan. Menghapus registrasi atau melepas centang saja tidak menghapus kunci di target. Jika tes gagal setelah pemasangan kunci dan kamu membatalkan setup, cabut kunci di target juga.
