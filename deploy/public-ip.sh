#!/bin/sh
# Publish an existing EasyTrade installation by IP or Nginx hostname.
set -eu

available() {
  listeners=$(ss -H -ltnp "sport = :$1") || exit 1
  [ -z "$listeners" ] || { [ "$pid" != 0 ] && ! printf '%s\n' "$listeners" | grep -Fv "pid=$pid," >/dev/null; }
}

write_caddyfile() {
  cat <<EOF
{
    ${challenge_port:+http_port $challenge_port}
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
  if [ -n "${challenge_port:-}" ]; then
    printf 'http://%s:%s {\n    bind 127.0.0.1\n    respond 404\n}\n' "$ip" "$challenge_port"
  elif [ "$redirect" = yes ]; then
    printf 'http://%s {\n    redir https://%s{uri} 308\n}\n' "$ip" "$authority"
  fi
}

write_nginx_site() {
  cat <<EOF
# Managed by EasyTrade public-ip.sh
server {
    listen 80;
    server_name $ip;
    location = /.well-known/easytrade-route {
        default_type text/plain;
        return 200 "easytrade-$ip-$port";
    }
    location ^~ /.well-known/acme-challenge/ {
        proxy_set_header Host \$host;
        proxy_pass http://127.0.0.1:$challenge_port;
    }
    location / {
        return 308 https://$authority\$request_uri;
    }
}
EOF
}

nginx_site_dir() {
  # Use the last standard site include in the main configuration. An existing
  # default vhost should retain precedence over the new literal-IP vhost.
  awk '
    /^# configuration file / {
      if (main) exit
      main = $0
      sub(/^# configuration file /, "", main)
      sub("[^/]*:$", "", main)
    }
    main && $1 == "include" {
      path = $2
      sub(/;$/, "", path)
      if (path ~ /(^|\/)(sites-enabled\/\*|conf\.d\/\*\.conf|vhost\/nginx\/\*\.conf)$/) {
        if (substr(path, 1, 1) != "/") path = main path
        sub("/[^/]*$", "", path)
        dir = path
      }
    }
    END { if (dir) print dir }
  ' "$1"
}

nginx_route() {
  curl --noproxy '*' -fsS --max-time 2 -H "Host: $1" \
    http://127.0.0.1/.well-known/easytrade-route 2>/dev/null
}

enable_nginx_site() {
  write_nginx_site > "$work/site.conf"
  activate_nginx_site zzzz-easytrade-public-ip.conf "$ip" ip_site_ready
}

ip_site_ready() {
  marker=easytrade-$ip-$port
  [ "$(nginx_route "$ip" || :)" = "$marker" ] &&
    [ "$(nginx_route easytrade-check.invalid || :)" != "$marker" ]
}

activate_nginx_site() {
  nginx -T > "$work/nginx.dump" || return 1
  site_dir=$(nginx_site_dir "$work/nginx.dump")
  if [ -z "$site_dir" ] || [ ! -d "$site_dir" ]; then
    echo '未找到现有 Nginx 的站点配置目录。请检查 nginx.conf 中的站点 include。' >&2
    return 1
  fi
  site=$site_dir/$1
  site_added=no
  if [ -L "$site" ] || { [ -e "$site" ] && ! cmp -s "$work/site.conf" "$site"; }; then
    echo "站点配置 $site 已存在且不匹配，请检查后重试。" >&2
    return 1
  elif [ ! -e "$site" ]; then
    # Create exclusively even if another tool writes a site after our check.
    (set -C; umask 022; cat "$work/site.conf" > "$site") || return 1
    site_added=yes
  fi
  if nginx -t > "$work/nginx-check" 2>&1 && ! grep -F "conflicting server name \"$2\"" "$work/nginx-check" >/dev/null; then
    if [ "$site_added" = no ] && "$3"; then return 0; fi
    if nginx -s reload; then
      for attempt in 1 2 3 4 5; do
        if "$3"; then return 0; fi
        sleep 1
      done
    fi
  fi
  cat "$work/nginx-check" >&2
  if [ "$site_added" = yes ]; then
    rm -f "$site"
    nginx -t && nginx -s reload || return 1
  fi
  echo "Nginx 站点 $2 验证失败，请检查已有的同名站点和默认站点配置。" >&2
  return 1
}

domain_http_ready() {
  path=/.well-known/acme-challenge/${probe##*/}
  [ "$(curl --noproxy '*' -fsS --max-time 3 -H "Host: $domain" "http://127.0.0.1$path" 2>/dev/null)" = "${probe##*/}" ] &&
    [ "$(curl --noproxy '*' -fsS --max-time 3 -H 'Host: easytrade-check.invalid' "http://127.0.0.1$path" 2>/dev/null)" != "${probe##*/}" ]
}

production_config() {
  case "$(curl --noproxy '*' -fsS "$@" 2>/dev/null)" in
    '{"demo":false}'|'{"demo":false,"public":true}') return 0 ;;
    *) return 1 ;;
  esac
}

domain_https_ready() {
  production_config --max-time 4 --resolve "$domain:443:127.0.0.1" "https://$domain/api/config" &&
    [ "$(default_certificate)" = "$original_default" ]
}

# Use only a digest of the default certificate to detect an unintended change
# to an existing HTTPS site. The actual EasyTrade check uses normal TLS trust.
default_certificate() {
  timeout 4 openssl s_client -connect 127.0.0.1:443 -servername easytrade-check.invalid </dev/null 2>/dev/null |
    openssl x509 -noout -fingerprint -sha256 2>/dev/null || :
}

publish_domain() {
  domain=$1
  if ! printf '%s\n' "$domain" | LC_ALL=C awk -F. '
    NR != 1 || NF < 2 || length > 253 || $NF !~ /[a-z]/ { exit 1 }
    { for (i=1; i<=NF; i++) if (length($i)>63 || $i !~ /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/) exit 1 }
  '; then
    echo '请传入小写的完整域名，例如 trade.example.com。' >&2; return 1
  fi
  nginx -t
  if ! command -v certbot >/dev/null; then
    command -v apt-get >/dev/null || { echo '请通过系统包管理器安装 certbot 后重试。' >&2; return 1; }
    apt-get update
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends certbot
  fi
  work=$(mktemp -d)
  webroot=/var/lib/easytrade-acme
  install -d -m 0755 "$webroot/.well-known/acme-challenge"
  probe=$(mktemp "$webroot/.well-known/acme-challenge/probe.XXXXXXXX")
  trap 'rm -f "$probe"; rm -rf "$work"' EXIT
  printf '%s' "${probe##*/}" > "$probe"
  chmod 0644 "$probe"
  # Use a bounded, unique basename for Nginx and Certbot on long hostnames.
  key=$(printf '%s' "$domain" | sha256sum | cut -c1-20)
  cert=easytrade-$key
  cat > "$work/site.conf" <<EOF
# EasyTrade HTTP validation for $domain
server {
    listen 80;
    server_name $domain;
    location ^~ /.well-known/acme-challenge/ {
        root $webroot;
        try_files \$uri =404;
    }
    location / { return 308 https://$domain\$request_uri; }
}
EOF
  activate_nginx_site "zzzz-$cert-http.conf" "$domain" domain_http_ready
  certbot certonly --non-interactive --agree-tos --register-unsafely-without-email \
    --webroot -w "$webroot" --cert-name "$cert" -d "$domain" --keep-until-expiring \
    --deploy-hook 'nginx -t && nginx -s reload' || {
    echo '证书申请失败。请检查域名的公网 DNS 和入站 TCP 80 后重试。' >&2; return 1
  }
  cat > "$work/site.conf" <<EOF
# EasyTrade HTTPS for $domain
server {
    listen 443 ssl;
    server_name $domain;
    ssl_certificate /etc/letsencrypt/live/$cert/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/$cert/privkey.pem;
    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host \$http_host;
        proxy_set_header X-Forwarded-Proto https;
    }
}
EOF
  original_default=$(default_certificate)
  activate_nginx_site "zzzz-$cert-https.conf" "$domain" domain_https_ready
  if systemctl cat certbot.timer >/dev/null 2>&1; then systemctl enable --now certbot.timer; fi
  printf 'HTTPS 已就绪。手机或电脑打开 https://%s/\n' "$domain"
}

main() {
  ip=${1:-}
  if [ "$ip" = --domain ]; then
    [ "$#" = 2 ] || { echo '用法：--domain trade.example.com' >&2; return 1; }
  elif [ "$#" != 1 ] || ! printf '%s\n' "$ip" | awk -F. '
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
  if ! production_config --max-time 5 http://127.0.0.1:8787/api/config; then
    echo 'EasyTrade 正式服务尚未就绪，请先检查 systemctl status easytrade。' >&2
    return 1
  fi
  exec 9>/run/lock/easytrade-https-install.lock
  flock 9
  if [ "$ip" = --domain ]; then publish_domain "$2"; return; fi
  command -v ss >/dev/null || { echo '请先安装 iproute2，再执行此命令。' >&2; return 1; }
  unit=easytrade-https.service
  pid=$(systemctl show --property=MainPID --value "$unit" 2>/dev/null || true)
  pid=${pid:-0}
  dir=/opt/easytrade/https
  challenge_port=
  redirect=no
  if available 80; then redirect=yes; fi
  if [ "$redirect" = no ] && { ! available 443 || grep -q 'http_port 19080' "$dir/Caddyfile" 2>/dev/null; }; then
    if ! ss -H -ltnp 'sport = :80' | grep -F '"nginx"' >/dev/null || ! command -v nginx >/dev/null; then
      echo '端口 80 和 443 已被使用，请在现有反向代理中将 HTTPS 转发到 127.0.0.1:8787。' >&2
      return 1
    fi
    port=9443
    challenge_port=19080
    if ! available "$port" || ! available "$challenge_port"; then
      echo '此 Nginx 部署需要空闲的 TCP 9443 和回环端口 19080。请检查端口占用。' >&2
      return 1
    fi
    authority=$ip:$port
    disabled_challenge=disable_tlsalpn_challenge
  elif available 443; then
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
  if [ -n "$challenge_port" ]; then enable_nginx_site; fi
  if ! cmp -s "$work/$unit" "/etc/systemd/system/$unit" || ! cmp -s "$work/Caddyfile" "$dir/Caddyfile"; then
    install -m 0644 "$work/Caddyfile" "$dir/Caddyfile"
    install -m 0644 "$work/$unit" "/etc/systemd/system/$unit"
    systemctl daemon-reload
    systemctl restart "$unit"
  fi
  systemctl enable --now "$unit"
  printf '正在为 %s 申请或检查 HTTPS 证书…\n' "$ip"
  for attempt in $(seq 1 30); do
    if production_config --connect-to "$ip:$port:127.0.0.1:$port" --max-time 3 "https://$authority/api/config"; then
      printf 'HTTPS 已就绪。手机或电脑打开 https://%s/\n' "$authority"
      return
    fi
    sleep 2
  done
  if [ "$port" -eq 443 ]; then ports=443; else ports="80、$port"; fi
  echo "证书或入口尚未就绪。请确认公网 IP 正确、云防火墙和主机防火墙已放行 TCP $ports，再执行同一命令。" >&2
  echo '查看详情：journalctl -u easytrade-https -n 25 --no-pager' >&2
  return 1
}
main "$@"
