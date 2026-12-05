#!/usr/bin/env bash
# Deploys share-server to a Linux server behind Caddy, over SSH.
#
#   cmd/share-server/deploy.sh <ssh target> <host name>
#   SSH_KEY=~/.ssh/id_ed25519_xxx cmd/share-server/deploy.sh root@1.2.3.4 share.example.com
#
# - builds for linux/amd64 and installs /usr/local/bin/dn-share-server
# - runs it as the system user dn-share (systemd unit dn-share), on
#   127.0.0.1:18790, keeping shares in /var/lib/dn-share
# - the first time, makes an upload token: its SHA-256 goes to
#   /etc/dn-share.env on the server, the token itself only to
#   ~/.config/daily-notebook/share-token on this Mac (paste it into
#   设置 → 分享, then delete the file). ROTATE_TOKEN=1 makes a new one.
# - adds a Caddy site for <host name> unless the Caddyfile has it already,
#   validating first and keeping a backup (Caddy gets the certificate)
#
# Running it again updates the binary and keeps the token and the shares.
set -euo pipefail

target=${1:?usage: deploy.sh <ssh target> <host name>}
host=${2:?usage: deploy.sh <ssh target> <host name>}
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=15)
[[ -n "${SSH_KEY:-}" ]] && ssh_opts+=(-i "$SSH_KEY")

root=$(cd "$(dirname "$0")/../.." && pwd)
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT

echo "› building"
(cd "$root" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$build/dn-share-server" ./cmd/share-server)

hash=""
if [[ "${ROTATE_TOKEN:-}" == 1 ]] || ! ssh "${ssh_opts[@]}" "$target" test -f /etc/dn-share.env; then
  echo "› making an upload token"
  token=$(openssl rand -base64 36 | tr -d '\n=+/')
  hash=$(printf '%s' "$token" | shasum -a 256 | cut -d' ' -f1)
  mkdir -p ~/.config/daily-notebook
  (umask 077 && printf '%s\n' "$token" > ~/.config/daily-notebook/share-token)
fi

echo "› uploading"
scp "${ssh_opts[@]}" -q "$build/dn-share-server" "$target:/tmp/dn-share-server.new"

echo "› installing"
ssh "${ssh_opts[@]}" "$target" HOST="$host" HASH="$hash" bash -s <<'REMOTE'
set -euo pipefail
id dn-share >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin dn-share
install -m 755 /tmp/dn-share-server.new /usr/local/bin/dn-share-server
rm -f /tmp/dn-share-server.new
install -d -o dn-share -g dn-share -m 755 /var/lib/dn-share
if [[ -n "$HASH" ]]; then
  (umask 077 && printf 'DN_SHARE_TOKEN_SHA256=%s\n' "$HASH" > /etc/dn-share.env)
fi
cat > /etc/systemd/system/dn-share.service <<'UNIT'
[Unit]
Description=Daily Notebook share server
After=network.target

[Service]
User=dn-share
Group=dn-share
EnvironmentFile=/etc/dn-share.env
ExecStart=/usr/local/bin/dn-share-server -addr 127.0.0.1:18790 -dir /var/lib/dn-share
Restart=on-failure
RestartSec=2
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ReadWritePaths=/var/lib/dn-share
RestrictAddressFamilies=AF_INET AF_INET6
LockPersonality=yes

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable dn-share >/dev/null 2>&1
systemctl restart dn-share
sleep 1
systemctl is-active --quiet dn-share || { journalctl -u dn-share -n 20 --no-pager; exit 1; }

caddyfile=/etc/caddy/Caddyfile
if ! grep -qE "^${HOST//./\\.}[[:space:]]*\{" "$caddyfile"; then
  backup="$caddyfile.bak-$(date -u +%Y%m%dT%H%M%S)"
  cp "$caddyfile" "$backup"
  cat >> "$caddyfile" <<SITE

# Daily Notebook 分享（cmd/share-server）：只监听 127.0.0.1:18790
$HOST {
	reverse_proxy 127.0.0.1:18790
}
SITE
  if ! caddy validate --config "$caddyfile" --adapter caddyfile >/dev/null 2>&1; then
    cp "$backup" "$caddyfile"
    echo "Caddyfile 校验失败，已恢复原文件" >&2
    exit 1
  fi
  systemctl reload caddy
  echo "Caddy: 已添加 $HOST（备份 $backup）"
fi
REMOTE

echo "› checking https://$host"
for i in $(seq 1 20); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "https://$host/_/share.js" || true)
  [[ "$code" == 200 ]] && break
  sleep 3
done
[[ "$code" == 200 ]] || { echo "https://$host 还没有就绪（$code），稍后再试" >&2; exit 1; }
echo "✓ https://$host"
[[ -n "$hash" ]] && echo "上传令牌在 ~/.config/daily-notebook/share-token：填进「设置 → 分享」后删除这个文件"
exit 0
