# Monitoring update

## Central di VPS Ubuntu baru

Gunakan akun VPS dengan akses SSH ke repo GitHub. Hubungkan Tailscale dan aktifkan MagicDNS serta HTTPS terlebih dahulu. Siapkan git, openssh-client, curl, python3 dan openssl.

```bash
git clone git@github.com:NicoIzumi30/vermon.git
cd vermon
bash scripts/install-central.sh --check
sudo bash scripts/install-central.sh
```

Perintah --check hanya memeriksa paket. Instalasi baru membuat database MySQL dan /etc/vermon/vermon.env. Simpan kredensial dengan aman. Jangan menjalankan instalasi baru untuk memindahkan data dari Central lama.

Untuk memperbarui Central dari direktori repo gunakan `git pull --ff-only` lalu `sudo bash scripts/update.sh`.

## Instalasi agent via GitHub

Sesudah Central diperbarui, buka Fleet Overview → Add server untuk VPS baru atau Settings → VPS installer untuk VPS yang sudah terpasang. Pilih **Get GitHub install command**. Salin perintah curl ke terminal VPS lalu tempel **Copy setup code** saat diminta. Input kode disembunyikan. Perintah memverifikasi SHA-256 bootstrap dan ZIP menggunakan nilai dari Central. Kode pemasangan bersifat rahasia dan berlaku 24 jam. Jangan masukkan kode ke Git, argumen perintah, atau riwayat shell.

Jalur curl memerlukan akses publik ke branch main di NicoIzumi30/vermon dan paket yang sama dengan Central. Jika repositori privat, versi berbeda atau GitHub tidak tersedia, pilih **Install without GitHub → Download VPS installer**. Syarat Tailscale, allowlist SSH, akses database dan service di bawah berlaku untuk kedua jalur.

See [UPDATE.md](UPDATE.md) for setup and permissions.


See [UPDATE.md](UPDATE.md) for the new dashboard, agent release and verification steps.

# VERMON RC1 — private testing candidate
Not production ready. Existing API modules reused; new embedded responsive web UI uses real endpoints, no dummy authentication. Original Tailwind prototype retained in design-reference, not served. Active UI uses local plain CSS, not Tailwind yet. Terminal is line-oriented, not xterm; no upload UI, live charts, passkeys, Web Push, mTLS, lockdown, session idle expiry or full audit. Existing open sockets may survive logout. TOTP secret supplied manually, replay prevention not implemented. Remote destination restrictions must be enforced with tailnet grants and firewall; no application SSRF allowlist yet. Existing API notes describe additional limitations.

## Local private test deployment
Use Go 1.23+, MySQL, Tailscale. Create a dedicated database and non-root database account; import schema.sql using a migration account. Configure environment file with mode 0600, owned by root, and create dedicated vermon service account. Never expose port 8080 publicly. Restrict tailnet access to trusted admin devices and agent nodes. Do not use Funnel. Configure Tailscale Serve after installing binary and service:

    go mod tidy
    go test ./...
    go build -o vermon .
    sudo tailscale serve --bg http://127.0.0.1:8080

Set VERMON_ORIGIN to the exact HTTPS URL printed by Serve (no trailing slash). Install binary at /opt/vermon/vermon and service unit manually. See UPDATE.md for the existing-installation update and DEPLOY.md for setup. Agent endpoint remains /api/v1/agent/telemetry with unique bearer token; use HTTPS tailnet URL. Agent mTLS is not implemented by this listener. Agent and browser currently share listener; restrict access via tailnet policy. Use a unique 24+ character password and base32 TOTP secret (enroll in authenticator manually); vault key generated with openssl rand -base64 32 and retained across updates. No default credentials.

## Environment
VERMON_ORIGIN=https://vermon.example.ts.net
VERMON_MYSQL_DSN=vermon:REPLACE@tcp(127.0.0.1:3306)/vermon?parseTime=true
VERMON_ADMIN_PASSWORD=REPLACE
VERMON_TOTP_SECRET=REPLACE
VERMON_VAULT_KEY=REPLACE

See API-NOTES.md for inherited endpoints and limitations. Browser admin API now uses secure cookies rather than bearer tokens. State-changing browser requests require exact Origin. Agent telemetry retains bearer auth. Argon2id hashes password in memory at startup; password still exists in protected environment file. Do not deploy on production until dependencies compile, integration tests and security review pass.

RC1 changes: see DEPLOY.md. Session idle expiry, OTP replay prevention, SSH IPv4 allowlist, upload UI, revoke-all and installer added in source; prior limitations remain except where explicitly superseded.

## RC2 — terminal and database workspace
The Vue 3 application lives in `frontend/src`. The shell and shared navigation and polling logic use TypeScript. Page components use Vue Composition API with JavaScript. Edit source files there. Vite regenerates `web/static` for Go embed. Use Node 22.22 or later in the Node 22 line and npm. Run `bash scripts/build-assets.sh` for a clean build with registry access, or `npm run build` when dependencies are installed. Run `npm test` after building to test the embedded entry and UI workflows in jsdom. A deployed binary requires no Node process. xterm.js and Fit addon are pinned direct dependencies; no CDN at runtime. Vite loads terminal code and CSS on demand and applies the per-request style nonce to xterm. Terminal supports PTY input, resize, Ctrl+C, full-screen terminal programs in principle, and disconnect on navigation. Four concurrent terminal slots globally; 15-minute existing maximum. Database explorer supports schema/table lists, rows, columns, indexes, SQL selection, affected rows, CSV export of returned rows only. Run SQL and Ctrl/Cmd+Enter execute the selection or full statement immediately without a confirmation dialog, including writes and deletes. Database account grants remain the actual authorization boundary. Queries are single statement and separate connections; no persistent transactions, import, full dump, or graphical row editing. SQL editor is plain textarea, not Monaco. Existing RC1 limitations remain. Run go test ./... and node --test tests/*.cjs. Browser and live SSH/MySQL checks are still needed. xterm CSP compatibility must be tested before production. No production readiness claim.
