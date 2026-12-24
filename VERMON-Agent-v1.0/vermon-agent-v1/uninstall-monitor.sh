#!/bin/bash
set -euo pipefail
[[ $EUID == 0 ]] || exit 1
systemctl disable --now vermon-agent
rm -f /usr/local/bin/vermon-agent /etc/systemd/system/vermon-agent.service
systemctl daemon-reload
echo 'Monitoring removed; credentials, SSH accounts and database configuration retained for manual review.'
