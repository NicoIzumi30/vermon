# Private test deployment (Ubuntu, fresh database)
Not a production release. Install Go 1.23+, MySQL 8, Tailscale, curl and openssl first. Join all managed nodes to your tailnet. Restrict grants to admin devices and necessary agent/SSH flows; never enable Funnel. Set MagicDNS and HTTPS certificates in Tailscale admin. Use `tailscale status` to obtain the actual hostname.

As MySQL root, create database `vermon` and a dedicated local user with a unique random password; grant SELECT, INSERT, UPDATE, DELETE on vermon.* only. The installer imports schema using local MySQL root. Existing preview databases: back up first, then run `ALTER TABLE sessions ADD COLUMN last_seen DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6); DELETE FROM sessions;` once if the column is absent.

Create `/etc/vermon` mode 0700 and `/etc/vermon/vermon.env` root-owned mode 0600. Use values below, not literal placeholders. Generate a vault key with `openssl rand -base64 32` and retain it. Generate TOTP secret with `python3 -c 'import secrets,base64; print(base64.b32encode(secrets.token_bytes(20)).decode())'` and enroll manually in authenticator (SHA1, 6 digits, 30 seconds). Keep a secure offline copy. Password at least 24 characters. Use alphanumeric random passwords to simplify environment and DSN quoting.

```
VERMON_ORIGIN=https://vermon.YOURTAILNET.ts.net
VERMON_MYSQL_DSN=vermon:YOURPASSWORD@tcp(127.0.0.1:3306)/vermon?parseTime=true&timeout=5s&readTimeout=15s&writeTimeout=15s
VERMON_ADMIN_PASSWORD=YOURUNIQUEPASSWORD
VERMON_TOTP_SECRET=YOURBASE32SECRET
VERMON_VAULT_KEY=YOURBASE64KEY
VERMON_ALLOWED_SSH_IPS=100.64.1.2,100.64.1.3
```
Optional Telegram token and chat ID as in README. SSH destination list must contain actual managed-node Tailscale IPv4 addresses; only port 22 allowed. Configure agent accounts and SSH host fingerprints independently; see agent v1.0 package. Do not enable Tailscale SSH in place of OpenSSH without verifying account/key compatibility.

Run `sudo bash scripts/install.sh` then `sudo tailscale serve --bg http://127.0.0.1:8080`. Verify `tailscale serve status`, actual HTTPS origin, login and telemetry. Keep 8080 and 3306 on loopback; verify firewall and tailnet grants from an unauthorized device. Test remote actions on disposable VPS only. Installer requires network for Go modules; build/test failure stops installation. No automatic rollback; previous binary saved if present. Review database compatibility before restoring it.

Acceptance: verify login, replay rejection, logout and websocket closure, session expiry, denied SSH destinations, upload/download, SQL, agent auth, alerts and unauthorized device isolation. No live integration tests have been run on this package. Passkey, mTLS, lockdown, Web Push, Tailwind production assets, xterm/Monaco and comprehensive audit remain incomplete.
