<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import DecisionPanel from './DecisionPanel.vue'
import { vixRegime, vixTime, type Signal, type VixReading } from './decision'
import MarketChart from './MarketChart.vue'
import { useDailyIndicators } from './useDailyIndicators'
import ZoneList from './ZoneList.vue'
import DailyReview from './DailyReview.vue'
import MomentumPanel from './MomentumPanel.vue'
import PublicRecords from './PublicRecords.vue'
import {
  biasLabel,
  sessionDate,
  type IndicatorPoint,
  zoneEventLabel,
  zoneGap,
  zoneRange,
  price,
  request,
  type Bar,
  type PriceZone,
  type ZoneEvent,
  type ReferenceLevels,
} from './model'
type Row = {
  Symbol: string
  Name: string
  Group: string
  Exchange?: string
  Theme?: string
  Price?: number
  TradeTime?: string
}
type Market = {
  Feed: string
  Status: string
  CheckedAt?: string
  Quotes: Row[]
}
type ReferenceRow = {
  Symbol: string
  Name: string
  Group: string
  Exchange?: string
  Theme?: string
  Price: number
  PreviousClose: number
  AsOf: string
  FetchedAt: string
  Cached: boolean
  Bars: Bar[]
  Levels?: ReferenceLevels
}
type References = { Rows: Record<string, ReferenceRow>; Updating: boolean }
type LevelAlert = {
  Decision?: Signal
  Study?: IndicatorPoint
  ID: number
  Symbol: string
  AsOf: number
  Kind: ZoneEvent
  Zone: PriceZone
  Price: number
}
type Inbox = { Following: string[]; Alerts: LevelAlert[] }
const props = defineProps<{ review: boolean; publicAccess: boolean }>()
const vix = ref<VixReading | null>(null)
const emit = defineEmits<{ expired: [] }>()
const chartPanel = ref<HTMLElement>()
const sortByZone = ref(false)
const defaultSymbol = 'QQQ'
const symbolFromURL = () =>
  new URL(location.href).searchParams.get('symbol')?.trim().toUpperCase() || defaultSymbol
const market = ref<Market>(),
  latest = ref<References>(),
  symbol = ref(symbolFromURL()),
  referenceError = ref(''),
  marketError = ref('')
function syncSymbol() {
  const url = new URL(location.href)
  const fromURL = symbolFromURL()
  const known = market.value?.Quotes
  symbol.value = known?.length && !known.some((q) => q.Symbol === fromURL)
    ? defaultSymbol
    : fromURL
  if (url.searchParams.has('symbol') && url.searchParams.get('symbol') !== symbol.value) {
    url.searchParams.set('symbol', symbol.value)
    history.replaceState(history.state, '', url)
  }
}
function selectSymbol(next: string) {
  if (next === symbol.value) return
  const url = new URL(location.href)
  url.searchParams.set('symbol', next)
  history.pushState(history.state, '', url)
  symbol.value = next
}
const symbolPicker = computed({ get: () => symbol.value, set: selectSymbol })
function openChart(next: string) {
  selectSymbol(next)
  chartPanel.value?.scrollIntoView({ block: 'start' })
}
const selected = computed(() => latest.value?.Rows[symbol.value])
const levels = computed(() => selected.value?.Levels)
const pausedLevels = computed(() => {
  if (referenceError.value) return '无法核对最新区间，连接恢复后会自动更新。'
  if (levels.value?.Stale)
    return '行情或收盘日线已超过 7 个自然日未更新，当前区间与提醒已暂停。'
  return ''
})
const activeZones = computed(() =>
  pausedLevels.value ? [] : (levels.value?.Zones ?? []),
)

const indicatorDay = computed(() =>
  props.review || pausedLevels.value ? 0 : (levels.value?.BaseDay ?? 0),
)
const { points, error: indicatorError, retry: retryIndicators } = useDailyIndicators(
  () => symbol.value, () => indicatorDay.value, () => emit('expired'),
)

const inbox = ref<Inbox>(),
  inboxError = ref(''),
  saving = ref(false),
  notice = ref('')
const followingSymbols = computed(() => new Set(inbox.value?.Following))
const following = computed(() => followingSymbols.value.has(symbol.value))
let subscriptionRevision = 0
async function toggleSubscription() {
  if (saving.value || !inbox.value) return
  const target = symbol.value,
    enabled = !following.value
  saving.value = true
  subscriptionRevision++
  try {
    await request('level-alerts', { Symbol: target, Enabled: enabled })
    const current = inbox.value.Following.filter((item) => item !== target)
    inbox.value.Following = enabled ? [...current, target] : current
    inboxError.value = ''
  } catch (e) {
    if ((e as { status?: number }).status === 401) emit('expired')
    else inboxError.value = '提醒设置保存失败，请重试。'
  } finally {
    subscriptionRevision++
    saving.value = false
  }
}
const instruments = computed<Row[]>(
  () => market.value?.Quotes ?? Object.values(latest.value?.Rows ?? {}),
)
const updating = computed(
  () => !referenceError.value && (!latest.value || latest.value.Updating),
)
const feedName = computed(() =>
  market.value?.Feed === 'sip' ? 'Alpaca SIP' : 'Alpaca IEX',
)
type ZoneStatus = {
  label: string
  tone: 'inside' | 'support' | 'pressure' | 'unavailable'
  distance?: number
  zone?: PriceZone
}
function zoneStatus(quote: number | undefined, plan: ReferenceLevels | undefined): ZoneStatus {
  if (!quote) return { label: '暂无报价', tone: 'unavailable' }
  if (referenceError.value || plan?.Stale)
    return { label: '区间暂不可用', tone: 'unavailable' }
  if (!plan?.Zones.length) return { label: '暂无区间', tone: 'unavailable' }
  let zone = plan.Zones[0]
  let gap = zoneGap(zone, quote)
  for (const candidate of plan.Zones.slice(1)) {
    const candidateGap = zoneGap(candidate, quote)
    if (candidateGap < gap) {
      zone = candidate
      gap = candidateGap
    }
  }
  if (gap === 0) return { label: '区间内', tone: 'inside', distance: 0, zone }
  const distance = 100 * gap / quote
  const percent = distance < 0.1 ? '<0.1%' : distance.toFixed(1) + '%'
  const zoneBelowQuote = quote > zone.High
  return {
    label: (zoneBelowQuote ? '距支撑 ' : '距压力 ') + percent,
    tone: zoneBelowQuote ? 'support' : 'pressure',
    distance,
    zone,
  }
}
const changeFormat = new Intl.NumberFormat('zh-CN', {
  style: 'percent',
  signDisplay: 'exceptZero',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})
const rows = computed(() =>
  instruments.value.map((q) => {
    const history = latest.value?.Rows[q.Symbol]
    const isTrade = !!(
      q.Price && q.TradeTime &&
      (!history || Date.parse(q.TradeTime) > Date.parse(history.AsOf))
    )
    const shownPrice = isTrade ? q.Price : history?.Price
    const asOf = isTrade ? q.TradeTime : history?.AsOf
    const source = isTrade
      ? feedName.value + (marketError.value ? ' · 缓存' : '')
      : history
        ? history.Cached || referenceError.value ? '腾讯 · 缓存' : '腾讯 · 延时'
        : '等待数据'
    // PreviousClose belongs to the session of the reference quote.
    const change = shownPrice && asOf && history?.PreviousClose &&
      timeET(asOf).slice(0, 10) === timeET(history.AsOf).slice(0, 10)
        ? shownPrice / history.PreviousClose - 1 : null
    return {
      ...q,
      isTrade, source, asOf, shownPrice, change,
      zone: zoneStatus(shownPrice, history?.Levels),
    }
  }),
)
const selectedQuote = computed(() =>
  rows.value.find((row) => row.Symbol === symbol.value),
)
const watchGroups = computed(() => [
  { label: '指数、ETF 与个股', speculative: false, items: rows.value.filter(q => !q.Theme) },
  { label: '投机观察', speculative: true, items: rows.value.filter(q => q.Theme) },
].filter(group => group.items.length))
const overviewGroups = computed(() => {
  if (!sortByZone.value) return watchGroups.value
  return [{
    label: '按区间接近度',
    speculative: false,
    items: [...rows.value].sort((a, b) =>
      (a.zone.distance ?? Infinity) - (b.zone.distance ?? Infinity) || 0,
    ),
  }]
})
const official = computed(() => {
  const venue = selectedQuote.value?.Exchange
  return venue ? 'https://www.tradingview.com/symbols/' + venue + '-' + symbol.value + '/' : undefined
})
const formatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
})
const timeET = (iso: string) => formatter.format(new Date(iso))
const alpacaStatuses: Record<string, string> = {
  unconfigured: 'Alpaca 未配置',
  unauthorized: 'Alpaca 权限不足',
  invalid_feed: 'Alpaca 配置有误',
  rate_limited: 'Alpaca 暂时限流',
  unavailable: 'Alpaca 暂不可用',
  empty: 'Alpaca 尚无成交',
  connected: 'Alpaca 已连接',
}
const decisionRevision = ref(0)
const refreshing = ref(false)
const refreshMessage = ref('')
let disposed = false
let timer: ReturnType<typeof setTimeout>
let pending: Promise<void> | undefined
async function load(manual: boolean) {
  const revision = subscriptionRevision
  const handleError = (e: unknown) => {
    if ((e as { status?: number }).status === 401) emit('expired')
  }
  const reference = request<References>('reference', manual ? {} : undefined)
    .then((v) => {
      if (!disposed) {
        latest.value = v
        referenceError.value = ''
      }
    })
    .catch((e) => {
      if (!disposed) {
        referenceError.value = '行情更新失败'
        handleError(e)
      }
    })
  // A manual provider batch may generate alerts for this user's subscriptions.
  const inboxReady = manual ? reference : Promise.resolve()
  await Promise.all([
    reference,
    inboxReady.then(() => request<Inbox>('level-alerts'))
      .then((v) => {
        if (disposed || saving.value || revision !== subscriptionRevision)
          return
        const newest = v.Alerts[0]
        if (
          inbox.value &&
          newest &&
          !inbox.value.Alerts.some((a) => a.ID === newest.ID)
        ) {
          notice.value = [
            newest.Symbol,
            zoneEventLabel[newest.Kind],
            zoneRange(newest.Zone),
          ].join(' · ')
        }
        inbox.value = v
        inboxError.value = ''
      })
      .catch((e) => {
        if (!disposed) {
          inboxError.value = '站内提醒暂时无法更新。'
          handleError(e)
        }
      }),
    request<Market>('market')
      .then((v) => {
        if (!disposed) {
          market.value = v
          syncSymbol()
          marketError.value = ''
        }
      })
      .catch((e) => {
        if (!disposed) {
          marketError.value = 'Alpaca 连接失败'
          handleError(e)
        }
      }),
  ])
}

function refreshResult(previous: typeof rows.value) {
  const references = latest.value?.Rows ?? {}
  if (referenceError.value || !Object.keys(references).length)
    return '未能取得最新日线行情，请稍后重试。'
  const partial = rows.value.some(
    (q) => !references[q.Symbol] || references[q.Symbol].Cached,
  )
  const feed = market.value?.Status
  if (
    marketError.value || partial ||
    (feed !== 'connected' && feed !== 'unconfigured')
  )
    return '部分行情暂未取得，显示现有数据，可重试。'
  const updated = rows.value.some((q) => {
    const old = previous.find((row) => row.Symbol === q.Symbol)
    return old?.asOf !== q.asOf || old?.shownPrice !== q.shownPrice
  })
  return updated ? '行情已更新' : '已检查，暂无新报价'
}

async function refresh(manual = false) {
  if (disposed || refreshing.value || (!manual && pending)) return
  clearTimeout(timer)
  if (manual) {
    refreshing.value = true
    refreshMessage.value = ''
    await pending
    if (disposed) return
  }
  const previous = rows.value
  pending = load(manual)
  await pending
  pending = undefined
  if (disposed) return
  if (manual) {
    refreshMessage.value = refreshResult(previous)
    decisionRevision.value++
    refreshing.value = false
  } else if (!refreshing.value) {
    refreshMessage.value = ''
  }
  if (!refreshing.value)
    timer = setTimeout(() => refresh(), latest.value?.Updating ? 1800 : 15000)
}
onMounted(() => {
  window.addEventListener('popstate', syncSymbol)
  refresh()
})
onBeforeUnmount(() => {
  window.removeEventListener('popstate', syncSymbol)
  disposed = true
  clearTimeout(timer)
})
</script>
<template>
  <main class="workspace source-page">
    <div class="intro">
      <div>
        <div class="eyeline">美股 · 美东时间</div>
        <h1>{{ review ? '历史复盘' : '市场行情' }}</h1>
        <div v-if="!review" class="section-links">
          <a href="#watch-overview">盯盘总览</a>
          <a v-if="selected && !pausedLevels" href="#momentum"
            >看 {{ symbol }} 区间与动量</a
          >
          <a href="#decision-panel">VIX{{ vix ? ' ' + price(vix.Value) + '（' + (vix.Basis === 'close' ? '收盘' : vix.Stale ? '留存' : '延时') + '）' : '' }} · 盘中判断与成绩单</a>
          <a href="#public-records">看公开操作与持仓</a>
        </div>
      </div>
      <a
        v-if="notice && !review"
        href="#level-inbox"
        class="new-alert"
        role="status"
        >{{ notice }}</a
      >
    </div>
    <div :class="{ 'market-grid': !review }">
      <section ref="chartPanel" class="panel provider-chart">
        <div class="panelhead chart-tools">
          <h2>{{ review ? '日线复盘' : '行情图' }}</h2>
          <label class="pick">
            <select v-model="symbolPicker" aria-label="标的">
              <option v-if="!instruments.some((q) => q.Symbol === symbol)" :value="symbol">{{ symbol }}</option>
              <optgroup v-for="group in watchGroups" :key="group.label" :label="group.label">
                <option v-for="q in group.items" :key="q.Symbol" :value="q.Symbol">
                  {{ q.Symbol }} · {{ q.Name }}{{ q.Theme ? ' · ' + q.Theme : '' }}
                </option>
              </optgroup>
            </select>
          </label>
          <button
            type="button"
            class="refresh-button"
            :disabled="refreshing"
            :aria-busy="refreshing"
            @click="refresh(true)"
          >
            <span aria-hidden="true">↻</span>{{ refreshing ? '刷新中' : '刷新行情' }}
          </button>
        </div>
        <p class="refresh-status" role="status">{{ refreshMessage }}</p>
        <DailyReview
          v-if="review && selected"
          :key="symbol"
          :symbol="symbol"
          :bars="selected.Bars"
          :levels="levels"
          :cached="selected.Cached || !!referenceError"
          @expired="emit('expired')"
        />
        <template v-else-if="selected">
          <div class="quote-summary">
            <div>
              <strong class="current-price">{{
                price(selectedQuote?.shownPrice ?? selected.Price)
              }}</strong>
              <small>{{ selected.Group === '指数' ? '点' : 'USD' }}</small>
              <b v-if="selectedQuote?.change != null" :class="selectedQuote.change > 0 ? 'up' : selectedQuote.change < 0 ? 'down' : ''"
                >{{ changeFormat.format(selectedQuote.change) }}</b
              >
            </div>
            <p>
              <template v-if="selectedQuote?.isTrade">{{ selectedQuote.source }}</template>
              <template v-else>
                腾讯证券 · 延时报价<span v-if="selected.Cached || referenceError">
                  · 上次成功获取的数据</span>
              </template>
              <br />行情时间 {{ timeET(selectedQuote?.asOf ?? selected.AsOf) }} ET
            </p>
          </div>
          <MarketChart
            :bars="selected.Bars"
            :points="points"
            :zones="activeZones"
            :symbol="symbol"
            :revision="decisionRevision"
            :cached="selected.Cached || !!referenceError"
            @expired="emit('expired')"
          />
          <section class="level-plan" aria-label="关键区间">
            <div class="level-heading">
              <h2>关键区间</h2>
              <button
                :disabled="saving || !inbox"
                :aria-pressed="following"
                @click="toggleSubscription"
              >
                {{ following ? '已开启站内提醒' : '开启站内提醒' }}
              </button>
            </div>
            <p v-if="pausedLevels" class="basis down" role="status">
              {{ pausedLevels
              }}<span v-if="levels?.BaseDay">
                最近收盘日 {{ sessionDate(levels.BaseDay) }}。</span
              >
            </p>
            <ZoneList v-else :zones="activeZones" :quote="selectedQuote?.shownPrice ?? selected.Price" />
            <p class="basis">
              约每 5
              分钟比较一次延时报价，记录进入或越过区间的提醒。支撑收复、突破回踩等确认提醒使用已收盘的 15 分钟线。
            </p>
            <p v-if="inboxError" role="alert" class="down">{{ inboxError }}</p>
          </section>
          <MomentumPanel
            v-if="!pausedLevels"
            :points="points"
            :error="indicatorError"
            :through="indicatorDay"
            :quote="selectedQuote?.shownPrice ?? selected.Price"
            :zones="activeZones"
            @retry="retryIndicators"
          />
        </template>
        <div v-else class="empty" role="status">
          <p>
            {{
              updating
                ? '正在读取 ' + symbol + ' 的行情…'
                : '暂时没有 ' + symbol + ' 的可用行情。'
            }}
          </p>
        </div>
        <DecisionPanel v-if="!review" :key="symbol" :symbol="symbol" :revision="decisionRevision" @volatility="vix = $event" @expired="emit('expired')" />
        <div class="chartfoot">
          <span>图表 · TradingView Lightweight Charts™</span
          ><a v-if="official" :href="official" target="_blank" rel="noopener noreferrer"
            >查看 {{ symbol }} 外部日内图</a
          >
        </div>
      </section>
      <div v-if="!review" class="sidebar">
        <section id="watch-overview" class="panel quote-feed" aria-labelledby="watch-overview-title">
          <div class="panelhead overview-head">
            <h2 id="watch-overview-title">盯盘总览</h2>
            <button type="button" class="zone-sort" :aria-pressed="sortByZone" @click="sortByZone = !sortByZone">
              按区间接近度排序
            </button>
          </div>
          <p v-if="marketError || market" class="market-note overview-note">
            {{ marketError || (market ? alpacaStatuses[market.Status] : '') }}
            <template v-if="sortByZone"> · 区间内优先</template>
          </p>
          <p v-if="referenceError" class="market-note" role="status">
            {{ referenceError }}。保留带原始时间的已有记录。
          </p>
          <table class="quotes-table">
            <thead>
              <tr>
                <th scope="col">标的</th>
                <th scope="col">报价 / 涨跌</th>
                <th scope="col">区间状态</th>
              </tr>
            </thead>
            <tbody v-for="group in overviewGroups" :key="group.label" :aria-label="group.label">
              <tr v-if="group.speculative">
                <th colspan="3" scope="rowgroup">{{ group.label }}</th>
              </tr>
              <tr
                v-for="q in group.items"
                :key="q.Symbol"
                :class="{ picked: q.Symbol === symbol }"
              >
                <td>
                  <div class="overview-symbol">
                    <button type="button" class="ticker-link" :aria-current="q.Symbol === symbol ? 'true' : undefined" @click="openChart(q.Symbol)">
                      {{ q.Symbol }}
                    </button>
                    <span v-if="followingSymbols.has(q.Symbol)" class="watch-bell" role="img" aria-label="已订阅提醒" title="已订阅提醒">🔔</span>
                  </div>
                  <small v-if="q.Theme" class="watch-theme">{{ q.Theme }}</small>
                </td>
                <td class="overview-quote">
                  <b>{{ q.shownPrice ? price(q.shownPrice) : '—' }}</b>
                  <small class="watch-change" :class="q.change == null ? 'quote-muted' : q.change > 0 ? 'up' : q.change < 0 ? 'down' : ''">
                    {{ q.change == null ? '—' : changeFormat.format(q.change) }}
                  </small>
                  <small class="quote-muted">
                    {{ q.source }}
                    <time v-if="q.asOf" :datetime="q.asOf" :title="timeET(q.asOf) + ' ET'">{{ timeET(q.asOf).slice(5) }} ET</time>
                  </small>
                </td>
                <td>
                  <span class="zone-badge" :class="q.zone.tone">{{ q.zone.label }}</span>
                  <small v-if="q.zone.zone" class="quote-muted watch-range" :title="q.zone.zone.Role">
                    {{ zoneRange(q.zone.zone) }}
                  </small>
                </td>
              </tr>
            </tbody>
          </table>
        </section>
        <PublicRecords :key="symbol" :symbol="symbol" />
      </div>
    </div>
    <section v-if="!review" id="level-inbox" class="panel inbox">
      <div class="panelhead"><h2>我的站内提醒</h2></div>
      <p v-if="!inbox" class="market-note">
        {{ inboxError || '正在读取提醒…' }}
      </p>
      <template v-else>
        <p class="market-note">
          {{
            inbox.Following.length
              ? '已订阅 ' + inbox.Following.join('、')
              : '在标的的「关键区间」开启提醒。'
          }}<template v-if="inbox.Following.length"
            >。服务运行期间，关闭网页也会保存新提醒。</template
          >
        </p>
        <p v-if="publicAccess" class="market-note">访客订阅自首次开启起保留 90 天，可在同一浏览器查看。</p>
        <ol v-if="inbox.Alerts.length" class="alert-list">
          <li v-for="a in inbox.Alerts" :key="a.ID">
            <button class="ticker-link" @click="openChart(a.Symbol)">
              {{ a.Symbol }}
            </button>
            <b>{{ zoneEventLabel[a.Kind] }}</b>
            <span
              >{{ zoneRange(a.Zone) }} · {{ a.Zone.Role }} ·
              {{ a.Zone.Source }} · 报价 {{ price(a.Price) }}</span
            >
            <small>{{ a.Zone.Note }}</small>
            <small v-if="a.Decision">已收盘 15 分钟线 · {{a.Decision.EventClass}} · {{a.Decision.Factors.VolumeSymbol}} 量比 {{a.Decision.Factors.RVOL?.toFixed(2)??'—'}} · {{(a.Decision.Events??[]).map(e=>e.TimeET+' ET '+e.Name).join('、')}}</small>
            <small v-if="a.Decision?.VIX">VIX {{ price(a.Decision.VIX.Value) }} · {{ vixRegime(a.Decision.VIX) }} · {{ vixTime(a.Decision.VIX) }}</small>
            <small v-if="a.Study"
              >触发时可见的日线 · {{ sessionDate(a.Study.Day) }} ·
              {{ biasLabel[a.Study.Bias]
              }}<template v-if="a.Study.RSI !== null">
                · RSI {{ a.Study.RSI.toFixed(1) }}</template
              ></small
            >
            <small
              >行情截至
              {{ timeET(new Date(a.AsOf * 1000).toISOString()) }} ET</small
            >
          </li>
        </ol>
        <p v-else class="market-note">暂无订阅后新触发的提醒。</p>
      </template>
    </section>
    <footer class="legal">
      TradingView Lightweight Charts™ · Copyright © 2025 TradingView, Inc.
      <a href="/chart-license.txt">Apache 2.0</a> ·
      <a
        href="https://www.tradingview.com/"
        target="_blank"
        rel="noopener noreferrer"
        >TradingView</a
      >
    </footer>
  </main>
</template>
<style scoped>
.level-plan {
  margin: 0 16px 12px;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.level-heading,
.alert-list li {
  display: flex;
  align-items: center;
  gap: 8px 16px;
  flex-wrap: wrap;
}
.level-heading {
  justify-content: space-between;
}
.level-heading button {
  font-size: 0.83rem;
}
.level-heading button[aria-pressed='true'] {
  color: var(--green);
  background: #edf5ee;
}
.basis {
  margin-top: 6px;
  font-size: 0.8rem;
  line-height: 1.55;
  color: var(--muted);
}
.alert-list {
  list-style: none;
  padding: 0;
  margin: 8px 0 0;
  max-height: 240px;
  overflow: auto;
}
.alert-list li {
  padding: 6px 0;
  border-top: 1px solid var(--line);
}
.inbox {
  margin-top: 14px;
}
.alert-list {
  padding: 0 14px 10px;
  font-size: 0.88rem;
}
.new-alert {
  font-weight: 600;
}
.market-grid {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(270px, 1fr);
  gap: 14px;
  align-items: start;
}
.sidebar {
  min-width: 0;
}
.provider-chart,
.quote-feed {
  scroll-margin-top: 12px;
}
.section-links {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 18px;
  margin-top: 6px;
  font-size: 0.82rem;
}
.chart-tools {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 10px 16px;
  padding-block: 11px;
}
.pick {
  position: relative;
  width: min(100%, 14rem);
  margin: 0;
}
.pick::after {
  content: '';
  pointer-events: none;
  position: absolute;
  right: 15px;
  top: calc(50% - 5px);
  width: 7px;
  height: 7px;
  border: solid var(--green);
  border-width: 0 1.5px 1.5px 0;
  transform: rotate(45deg);
}
.pick select {
  appearance: none;
  min-height: 44px;
  margin: 0;
  padding: 0 32px 0 12px;
  background: #f3f7f3;
  color: #214b3b;
  border: 1px solid #ccdbd0;
  border-radius: 7px;
  font-weight: 600;
  text-overflow: ellipsis;
}
.refresh-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-height: 44px;
  min-width: 7em;
  padding: 0 12px;
  color: white;
  background: #1a573e;
  border-color: #1a573e;
  font-size: .875rem;
  font-weight: 600;
}
.refresh-button:hover:enabled { background: #164832; }
.refresh-button span { font-size: 1.25rem; line-height: 1; }
.refresh-status:not(:empty) {
  padding: 8px 18px;
  background: #f3f7f3;
  color: #355846;
  font-size: .875rem;
}
.quote-summary {
  padding: 16px 18px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.quote-summary p,
.market-note {
  font-size: 0.82rem;
  line-height: 1.55;
  color: #53665c;
}
.quote-summary b {
  font-size: 0.9rem;
  margin-left: 8px;
}
.current-price {
  font-size: 1.9rem;
  letter-spacing: -0.04em;
  margin-right: 0.25rem;
}
.market-note {
  padding: 10px 14px;
}
.chartlabel {
  padding-bottom: 10px;
}
.chartfoot {
  padding-top: 11px;
}
.quotes-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.85rem;
}
.quotes-table :is(td, th) {
  text-align: left;
  padding: 7px 9px;
  border-top: 1px solid #e2e9e3;
}
.quotes-table th {
  background: #f4f7f3;
}
.quotes-table .picked {
  background: #eef6ee;
}
.overview-head {
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}
.zone-sort {
  padding: 5px 9px;
  min-height: 34px;
  font-size: 0.78rem;
  white-space: nowrap;
}
.zone-sort[aria-pressed='true'] {
  background: #e9f4ed;
  border-color: #9fc7b1;
  color: #15583f;
  font-weight: 650;
}
.overview-note {
  padding-block: 6px;
}
.overview-symbol {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  column-gap: 4px;
}
.watch-bell {
  font-size: 0.72rem;
}
.overview-quote {
  font-variant-numeric: tabular-nums;
}
.quotes-table :is(small, time) {
  display: block;
  font-size: 0.68rem;
}
.quotes-table time,
.watch-range,
.zone-badge {
  white-space: nowrap;
}
.watch-theme,
.quote-muted {
  color: var(--muted);
}
.quotes-table .watch-change {
  font-size: 0.75rem;
  font-weight: 650;
}
@media (min-width: 1080px) {
  .quotes-table .watch-change {
    display: inline-block;
    margin-left: 5px;
  }
}
.zone-badge {
  display: inline-block;
  padding: 2px 5px;
  border-radius: 4px;
  color: #53665c;
  background: #eef1ed;
  font-size: 0.74rem;
  font-weight: 620;
}
.zone-badge.inside {
  color: #15583f;
  background: #d9eee0;
}
.zone-badge.support {
  color: #176361;
  background: #e2f0ee;
}
.zone-badge.pressure {
  color: #78521b;
  background: #f7ecd9;
}
.watch-range {
  margin-top: 3px;
  font-variant-numeric: tabular-nums;
}
.ticker-link {
  padding: 0;
  border: 0;
  font-weight: 650;
  color: #246149;
  background: transparent;
}
@media (max-width: 900px) {
  .market-grid {
    grid-template-columns: 1fr;
  }
  .quote-summary {
    padding: 12px;
  }
}
@media (max-width: 540px) {
  .chart-tools { grid-template-columns: minmax(0, 1fr) auto; padding: 12px; gap: 8px; }
  .chart-tools h2 { grid-column: 1 / -1; }
  .pick { width: 100%; }
  .quotes-table :is(td, th) { padding-inline: 7px; }
}
</style>
