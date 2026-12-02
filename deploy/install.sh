#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ "$(id -u)" != 0 ]; then
  echo '请使用 sudo sh install.sh' >&2
  exit 1
fi
if [ ! -d /run/systemd/system ]; then
  echo '需要使用 systemd 的 Linux 服务器。' >&2
  exit 1
fi
./easytrade -h >/dev/null 2>&1 || {
  echo '安装包无法在当前 CPU 上运行。' >&2
  exit 1
}
test -r dist/index.html
test -r easytrade.service
exec 9>/run/lock/easytrade-install.lock
flock 9
base=/opt/easytrade
current=$base/current
unit=/etc/systemd/system/easytrade.service
version=${1:-本地版本}
# Use the actual payload so the offline installer has the same update semantics.
fingerprint=$( (sha256sum easytrade easytrade.service install.sh; find dist -type f -exec sha256sum {} + | LC_ALL=C sort) | sha256sum | cut -d ' ' -f 1 )
healthy() {
  systemctl is-active --quiet easytrade && [ "$(curl --noproxy '*' -fsS --max-time 3 http://127.0.0.1:8787/api/config 2>/dev/null)" = '{"demo":false}' ]
}
wait_ready() {
  for attempt in 1 2 3 4 5 6 7 8 9 10; do
    if healthy; then return 0; fi
    sleep 1
  done
  return 1
}
point_current_at() {
  ln -s "$1" "$release/next"
  mv -Tf "$release/next" "$current"
}
if [ "$(cat "$current/.package-hash" 2>/dev/null || true)" = "$fingerprint" ]; then
  if ! healthy; then
    systemctl restart easytrade
    wait_ready || { echo '服务未就绪，可用 journalctl -u easytrade 查看日志。' >&2; exit 1; }
  fi
  echo "已是当前版本 $version。"
else
  if ! id easytrade >/dev/null 2>&1; then
    useradd --system --user-group --home-dir /var/lib/easytrade --no-create-home --shell /usr/sbin/nologin easytrade
  fi
  install -d -m 0755 "$base/releases"
  release=$(mktemp -d "$base/releases/build.XXXXXXXX")
  chmod 0755 "$release"
  install -m 0755 easytrade "$release/easytrade"
  cp -R dist "$release/dist"
  chmod -R a+rX "$release/dist"
  printf '%s\n' "$fingerprint" > "$release/.package-hash"
  previous=$(readlink -f "$current" 2>/dev/null || true)
  if [ -f "$unit" ]; then cp "$unit" "$release/previous.service"; fi
  install -m 0644 easytrade.service "$unit"
  point_current_at "$release"
  systemctl daemon-reload
  systemctl enable easytrade
  if systemctl restart easytrade && wait_ready; then
    echo "已安装 $version，服务已就绪。"
  else
    if [ -x "$previous/easytrade" ] && [ -f "$release/previous.service" ]; then
      point_current_at "$previous"
      install -m 0644 "$release/previous.service" "$unit"
      systemctl daemon-reload
      systemctl restart easytrade
      echo '新版启动失败，已切回上一版。' >&2
    fi
    echo '可用 journalctl -u easytrade 查看日志。' >&2
    exit 1
  fi
fi
code=$(runuser -u easytrade -- "$current/easytrade" -db /var/lib/easytrade/easytrade.db -init-owner)
if [ -n "$code" ]; then
  printf '首次设置码（请保存，用于设置账号密码）：%s\n' "$code"
fi
