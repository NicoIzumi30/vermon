# Only replace installer-format entries on the dedicated VERMON accounts.
remote_keys(){
 awk -v opts='no-agent-forwarding,no-port-forwarding,no-X11-forwarding' -v key="$1" '
 BEGIN {split(key,k," ")}
 $1==opts && $2=="ssh-ed25519" && (NF==3 || (NF==4 && $4=="vermon-managed")) {next}
 ($1=="ssh-ed25519" && $2==k[2]) || ($2=="ssh-ed25519" && $3==k[2]) {seen=1}
 {print}
 END {if (!seen) print opts,key,"vermon-managed"}'
}
socket_key_matches(){
 local prefix="restrict,command=\"/usr/bin/socat STDIO UNIX-CONNECT:$1\" ssh-ed25519 "
 [[ $2 == "$prefix"* && ${2#"$prefix"} =~ ^[A-Za-z0-9+/=]+$ ]]
}
backup_keys(){
 local dest
 install -d -m 700 -o root -g root /var/backups/vermon
 dest=$(mktemp "/var/backups/vermon/$1.XXXXXXXX")
 cat "$2" > "$dest"
 echo "Backup SSH: $dest"
}
