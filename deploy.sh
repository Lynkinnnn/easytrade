#!/bin/sh
# EasyTrade installer for a Linux server, or an SSH launcher for a client.
set -eu
main() {
  if [ "$#" -gt 0 ]; then
    if [ "$#" -ne 1 ]; then echo '用法：sh deploy.sh 用户@服务器' >&2; return 1; fi
    case "$1" in ''|-*) echo '请提供 SSH 用户和服务器地址。' >&2; return 1 ;; esac
    # The script may have arrived on stdin. Give SSH a terminal for login/sudo.
    ssh -t -o ExitOnForwardFailure=yes -L 127.0.0.1:18787:127.0.0.1:8787 "$1" '
      set -eu
      script=$(mktemp)
      trap '\''rm -f "$script"'\'' EXIT
      curl -fsSL --retry 2 https://raw.githubusercontent.com/Lynkinnnn/easytrade/main/deploy.sh -o "$script"
      sh "$script"
      echo "浏览器打开 http://127.0.0.1:18787 ，保持本终端开启。Ctrl+C 关闭访问隧道。"
      sleep infinity
    ' </dev/tty
    return
  fi
  if [ "$(uname -s)" != Linux ] || [ ! -d /run/systemd/system ]; then
    echo '请在使用 systemd 的 Linux 服务器运行，或从电脑运行时传入 用户@服务器。' >&2
    return 1
  fi
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo '目前提供 x86_64 和 ARM64 安装包。' >&2; return 1 ;;
  esac
  repository=https://github.com/Lynkinnnn/easytrade/releases
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  cd "$work"
  curl -fsSL --retry 2 "$repository/latest/download/SHA256SUMS" -o SHA256SUMS
  version=$(sed -n '1s/^# //p' SHA256SUMS)
  printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || { echo '发布版本号无效。' >&2; return 1; }
  archive="easytrade-linux-$arch.tar.gz"
  awk -v file="$archive" '$2 == file {print; found++} END {exit found != 1}' SHA256SUMS > selected.sha256
  curl -fsSL --retry 2 "$repository/download/$version/$archive" -o "$archive"
  sha256sum --check --status selected.sha256 || { echo '下载校验失败。' >&2; return 1; }
  tar -xzf "$archive"
  if [ "$(id -u)" -eq 0 ]; then
    sh install.sh "$version"
  else
    sudo sh install.sh "$version"
  fi
}
main "$@"
