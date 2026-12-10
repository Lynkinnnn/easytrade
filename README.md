# EasyTrade

首页由本地打包的图表库绘制腾讯证券未复权日 K 线。盯盘总览列出 17 个标的的报价、涨跌幅、美东行情时间、最近区间及订阅状态。按区间接近度排序时，区间内的标的排在前面，其余按距最近区间边界占当前报价的百分比排序。切换标的同步到浏览器地址，可刷新或分享。后端默认按需每五分钟向腾讯证券批量取数。点击行情图旁的「刷新行情」可立即检查当前图表与盯盘总览，多人同时刷新或在一批取数完成后 15 秒内再点会共用结果。SQLite 缓存最近一次有效数据，数据源延时或中断时保留原始报价时间。外部日内图通过对应标的的 TradingView 链接打开。

「投机观察」收录 Oklo（OKLO，先进核能）、Strategy（MSTR，比特币储备）、Energy Fuels（UUUU，铀矿与稀土）、Rocket Lab（RKLB，商业航天）和 IonQ（IONQ，量子计算）。五只股票沿用关键区间、站内提醒和历史复盘。盘中相对强弱分别以 NLR、IBIT、URA、XLI、XLK 为参考，价格与点位始终使用个股自身行情。

行情图用横向色带标出观察区间，上下两条边对应区间边界。SPX 和 TSLA 的首批手工标注来自用户提供的视野环球财经截图，观察期为美东日期 2026-12-01 至 2026-12-07。标注缺省有效期为自起始日起 7 个自然日，也可在 `zone_notes.json` 明确指定截止日期（含当天）。新版本从自己的起始日期接替旧版本。到期后自动采用当时可得的收盘日线测算区间。使用 `-zone-notes 文件路径` 启动服务即可载入该文件的全部版本。

日线技术区间在收到新收盘数据后滚动重算，盘中用延时报价判断是否触及边界。行情页用服务端当前美东日期判断有效期，收盘后展示下一期计划。报价或基准日线落后超过 7 个自然日时暂停展示当前点位，行情和日线恢复后自动重算。提醒按触发所属交易日检查区间有效期和基准日线时效，历史复盘仍用所选交易日。

没有对应日期的来源标注时，用最近 40 根已收盘日线寻找左右各两日确认的波段转折。按价格聚集，单组价差最多取近 14 日平均真实波幅的 0.8 倍，两侧各留 0.1 倍波幅。同一区间至少有两次相隔四个交易日的转折，两次记为中、三次及以上记为强，展示距基准收盘最近的四组。展开区间可以核对转折日期。行情不足时显示缺口。这些强弱描述历史转折次数。

站内提醒按约五分钟一轮的延时报价，比较两次观察价相对区间的位置，记录进入、上穿上沿和跌破下沿。跨越整个区间时只记录越过的边界。每个账号对同一标的、区间与事件每天最多收到一次，订阅前及过期行情不补发。新提醒同时保存触发前一个交易日的动量指标，旧提醒保留原记录。

「区间与日线动量」将当前价格对照最近观察区间。MACD 快线为 EMA12 减 EMA26，信号线取快线的 9 期 EMA，柱值为两线之差。RSI14 采用 Wilder 平滑，EMA20 用于标记均线与观察区间的重叠。各 EMA 从窗口首个完整周期的算术平均值起算。柱值为正且 RSI 高于 50 标为偏强，柱值为负且 RSI 低于 50 标为偏弱。价格触发提醒时会保留指标方向分歧的情况。完整判断至少需要 34 根已收盘日线，历史复盘用复盘日前一次收盘的指标与所选日实际收盘作对照。

腾讯日线采集窗口为 250 个交易日，首页保留最近 120 根 K 线。日图可显示 EMA50、SMA200 和原始日线成交量，SMA200 从第 200 根已收盘数据起算。日线判断同时提供 SMA50、前 20 日均量比、Wilder ATR14、与此前 60 日比较的 ATR/收盘价分位，以及对齐日期的 5 日 / 20 日 QQQ、SPY 涨跌幅差。分位不高于 25 为波动挤压，不低于 75 为波动偏高。

「公开操作与持仓」按标的显示人工核实的本人原文、SEC Form 4 和 13F 记录。维护位置为 `src/publicRecords.ts`。每条保留披露日期、记录类型、来源链接和已知交易或持仓日期。复盘仅展示披露日在所选交易日之前的资料。期权持仓与自动披露采集尚未接入。

可选 Alpaca 最新成交。将 `APCA_API_KEY_ID` 和 `APCA_API_SECRET_KEY` 设为服务端环境变量，按账户权限设置 `EASYTRADE_ALPACA_FEED=iex` 或 `sip`，重启生效。列表在 Alpaca 的成交时间较新时显示其来源和价格。现金指数使用腾讯指数报价。日线图及图头报价始终标明腾讯来源。[Alpaca 行情说明](https://docs.alpaca.markets/us/docs/market-data-faq)

「历史复盘」按所选交易日之前已收盘的日线或当时已收录的资料复原观察区间，并列出当天的收盘相对位置和日线覆盖情况。日线无法确定区间内的成交顺序。

### 盘中判断与提醒成绩单

在「市场行情」选择标的，点击「盘中判断与成绩单」。在「关键区间」开启站内提醒后，服务端会在浏览器关闭时继续监测，记录到当前账号的收件箱。

- **图表周期与打点**。首页可切换日 K 与最近有数据的一个交易日的 15 分钟 K 线。历史复盘按所选交易日展示。EMA20 和 MACD 按当前周期计算，15 分钟图可叠加日内 VWAP 并显示成交量。SPX 和 NDX 的成交量分别采用同一时刻的 SPY 和 QQQ，指数价格轴只显示指数点位。首次触及、支撑收复和压力突破按保存的信号收盘时间打点，图下可展开区间明细。
- **区间确认**。新浪美股的常规交易时段 15 分钟线用于判断首次触及、支撑收复或失守、压力突破、回踩确认及突破失效。区间来自该交易日前已收盘的日线或当期来源标注。近期分钟线至少经过 15 分钟并由两次采集核对，数据源延时会推迟提醒。连续分钟线有缺口时，后续确认暂停。新订阅只接收订阅后发生并及时观测到的信号。
- **提醒成绩单**。对比首次触及、收复或回踩确认后一小时的跌破比例、回落比例和平均最大不利波动，同时显示等待确认的时间与价格变化、错过的上涨和样本数。按运行记录、真实分钟线历史回算、重大事件日筛选。历史复盘截至所选交易日收盘。分钟线与统计记录滚动保留 90 天，首次安装的历史覆盖取决于行情源可提供的范围。
- **量价依据**。量比用当根成交量除以前 20 个已采集交易日同一时段的平均成交量，显示样本数。VWAP 用开盘以来的成交额除以成交量。SPX、NDX 的量价指标分别采用 SPY、QQQ，并标出代理 ETF 的名称和美元单位。
- **相对强弱和上涨参与度**。用同一时刻的开盘至今涨幅比较个股、行业或主题参考 ETF 和大盘。QQQ / NDX 显示纳指 100 成分证券的涨跌平家数；SPY / SPX 使用 SPY 基金持仓与腾讯延时报价，显示覆盖数、名单日期及报价时间。历史只显示已留存的参与度快照。[Nasdaq 成分数据](https://api.nasdaq.com/api/quote/list-type/nasdaq100) · [State Street 每日持仓](https://www.ssga.com/library-content/products/fund-data/etfs/us/holdings-daily-us-en-spy.xlsx)
- **VIX 市场环境**。首页和盘中判断显示 VIX 现货指数、行情时间、相对参考收盘的变化和此前 60 个交易日的分位。Yahoo Finance 的 `^VIX` 提供延时盘中行情，Cboe 提供官方日收盘。本站将 75 分位及以上、25 分位及以下分别标为波动预期偏高和偏低。VIX 用来解释大盘预期波幅，支撑和突破提醒沿用标的自身的确认条件。历史复盘截至股票常规时段收盘，新产生的 15 分钟区间信号留存其收盘时点对应的 VIX 背景。缺少盘中数据时显示有日期的参考值。[Cboe 指数说明](https://www.cboe.com/tradable-products/vix) · [官方日收盘](https://www.cboe.com/tradable-products/vix/vix-historical-data)
- **日内结构与宏观**。前日和上周高低点、开盘 15/30 分钟区间、跳空回补和波幅消耗按信号时点计算，ATR 取前一交易日。VWAP 的标准差带用 15 分钟成交均价和成交量加权。宏观使用 Yahoo Finance 延时的 `^TNX`、`^VIX3M`、`^VXN`、`IWM`、`HYG`、`SPY` 和 `BTC-USD`。IWM 和 HYG 比较同时段较前收涨跌幅与 SPY 的差，BTC 比较滚动 24 小时；报价注明实际美东时间。
- **因子成绩单**。可关联筛选均线方向、15 分钟量比、VIX 期限结构、波幅消耗及 OpEx。成绩按标的或分组汇总，区分支撑和压力及信号方向。触及压力、支撑失守及突破失败按向下评估。历史快照未存的因子显示缺样本。BLS 排期含 PPI，常规月度 OpEx 和季度集中到期单独标记，QQQ、NDX、AMD 可看到关联 NVDA 的预计财报。
- **事件日历**。展示未来七天的 CPI、非农就业、FOMC 决议日及所选个股的预计财报。提醒保存当时收录的当天事件；排期不全单独标识。所有时刻均为美东时间。[美国劳工统计局日历](https://www.bls.gov/schedule/) · [美联储会议日历](https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm) · [Nasdaq 财报日历](https://www.nasdaq.com/market-activity/earnings)

## 本地运行

从源代码构建需要 Node.js 20+、npm 和 Go 1.24+。

```sh
npm ci
npm run build
go run .
```

打开 [本机 EasyTrade](http://127.0.0.1:8787) 即可查看行情与历史复盘。行情和提醒数据保存在 `data/easytrade.db`。访客订阅从首次开启起保留 90 天，通过同一浏览器查看。

## 一键安装与更新

在有 systemd 的 Ubuntu / Debian 服务器终端执行同一条命令即可安装或更新。服务器需能访问 GitHub，通过 root 或可使用 sudo 的账号操作。

```sh
curl -fsSL https://raw.githubusercontent.com/Lynkinnnn/easytrade/main/deploy.sh | sh
```

也可以从自己的 Mac 安装并直接访问。将 `ubuntu@你的服务器IP` 换成自己的 SSH 地址：

```sh
curl -fsSL https://raw.githubusercontent.com/Lynkinnnn/easytrade/main/deploy.sh | sh -s -- ubuntu@你的服务器IP
```

从 Mac 运行时，命令会同时建立 SSH 隧道。看到就绪提示后打开 [EasyTrade](http://127.0.0.1:18787)，保持终端开启。再次使用同一命令前，用 Ctrl+C 关闭旧隧道，服务器上的服务会继续运行。

首次安装会按 CPU 选择 AMD64 或 ARM64 安装包，校验 SHA-256，并启用开机启动。默认开放免登录访问。发布新版后，重新执行同一条命令即可更新。原有账号、订阅和提醒保存在 `/var/lib/easytrade/easytrade.db`，重新启用账号模式后可用原账号查看。

### 恢复账号登录

在 `/etc/easytrade.env` 设置 `EASYTRADE_REQUIRE_LOGIN=1` 并重启 EasyTrade。直接运行程序时也可使用 `-require-login`。若数据库尚未创建管理员，可在服务器执行下面的命令一次性生成账号密码。

```sh
sudo -u easytrade /opt/easytrade/current/easytrade -db /var/lib/easytrade/easytrade.db -init-admin
```

已设置密码的用户忘记密码时，服务器管理员可为该登录账号生成新的单次设置码，并使旧密码和该用户的会话立即失效。将下方的 `LOGIN_NAME` 替换为用户的登录账号。

```sh
sudo -u easytrade /opt/easytrade/current/easytrade -db /var/lib/easytrade/easytrade.db -reset-password LOGIN_NAME
```

应用默认监听 `127.0.0.1:8787`。需要 Alpaca 时，在 `/etc/easytrade.env` 写入服务端环境变量再重启服务。需要离线安装时，可下载对应架构的 [Linux 安装包](https://github.com/Lynkinnnn/easytrade/releases/latest)，解压后执行 `sudo sh install.sh`。

### 直接用服务器 IP 访问

已安装 EasyTrade 的 VPS 可以单独启用公网 HTTPS。把示例 IP 换成 VPS 的公网 IPv4，在 VPS 的 root 终端运行：

```sh
curl -fsSL https://raw.githubusercontent.com/Lynkinnnn/easytrade/main/deploy/public-ip.sh | sh -s -- 203.0.113.10
```

看到「HTTPS 已就绪」后，在手机或电脑打开命令打印的地址，默认可直接访问。脚本根据 VPS 的端口占用选择入口。在云安全组和主机防火墙放行对应的入站 TCP 端口。

| VPS 上的端口 | 浏览器地址示例 | 需放行 |
| --- | --- | --- |
| 443 可用 | `https://203.0.113.10/` | 443，另可开放 80 用于跳转 |
| 443 已用，80 和 8443 可用 | `https://203.0.113.10:8443/` | 80、8443 |
| 443 已用，80 由 Nginx 监听 | `https://203.0.113.10:9443/` | 80、9443 |

在 Nginx 模式下，脚本为这个 IP 新增一个 HTTP 站点，测试配置后平滑重载。访问 `http://服务器IP/` 会跳转到 9443，证书验证请求经 Nginx 转发到回环端口 19080。此模式需要 9443 和 19080 可用，并支持主配置中常见的 `sites-enabled/*`、`conf.d/*.conf` 和 `vhost/nginx/*.conf` 站点目录。若已有同名 IP 站点或检查失败，脚本会撤回本次新增的站点文件。

入口由 `easytrade-https` 服务运行 Caddy，使用自动续期的短期 IP 证书。用于验证的端口需持续开放。日常访问无需 SSH，应用更新继续使用原一键命令。要关闭公网入口，运行 `sudo systemctl disable --now easytrade-https`。使用 Nginx 模式时，再移除站点目录中脚本创建的 `zzzz-easytrade-public-ip.conf`，执行 `sudo nginx -t && sudo nginx -s reload` 恢复原来的 HTTP 路由。[Let's Encrypt IP 证书说明](https://letsencrypt.org/2026/01/15/6day-and-ip-general-availability/)

### 让手机和朋友通过域名访问

将子域名的 A 记录指向服务器公网 IPv4，在云安全组和主机防火墙放行 TCP 80、443。

**已有 Nginx 的 VPS** 可以在 root 终端执行以下命令，把示例域名换成自己的子域名。

```sh
curl -fsSL https://raw.githubusercontent.com/Lynkinnnn/easytrade/main/deploy/public-ip.sh | sh -s -- --domain trade.example.com
```

此模式适用于已有 IPv4 HTTP 和 HTTPS 站点的 Nginx。脚本新增这个域名的站点配置，申请证书并将 HTTPS 请求转发给 `127.0.0.1:8787`。在 Debian 或 Ubuntu 上会按需安装 Certbot，并启用发行版提供的 `certbot.timer`。签发使用 Let's Encrypt 服务条款和无邮箱注册模式，续期后会平滑重载 Nginx。请持续开放 80 供证书验证，在显示「HTTPS 已就绪」后访问命令打印的网址。[Certbot Webroot 说明](https://eff-certbot.readthedocs.io/en/stable/using.html#webroot)

**新服务器使用 Caddy** 时，可按官方步骤安装稳定版。如果配置了 AAAA 记录，应确保 IPv6 也能访问同一站点。[Caddy 安装文档](https://caddyserver.com/docs/install#debian-ubuntu-raspbian)

在服务器运行 `sudoedit /etc/caddy/Caddyfile`，为自己的域名添加下面的站点块，保留已有站点的配置。若已用 Nginx 或其他反向代理承载站点，直接在现有代理中将该域名转发到 `http://127.0.0.1:8787`，保留原始 Host 并传递 `X-Forwarded-Proto: https`。

```caddyfile
trade.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

把示例域名换成自己的域名，在服务器运行：

```sh
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
curl -fsS https://trade.example.com/api/config
```

域名接口显示 `"public":true` 后，手机和电脑可直接打开同一 HTTPS 网址。Caddy 会为满足公网验证条件的域名申请、续期证书。[Caddy HTTPS 反向代理说明](https://caddyserver.com/docs/quick-starts/reverse-proxy#https-from-client-to-proxy)

### 更新、备份和查看日志

维护者在需要发布的提交上推送形如 `v1.2.3` 的新标签，GitHub Actions 会构建两种架构的安装包，验证安装和更新，再发布到 GitHub Releases。服务器执行一键命令后更新到最新发布版。安装脚本将新版本放在 `/opt/easytrade/releases/`，再切换 `/opt/easytrade/current`。服务状态和最近日志可用以下命令查看：

```sh
systemctl status easytrade --no-pager
sudo journalctl -u easytrade -n 60 --no-pager
```

数据库采用 SQLite WAL 模式。安装有 `sqlite3` 命令时，可通过在线备份创建单个一致的快照，再将备份保存在另一台机器上：

```sh
sudo -u easytrade sqlite3 /var/lib/easytrade/easytrade.db ".backup '/var/lib/easytrade/backup-$(date +%F-%H%M%S).db'"
```

## 验证

```sh
go test ./...
npm run build
```

合成价格仅在 Go 测试中用于验证触发和投递逻辑。图表库使用 TradingView Lightweight Charts™，遵循其 Apache 2.0 许可证及署名要求。
