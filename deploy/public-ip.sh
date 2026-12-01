#!/bin/sh
# Publish an existing EasyTrade installation at its public IPv4 address.
set -eu

available() {
  listeners=$(ss -H -ltnp "sport = :$1") || exit 1
  [ -z "$listeners" ] || { [ "$pid" != 0 ] && ! printf '%s\n' "$listeners" | grep -Fv "pid=$pid," >/dev/null; }
}

write_caddyfile() {
  cat <<EOF
{
    admin off
    persist_config off
    auto_https disable_redirects
    default_sni $ip
    servers {
        protocols h1 h2
    }
}
https://$authority {
    tls {
        issuer acme https://acme-v02.api.letsencrypt.org/directory {
            profile shortlived
            $disabled_challenge
        }
    }
    reverse_proxy 127.0.0.1:8787
}
EOF
  if [ "$redirect" = yes ]; then
    printf 'http://%s {\n    redir https://%s{uri} 308\n}\n' "$ip" "$authority"
  fi
}

main() {
  ip=${1:-}
  if [ "$#" != 1 ] || ! printf '%s\n' "$ip" | awk -F. '
    NR != 1 || NF != 4 { exit 1 }
    { for (i=1; i<=4; i++) if ($i !~ /^(0|[1-9][0-9]?[0-9]?)$/ || $i+0 > 255) exit 1 }
  '; then
    echo '请传入这台 VPS 的公网 IPv4 地址。' >&2
    return 1
  fi
  if [ "$(id -u)" != 0 ] || [ ! -d /run/systemd/system ]; then
    echo '请在已安装 EasyTrade 的 Linux VPS 上用 root 或 sudo 运行。' >&2
    return 1
  fi
  if [ "$(curl --noproxy '*' -fsS --max-time 5 http://127.0.0.1:8787/api/config)" != '{"demo":false}' ]; then
    echo 'EasyTrade 正式服务尚未就绪，请先检查 systemctl status easytrade。' >&2
    return 1
  fi
  command -v ss >/dev/null || { echo '请先安装 iproute2，再执行此命令。' >&2; return 1; }
  exec 9>/run/lock/easytrade-https-install.lock
  flock 9
  unit=easytrade-https.service
  pid=$(systemctl show --property=MainPID --value "$unit" 2>/dev/null || true)
  pid=${pid:-0}
  redirect=no
  if available 80; then redirect=yes; fi
  if available 443; then
    port=443
    authority=$ip
    disabled_challenge=disable_http_challenge
  elif [ "$redirect" = yes ] && available 8443; then
    port=8443
    authority=$ip:8443
    disabled_challenge=disable_tlsalpn_challenge
  else
    echo '现有服务占用了 HTTPS 入口；请让现有反向代理转发到 127.0.0.1:8787。当前端口占用：' >&2
    ss -Hltnp '( sport = :80 or sport = :443 or sport = :8443 )' >&2
    return 1
  fi

  version=2.11.9
  case "$(uname -m)" in
    x86_64) arch=amd64; digest=5b8cb7faf8726a2028ad96a66e54e6e81e8f361bc6175e5d22bbd997cc5177fb ;;
    aarch64|arm64) arch=arm64; digest=5e377cff994fc9362a6fcf695c53f226cfca3a3ef85bd3a3687cf252d6310165 ;;
    *) echo '目前支持 AMD64 和 ARM64。' >&2; return 1 ;;
  esac
  dir=/opt/easytrade/https
  install -d -m 0755 "$dir"
  work=$(mktemp -d "$dir/setup.XXXXXXXX")
  trap 'rm -rf "$work"' EXIT
  bin="$dir/caddy-$version"
  if [ ! -x "$bin" ]; then
    archive="caddy_${version}_linux_${arch}.tar.gz"
    curl -fsSL --retry 3 --retry-all-errors --connect-timeout 15 "https://github.com/caddyserver/caddy/releases/download/v$version/$archive" -o "$work/caddy.tgz"
    (cd "$work" && printf '%s  caddy.tgz\n' "$digest" | sha256sum -c --status && tar -xzf caddy.tgz caddy)
    install -m 0755 "$work/caddy" "$bin"
  fi
  write_caddyfile > "$work/Caddyfile"
  cat > "$work/$unit" <<EOF
[Unit]
Description=EasyTrade public HTTPS
Wants=network-online.target easytrade.service
After=network-online.target easytrade.service
[Service]
DynamicUser=yes
StateDirectory=easytrade-https
StateDirectoryMode=0700
Environment=HOME=/var/lib/easytrade-https
Environment=XDG_DATA_HOME=/var/lib/easytrade-https
Environment=XDG_CONFIG_HOME=/var/lib/easytrade-https
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ExecStart=$bin run --config $dir/Caddyfile --adapter caddyfile
Restart=on-failure
RestartSec=5
[Install]
WantedBy=multi-user.target
EOF
  "$bin" fmt --overwrite "$work/Caddyfile"
  "$bin" adapt --config "$work/Caddyfile" --adapter caddyfile >/dev/null
  if ! cmp -s "$work/$unit" "/etc/systemd/system/$unit" || ! cmp -s "$work/Caddyfile" "$dir/Caddyfile"; then
    install -m 0644 "$work/Caddyfile" "$dir/Caddyfile"
    install -m 0644 "$work/$unit" "/etc/systemd/system/$unit"
    systemctl daemon-reload
    systemctl restart "$unit"
  fi
  systemctl enable --now "$unit"
  printf '正在为 %s 申请或检查 HTTPS 证书…\n' "$ip"
  for attempt in $(seq 1 30); do
    if [ "$(curl --noproxy '*' --connect-to "$ip:$port:127.0.0.1:$port" --max-time 3 -fsS "https://$authority/api/config" 2>/dev/null)" = '{"demo":false}' ]; then
      printf 'HTTPS 已就绪。手机或电脑打开 https://%s/\n' "$authority"
      return
    fi
    sleep 2
  done
  if [ "$port" -eq 443 ]; then ports=443; else ports='80、8443'; fi
  echo "证书或入口尚未就绪。请确认公网 IP 正确、云防火墙和主机防火墙已放行 TCP $ports，再执行同一命令。" >&2
  echo '查看详情：journalctl -u easytrade-https -n 25 --no-pager' >&2
  return 1
}
main "$@"
