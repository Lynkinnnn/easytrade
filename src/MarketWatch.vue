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
const props = defineProps<{ review: boolean }>()
const vix = ref<VixReading | null>(null)
const emit = defineEmits<{ expired: [] }>()
const market = ref<Market>(),
  latest = ref<References>(),
  symbol = ref(new URL(location.href).searchParams.get('symbol') || 'QQQ'),
  referenceError = ref(''),
  marketError = ref('')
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
const following = computed(
  () => inbox.value?.Following.includes(symbol.value) ?? false,
)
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
const rows = computed(() =>
  instruments.value.map((q) => {
    const history = latest.value?.Rows[q.Symbol]
    if (
      q.Price &&
      q.TradeTime &&
      (!history || Date.parse(q.TradeTime) > Date.parse(history.AsOf))
    ) {
      return {
        ...q,
        source: feedName.value + (marketError.value ? ' · 缓存' : ''),
        isTrade: true,
        asOf: q.TradeTime,
        shownPrice: q.Price,
      }
    }
    return {
      ...q,
      isTrade: false,
      source: history
        ? history.Cached || referenceError.value
          ? '腾讯 · 缓存'
          : '腾讯 · 延时'
        : '等待数据',
      asOf: history?.AsOf,
      shownPrice: history?.Price,
    }
  }),
)
const selectedQuote = computed(() =>
  rows.value.find((row) => row.Symbol === symbol.value),
)
const change = computed(() => {
  const previous = selected.value?.PreviousClose
  const current = selectedQuote.value?.shownPrice ?? selected.value?.Price
  return previous && current != null ? (current / previous - 1) * 100 : null
})
const watchGroups = computed(() => [
  { label: '指数、ETF 与个股', speculative: false, items: rows.value.filter(q => !q.Theme) },
  { label: '投机观察', speculative: true, items: rows.value.filter(q => q.Theme) },
].filter(group => group.items.length))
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
          if (
            v.Quotes.length &&
            !v.Quotes.some((q) => q.Symbol === symbol.value)
          )
            symbol.value = 'QQQ'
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
onMounted(() => refresh())
onBeforeUnmount(() => {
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
      <section class="panel provider-chart">
        <div class="panelhead chart-tools">
          <h2>{{ review ? '日线复盘' : '行情图' }}</h2>
          <label class="pick">
            <select v-model="symbol" aria-label="标的">
              <option v-if="!instruments.length" :value="symbol">{{ symbol }}</option>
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
              <b v-if="change !== null" :class="change >= 0 ? 'up' : 'down'"
                >{{ change >= 0 ? '+' : '' }}{{ change.toFixed(2) }}%</b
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
          <div v-if="selected.Bars.length" class="chartlabel">
            <span
              >日 K 线<span v-if="selectedQuote?.isTrade"> · 腾讯证券</span><span v-if="activeZones.length">
                · 本期观察区间</span
              ></span
            ><span>未复权</span>
          </div>
          <MarketChart
            v-if="selected.Bars.length"
            :key="symbol"
            :bars="selected.Bars"
            :points="points"
            :zones="activeZones"
            :symbol="symbol"
          />
          <p v-else class="empty">已取得报价，日线暂不可用。</p>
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
            <ZoneList v-else :zones="activeZones" :quote="selected.Price" />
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
            :quote="selected.Price"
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
        <section class="panel quote-feed">
          <div class="panelhead"><h2>自选行情</h2></div>
          <p class="market-note">
            每条价格标注来源和行情时间。{{
              marketError || (market ? alpacaStatuses[market.Status] : '')
            }}。
          </p>
          <p v-if="referenceError" class="market-note" role="status">
            {{ referenceError }}。保留带原始时间的已有记录。
          </p>
          <table class="quotes-table">
            <thead>
              <tr>
                <th>标的</th>
                <th>报价</th>
                <th>来源 / 时间 ET</th>
              </tr>
            </thead>
            <tbody v-for="group in watchGroups" :key="group.label" :aria-label="group.label">
              <tr v-if="group.speculative">
                <th colspan="3" scope="rowgroup">{{ group.label }}</th>
              </tr>
              <tr
                v-for="q in group.items"
                :key="q.Symbol"
                :class="{ picked: q.Symbol === symbol }"
              >
                <td>
                  <button class="ticker-link" @click="symbol = q.Symbol">
                    {{ q.Symbol }}
                  </button>
                  <small v-if="q.Theme">{{ q.Theme }}</small>
                </td>
                <td>{{ q.shownPrice ? price(q.shownPrice) : '—' }}</td>
                <td>
                  {{ q.source
                  }}<small v-if="q.asOf">{{ timeET(q.asOf) }}</small>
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
        <ol v-if="inbox.Alerts.length" class="alert-list">
          <li v-for="a in inbox.Alerts" :key="a.ID">
            <button class="ticker-link" @click="symbol = a.Symbol">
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
  padding: 6px 12px;
  border-top: 1px solid #e2e9e3;
}
.quotes-table th {
  background: #f4f7f3;
}
.quotes-table .picked {
  background: #eef6ee;
}
.quotes-table small {
  display: block;
  font-size: 0.72rem;
  white-space: nowrap;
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
}
</style>
