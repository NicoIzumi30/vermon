# VERMON Central API v1.0 — development candidate
Go 1.23+, MySQL 8, Agent v1.0, Flutter desktop. No web UI. Automation, backup, AI excluded.

## Setup
Create a dedicated MySQL database and account, import schema.sql (also additive for v0.1). Set environment variables:
```
VERMON_MYSQL_DSN=vermon:password@tcp(127.0.0.1:3306)/vermon?timeout=5s&readTimeout=10s&writeTimeout=10s
VERMON_ADMIN_PASSWORD=<random password at least 24 characters>
VERMON_VAULT_KEY=<openssl rand -base64 32>
```
Optional VERMON_TOTP_SECRET (base32, no padding); configure authenticator manually. Optional Telegram VERMON_TELEGRAM_TOKEN and VERMON_TELEGRAM_CHAT_ID. FCM experimental: VERMON_FCM_ACCESS_TOKEN (short-lived OAuth token, manual renewal), VERMON_FCM_PROJECT, VERMON_FCM_DEVICE_TOKEN. Keep secrets in root-protected environment file, back up vault key securely. Do not expose API without HTTPS reverse proxy, login rate limits and access restrictions. `go mod tidy && go test ./... && go build -o vermon-api .` then run binary; binds localhost:8080. Dependencies must be downloaded on build host. Use a dedicated non-root service user. Reverse proxy must support WebSocket upgrade and 24-hour sessions.

## API contract
All /api/v1 endpoints except login and agent telemetry require Authorization: Bearer admin session token. Agent uses its own token. JSON unless otherwise specified.
- GET /health
- POST /api/v1/auth/login {password,otp}; POST /api/v1/auth/logout
- GET/POST /api/v1/servers (POST {agent_id,name}, returns agent token); PATCH /api/v1/servers/{id} {name}; DELETE same path ?confirm=true
- POST /api/v1/agent/telemetry (Agent v1.0 payload unchanged)
- GET /api/v1/fleet; GET /api/v1/servers/{id}/metrics/latest or history?limit=100 (raw agent payload including service/process/security data)
- PUT /api/v1/servers/{id}/remote {host,port,fingerprint,terminal_key,database_key,db_user,db_password}. Verify SHA256 SSH host fingerprint out of band. Private keys must be dedicated unencrypted keys; encrypted at rest by vault. SSH users match agent installer. Never log request bodies. Restrict network egress to managed hosts.
- GET /api/v1/servers/{id}/terminal (WebSocket, Authorization header; binary input/output; text JSON {rows,cols} resize; up to 24 hours, bounded by login expiry)
- GET /api/v1/servers/{id}/logs?unit=nginx.service or ?file=/absolute/path (WebSocket binary output, permissions apply)
- GET /api/v1/servers/{id}/files/list?path=...; GET .../files/download?path=... (streamed regular file); PUT .../files/upload?path=... (streamed raw body, no overwrite); POST .../files/mkdir?path=...; POST .../files/rename?path=...&destination=...; POST .../files/delete?path=...&confirm=true (file only)
- POST /api/v1/servers/{id}/control {action,unit,pid}; action start/stop/restart/reload or terminate; agent sudo allowlist required.
- POST /api/v1/servers/{id}/database/query {sql,database,confirm:true}; single statement, MySQL local 3306 through restricted SSH account; SELECT/SHOW/DESCRIBE/EXPLAIN/WITH return up to 500 rows; other statements return affected rows. Use SHOW DATABASES, SHOW TABLES, SHOW CREATE TABLE for explorer. MySQL privileges apply. No persistent transactions.
- GET /api/v1/alerts; GET /api/v1/audit; POST /api/v1/notifications/test (queued, not delivery confirmation)

## Limitations
Development candidate, not production ready. Dependency build and live integration not verified. Alerts only online/offline transitions; threshold rules, retry queue, delivery history, FCM token refresh/device registration, full audit coverage, TOTP enrollment/replay protection, session management, normalized metrics, retention, database import/export, persistent transactions, file editing/overwrite, and signed deployment are not implemented. Raw security data depends on agent permissions. Existing terminal sockets can survive logout until timeout. Do not deploy publicly until reviewed and tested. Single backend instance only. No automatic scheduler, backup or AI.


## SFTP streaming

VERMON imposes no total byte limit on SFTP uploads or regular file downloads. The HTTP handler renews its deadlines during transfer and uses a 128 KiB copy buffer. A stalled transfer can time out after two minutes without progress. Storage quotas, file permissions, browser and proxy constraints still apply. Uploads are staged as hidden .vermon-*.part files in the destination directory and published via SFTP rename after a complete write. An interrupted SSH connection may prevent temporary file cleanup. Browser downloads use the authenticated download endpoint directly.
