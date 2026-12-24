#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
[[ $EUID == 0 && $# == 2 && -f $1 && -f $2 ]] || { echo 'Usage: sudo bash install.sh /absolute/path/terminal.pub /absolute/path/database.pub'; exit 1; }
command -v sshd >/dev/null || { echo 'Install openssh-server first'; exit 1; }
ssh-keygen -lf "$1" >/dev/null
ssh-keygen -lf "$2" >/dev/null
[[ $(awk '{print $2}' "$1") != $(awk '{print $2}' "$2") ]] || { echo 'Use separate SSH keys'; exit 1; }
bash install-monitor.sh
bash setup-remote.sh "$1"
bash setup-database.sh "$2"
echo 'Installation complete. Test both SSH accounts before closing your current SSH session.'
