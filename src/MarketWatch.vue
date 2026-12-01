<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import MarketChart from './MarketChart.vue'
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
  Study?: IndicatorPoint
  ID: number
  Symbol: string
  AsOf: number
  Kind: ZoneEvent
  Zone: PriceZone
  Price: number
}
type Inbox = { Following: string[]; Alerts: LevelAlert[] }
defineProps<{ review: boolean }>()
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
const change = computed(() => {
  const q = selected.value
  return q?.PreviousClose ? (q.Price / q.PreviousClose - 1) * 100 : null
})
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
        source: feedName.value,
        asOf: q.TradeTime,
        shownPrice: q.Price,
      }
    }
    return {
      ...q,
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
const official = computed(() => {
  const venue =
    symbol.value === 'SPY' ? 'AMEX' : symbol.value === 'SPX' ? 'SP' : 'NASDAQ'
  return (
    'https://www.tradingview.com/symbols/' + venue + '-' + symbol.value + '/'
  )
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
let disposed = false,
  timer: ReturnType<typeof setTimeout>,
  busy = false
async function refresh() {
  if (disposed || busy) return
  clearTimeout(timer)
  busy = true
  const revision = subscriptionRevision
  const handleError = (e: unknown) => {
    if ((e as { status?: number }).status === 401) emit('expired')
  }
  await Promise.all([
    request<Inbox>('level-alerts')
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
    request<References>('reference')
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
          market.value = undefined
          handleError(e)
        }
      }),
  ])
  busy = false
  if (!disposed)
    timer = setTimeout(refresh, latest.value?.Updating ? 1800 : 15000)
}
onMounted(refresh)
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
        <div class="panelhead">
          <h2>{{ symbol }} {{ review ? '日线复盘' : '行情图' }}</h2>
          <label class="pick"
            >标的<select v-model="symbol" aria-label="标的">
              <option v-if="!instruments.length" value="QQQ">QQQ</option>
              <option
                v-for="q in instruments"
                :key="q.Symbol"
                :value="q.Symbol"
              >
                {{ q.Symbol }} · {{ q.Name }}
              </option>
            </select></label
          >
        </div>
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
              <strong class="current-price">{{ price(selected.Price) }}</strong>
              <small>{{ selected.Group === '指数' ? '点' : 'USD' }}</small>
              <b v-if="change !== null" :class="change >= 0 ? 'up' : 'down'"
                >{{ change >= 0 ? '+' : '' }}{{ change.toFixed(2) }}%</b
              >
            </div>
            <p>
              腾讯证券 · 延时报价<span v-if="selected.Cached || referenceError">
                · 上次成功获取的数据</span
              ><br />行情时间 {{ timeET(selected.AsOf) }} ET
            </p>
          </div>
          <div v-if="selected.Bars.length" class="chartlabel">
            <span
              >日 K 线<span v-if="activeZones.length">
                · 本期观察区间</span
              ></span
            ><span>未复权</span>
          </div>
          <MarketChart
            v-if="selected.Bars.length"
            :key="symbol"
            :bars="selected.Bars"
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
              分钟比较两次延时报价。进入区间、上穿上沿或跌破下沿时提醒，跳过整个区间只记录越过的边界。
            </p>
            <p v-if="inboxError" role="alert" class="down">{{ inboxError }}</p>
          </section>
          <MomentumPanel
            v-if="!pausedLevels"
            :symbol="symbol"
            :through="levels?.BaseDay ?? 0"
            :quote="selected.Price"
            :zones="activeZones"
            @expired="emit('expired')"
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
          <button v-if="!updating" @click="refresh">重新读取</button>
        </div>
        <div class="chartfoot">
          <span>图表 · TradingView Lightweight Charts™</span
          ><a :href="official" target="_blank" rel="noopener noreferrer"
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
            <tbody>
              <tr
                v-for="q in rows"
                :key="q.Symbol"
                :class="{ picked: q.Symbol === symbol }"
              >
                <td>
                  <button class="ticker-link" @click="symbol = q.Symbol">
                    {{ q.Symbol }}
                  </button>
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
.pick {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: #455b50;
}
.pick select {
  width: auto;
  max-width: 190px;
  margin: 0;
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
  .pick select {
    max-width: 165px;
  }
}
</style>
