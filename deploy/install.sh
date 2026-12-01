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

# Check that the package runs on this CPU before changing the installation.
./easytrade -h >/dev/null 2>&1 || {
  echo '此安装包无法在当前 CPU 上运行，请用 uname -m 核对架构。' >&2
  exit 1
}
test -r dist/index.html
if ! id easytrade >/dev/null 2>&1; then
  useradd --system --user-group --home-dir /var/lib/easytrade --no-create-home --shell /usr/sbin/nologin easytrade
fi
install -d -m 0755 /opt/easytrade/releases
release=$(mktemp -d /opt/easytrade/releases/build.XXXXXXXX)
chmod 0755 "$release"
install -m 0755 easytrade "$release/easytrade"
cp -R dist "$release/dist"
chmod -R a+rX "$release/dist"
install -m 0644 easytrade.service /etc/systemd/system/easytrade.service
ln -s "$release" "$release/next"
mv -Tf "$release/next" /opt/easytrade/current
systemctl daemon-reload
systemctl enable easytrade.service
systemctl restart easytrade.service
