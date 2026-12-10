<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import {
  createChart,
  createSeriesMarkers,
  TickMarkType,
  type SeriesMarker,
  type Time,
  type IPrimitivePaneRenderer,
  CandlestickSeries,
  HistogramSeries,
  LineSeries,
  CrosshairMode,
  ColorType,
  type IChartApi,
  type ISeriesApi,
  type UTCTimestamp,
} from 'lightweight-charts'
import {
  type Bar,
  type IndicatorPoint,
  type PriceZone,
  type ZoneEvent,
  request,
  zoneEventLabel,
  price,
  sessionDate,
  zoneRange,
} from './model'
import { asET } from './decision'

type ChartBar = Bar & { Volume?: number | null; VWAP?: number | null }
type ChartSignal = { End: number; Kind: ZoneEvent; Zone: PriceZone }
type IntradayChart = {
  Day: number
  Bars: ChartBar[]
  Points: IndicatorPoint[] | null
  Zones: PriceZone[] | null
  Signals: ChartSignal[]
  VolumeSymbol: string
  Updating: boolean
}

const props = defineProps<{
  zones?: PriceZone[]
  bars: Bar[]
  symbol: string
  points?: IndicatorPoint[]
  day?: number
  revision?: number
  cached?: boolean
}>()
const emit = defineEmits<{ expired: [] }>()
const frame = ref<'daily' | 'intraday'>('daily')
const intraday = computed(() => frame.value === 'intraday')
const report = ref<IntradayChart>()
const loading = ref(false)
const issue = ref('')
const retry = ref(0)
const showEMA = ref(true)
const showEMA50 = ref(false)
const showSMA200 = ref(false)
const showVWAP = ref(true)
const showVolume = ref(true)
const showDailyVolume = ref(false)
const showMACD = ref(true)
const hasVWAP = computed(() => candles.value.some((b) => b.VWAP != null))
const hasVolume = computed(() => candles.value.some((b) => b.Volume != null))
watch(
  () => [props.symbol, props.day, frame.value] as const,
  () => {
    report.value = undefined
    issue.value = ''
  },
)
watch(
  () =>
    [
      props.symbol,
      props.day,
      props.revision,
      frame.value,
      retry.value,
    ] as const,
  ([symbol, day], _, onCleanup) => {
    if (!intraday.value) return
    let active = true
    let timer: ReturnType<typeof setTimeout>
    const query = new URLSearchParams({ symbol })
    if (day) query.set('day', String(day))
    onCleanup(() => {
      active = false
      clearTimeout(timer)
    })
    async function fetchChart() {
      loading.value = true
      try {
        const data = await request<IntradayChart>('intraday?' + query)
        if (!active) return
        report.value = data
        issue.value = ''
      } catch (error) {
        if (!active) return
        if ((error as { status?: number }).status === 401) {
          emit('expired')
          return
        }
        issue.value = '15 分钟行情读取失败'
      } finally {
        if (active) loading.value = false
      }
      if (active && (!day || report.value?.Updating || issue.value))
        timer = setTimeout(fetchChart, report.value?.Updating ? 6000 : 60000)
    }
    void fetchChart()
  },
)

const el = ref<HTMLElement>()
let chart: IChartApi, series: ISeriesApi<'Candlestick'>
let emaLine: ISeriesApi<'Line'>, vwapLine: ISeriesApi<'Line'>
let ema50Line: ISeriesApi<'Line'>, sma200Line: ISeriesApi<'Line'>
let markers: ReturnType<typeof createSeriesMarkers<Time>>
let volume: ISeriesApi<'Histogram'> | undefined
let macd:
  | {
      histogram: ISeriesApi<'Histogram'>
      dif: ISeriesApi<'Line'>
      dea: ISeriesApi<'Line'>
    }
  | undefined
const lineOptions = { priceLineVisible: false, lastValueVisible: false }
const candles = computed<ChartBar[]>(() =>
  intraday.value ? (report.value?.Bars ?? []) : props.bars,
)
const zones = computed(() =>
  intraday.value ? (report.value?.Zones ?? []) : (props.zones ?? []),
)
const candlesByTime = computed(
  () => new Map(candles.value.map((b) => [b.Time, b])),
)
const byTime = computed(
  () =>
    new Map(
      (intraday.value
        ? (report.value?.Points ?? [])
        : (props.points ?? [])
      ).map((p) => [p.Day, p]),
    ),
)
const indicators = computed(() =>
  candles.value.flatMap((b) => {
    const p = byTime.value.get(b.Time)
    if (p?.DIF == null || p.DEA == null || p.Histogram == null) return []
    return [
      {
        time: b.Time as UTCTimestamp,
        dif: p.DIF,
        dea: p.DEA,
        histogram: p.Histogram,
      },
    ]
  }),
)
const signalStyle = {
  touch15: { shape: 'circle', position: 'belowBar', color: '#9a6a16' },
  reclaim: { shape: 'arrowUp', position: 'belowBar', color: '#18715c' },
  breakout: { shape: 'arrowUp', position: 'aboveBar', color: '#355db2' },
} as const
const signals = computed(() =>
  intraday.value ? (report.value?.Signals ?? []) : [],
)
const plottedMarkers = computed(() => {
  const result: SeriesMarker<Time>[] = []
  const shown = new Set<string>()
  for (const s of signals.value) {
    const style = signalStyle[s.Kind as keyof typeof signalStyle]
    const key = s.End + ':' + s.Kind
    if (!style || shown.has(key) || !candlesByTime.value.has(s.End)) continue
    shown.add(key)
    result.push({ time: s.End as UTCTimestamp, size: 0.8, ...style })
  }
  return result
})
const hovered = ref<number>()
const readTime = computed(() => hovered.value ?? candles.value.at(-1)?.Time)
const candle = computed(() => candlesByTime.value.get(readTime.value ?? 0))
const indicator = computed(() => byTime.value.get(readTime.value ?? 0))
const hoveredSignals = computed(() =>
  signals.value.filter((s) => s.End === readTime.value),
)
const formatVolume = new Intl.NumberFormat('zh-CN', {
  notation: 'compact',
  maximumFractionDigits: 2,
})
const hasEMA = computed(() =>
  candles.value.some((b) => byTime.value.get(b.Time)?.EMA20 != null),
)
const hasEMA50 = computed(() =>
  candles.value.some((b) => byTime.value.get(b.Time)?.EMA50 != null),
)
const hasSMA200 = computed(() =>
  candles.value.some((b) => byTime.value.get(b.Time)?.SMA200 != null),
)
const dailyWarmupVisible = computed(() => {
  if (intraday.value) return false
  const firstCandle = candles.value[0]
  const first = firstCandle && byTime.value.get(firstCandle.Time)
  return (
    !!first &&
    ((showEMA.value && first.EMA20 == null) ||
      (showEMA50.value && first.EMA50 == null) ||
      (showSMA200.value && first.SMA200 == null) ||
      (showMACD.value && first.Histogram == null))
  )
})
const showMACDPane = computed(
  () => showMACD.value && indicators.value.length > 0,
)
const showVolumePane = computed(
  () =>
    hasVolume.value &&
    (intraday.value ? showVolume.value : showDailyVolume.value),
)
let fittedKey = ''
function renderStudies() {
  const studyData = (on: boolean, field: 'EMA20' | 'EMA50' | 'SMA200') =>
    on
      ? candles.value.map((b) => ({
          time: b.Time as UTCTimestamp,
          value: byTime.value.get(b.Time)?.[field] ?? undefined,
        }))
      : []
  emaLine.setData(studyData(showEMA.value, 'EMA20'))
  ema50Line.setData(studyData(!intraday.value && showEMA50.value, 'EMA50'))
  sma200Line.setData(studyData(!intraday.value && showSMA200.value, 'SMA200'))
  vwapLine.setData(
    intraday.value && showVWAP.value
      ? candles.value.map((b) => ({
          time: b.Time as UTCTimestamp,
          value: b.VWAP ?? undefined,
        }))
      : [],
  )

  if (!showMACDPane.value && macd) {
    chart.removeSeries(macd.histogram)
    chart.removeSeries(macd.dif)
    chart.removeSeries(macd.dea)
    macd = undefined
  }
  if (!showVolumePane.value && volume) {
    chart.removeSeries(volume)
    volume = undefined
  }
  if (showVolumePane.value && !volume) {
    volume = chart.addSeries(
      HistogramSeries,
      { ...lineOptions, priceFormat: { type: 'volume' } },
      chart.panes().length,
    )
  }
  if (showMACDPane.value && !macd) {
    const pane = chart.panes().length
    macd = {
      histogram: chart.addSeries(HistogramSeries, lineOptions, pane),
      dif: chart.addSeries(
        LineSeries,
        { ...lineOptions, color: '#18715c', lineWidth: 2 },
        pane,
      ),
      dea: chart.addSeries(
        LineSeries,
        { ...lineOptions, color: '#a3681e', lineWidth: 2 },
        pane,
      ),
    }
  }
  if (volume) {
    const pane = volume.getPane()
    if (pane.paneIndex() !== 1) pane.moveTo(1)
    pane.setStretchFactor(2)
    volume.setData(
      candles.value.flatMap((b) =>
        b.Volume == null
          ? []
          : [
              {
                time: b.Time as UTCTimestamp,
                value: b.Volume,
                color: b.Close >= b.Open ? '#8ab9aa' : '#d49b90',
              },
            ],
      ),
    )
  }
  if (macd) {
    macd.histogram.getPane().setStretchFactor(2.6)
    macd.histogram.setData(
      indicators.value.map((p) => ({
        time: p.time,
        value: p.histogram,
        color: p.histogram >= 0 ? '#87bba7' : '#db9d90',
      })),
    )
    macd.dif.setData(
      indicators.value.map((p) => ({ time: p.time, value: p.dif })),
    )
    macd.dea.setData(
      indicators.value.map((p) => ({ time: p.time, value: p.dea })),
    )
  }
  chart.panes()[0].setStretchFactor(7)
}

function render() {
  if (!chart) return
  chart.timeScale().applyOptions({ timeVisible: intraday.value })
  series.setData(
    candles.value.map((b) => ({
      time: b.Time as UTCTimestamp,
      open: b.Open,
      high: b.High,
      low: b.Low,
      close: b.Close,
    })),
  )
  markers.setMarkers(plottedMarkers.value)
  renderStudies()
  const key = [
    props.symbol,
    frame.value,
    props.day,
    intraday.value ? report.value?.Day : '',
  ].join('/')
  if (candles.value.length && fittedKey !== key) {
    chart.timeScale().fitContent()
    fittedKey = key
    hovered.value = undefined
  }
}
onMounted(() => {
  if (!el.value) return
  chart = createChart(el.value, {
    autoSize: true,
    layout: {
      background: { type: ColorType.Solid, color: '#fff' },
      textColor: '#576863',
      fontFamily: 'Arial, sans-serif',
      attributionLogo: true,
      panes: { separatorColor: '#d6e0db', enableResize: false },
    },
    grid: { vertLines: { color: '#f0f3f1' }, horzLines: { color: '#edf1ef' } },
    rightPriceScale: {
      borderVisible: false,
      scaleMargins: { top: 0.15, bottom: 0.15 },
    },
    timeScale: {
      timeVisible: false,
      secondsVisible: false,
      lockVisibleTimeRangeOnResize: true,
      borderColor: '#dee6e1',
      tickMarkFormatter: (time: Time, kind: TickMarkType) =>
        intraday.value && typeof time === 'number'
          ? kind === TickMarkType.Time
            ? asET(time).slice(-5)
            : asET(time).slice(5, 10)
          : null,
    },
    localization: {
      dateFormat: 'yyyy-MM-dd',
      timeFormatter: (time: Time) =>
        typeof time === 'number'
          ? intraday.value
            ? asET(time) + ' ET'
            : sessionDate(time)
          : String(time),
    },
    crosshair: { mode: CrosshairMode.Normal },
    handleScroll: { vertTouchDrag: false },
  })
  series = chart.addSeries(CandlestickSeries, {
    upColor: '#15735a',
    downColor: '#c46654',
    wickUpColor: '#15735a',
    wickDownColor: '#c46654',
    borderVisible: false,
    priceLineVisible: false,
  })
  emaLine = chart.addSeries(LineSeries, {
    ...lineOptions,
    color: '#7756a8',
    lineWidth: 2,
  })
  vwapLine = chart.addSeries(LineSeries, {
    ...lineOptions,
    color: '#2569a4',
    lineWidth: 2,
  })
  ema50Line = chart.addSeries(LineSeries, {
    ...lineOptions,
    color: '#b86b2c',
    lineWidth: 2,
  })
  sma200Line = chart.addSeries(LineSeries, {
    ...lineOptions,
    color: '#8f3d64',
    lineWidth: 2,
  })
  markers = createSeriesMarkers(series)
  function visibleBands() {
    return zones.value.flatMap((z) => {
      const top = series.priceToCoordinate(z.High),
        bottom = series.priceToCoordinate(z.Low)
      if (top === null || bottom === null) return []
      return [
        {
          top,
          bottom,
          label:
            zoneRange(z) + (z.Strength === '未标注' ? '' : ' · ' + z.Strength),
        },
      ]
    })
  }
  const bands: IPrimitivePaneRenderer = {
    draw(target) {
      target.useMediaCoordinateSpace(({ context: ctx, mediaSize }) => {
        for (const { top, bottom } of visibleBands()) {
          ctx.fillStyle = 'rgba(209, 162, 72, .14)'
          ctx.fillRect(0, top, mediaSize.width, Math.max(1, bottom - top))
          ctx.fillStyle = '#b78b43'
          ctx.fillRect(0, top, mediaSize.width, 1)
          ctx.fillRect(0, bottom, mediaSize.width, 1)
        }
      })
    },
  }
  const labels: IPrimitivePaneRenderer = {
    draw(target) {
      target.useMediaCoordinateSpace(({ context: ctx, mediaSize }) => {
        ctx.font = '600 11px system-ui, sans-serif'
        ctx.textBaseline = 'middle'
        let last = -16
        for (const { top, bottom, label } of visibleBands().sort(
          (a, b) => a.top - b.top,
        )) {
          if (bottom < 0 || top > mediaSize.height) continue
          const middle =
            (Math.max(0, top) + Math.min(mediaSize.height, bottom)) / 2
          const y = Math.max(last + 16, middle, 8)
          if (y > mediaSize.height - 8) continue
          ctx.fillStyle = '#f5deb0'
          ctx.fillRect(5, y - 8, ctx.measureText(label).width + 10, 16)
          ctx.fillStyle = '#5d431b'
          ctx.fillText(label, 10, y)
          last = y
        }
      })
    },
  }
  const views = [
    { zOrder: () => 'bottom' as const, renderer: () => bands },
    { zOrder: () => 'top' as const, renderer: () => labels },
  ]
  series.attachPrimitive({
    paneViews: () => views,
    autoscaleInfo: () => {
      if (intraday.value || !zones.value.length) return null
      return {
        priceRange: {
          minValue: Math.min(...zones.value.map((z) => z.Low)),
          maxValue: Math.max(...zones.value.map((z) => z.High)),
        },
      }
    },
  })
  chart.subscribeCrosshairMove(({ time }) => {
    hovered.value = typeof time === 'number' ? time : undefined
  })
  render()
})
watch(
  () => [
    props.symbol,
    props.day,
    frame.value,
    candles.value,
    byTime.value,
    zones.value,
    plottedMarkers.value,
    showEMA.value,
    showEMA50.value,
    showSMA200.value,
    showVWAP.value,
    showVolume.value,
    showDailyVolume.value,
    showMACD.value,
  ],
  render,
  { flush: 'post' },
)
onBeforeUnmount(() => {
  chart?.remove()
})
</script>
<template>
  <figure class="market-figure">
    <div class="chart-toolbar">
      <div class="chart-frames" role="group" aria-label="K 线周期">
        <button
          type="button"
          :aria-pressed="!intraday"
          @click="frame = 'daily'"
        >
          日 K
        </button>
        <button
          type="button"
          :aria-pressed="intraday"
          @click="frame = 'intraday'"
        >
          15 分钟
        </button>
      </div>
      <div class="chart-studies" role="group" aria-label="图表指标">
        <label class="ema"
          ><input
            type="checkbox"
            v-model="showEMA"
            :disabled="!hasEMA"
          />EMA20</label
        >
        <label v-if="intraday" class="vwap"
          ><input
            type="checkbox"
            v-model="showVWAP"
            :disabled="!hasVWAP"
          />VWAP</label
        >
        <label v-if="!intraday"
          ><input
            type="checkbox"
            v-model="showEMA50"
            :disabled="!hasEMA50"
          />EMA50</label
        >
        <label v-if="!intraday"
          ><input
            type="checkbox"
            v-model="showSMA200"
            :disabled="!hasSMA200"
          />SMA200</label
        >
        <label v-if="intraday"
          ><input
            type="checkbox"
            v-model="showVolume"
            :disabled="!hasVolume"
          />成交量</label
        >
        <label v-else
          ><input
            type="checkbox"
            v-model="showDailyVolume"
            :disabled="!hasVolume"
          />日线成交量</label
        >
        <label
          ><input
            type="checkbox"
            v-model="showMACD"
            :disabled="!indicators.length"
          />MACD</label
        >
      </div>
    </div>
    <p v-if="intraday" class="chart-note">
      新浪美股 · 常规时段已收盘 K 线
      <span v-if="report?.Day" class="chart-date">
        · {{ sessionDate(report.Day) }} 美东</span
      >
      <template v-if="report?.VolumeSymbol && report.VolumeSymbol !== symbol">
        · {{ report.VolumeSymbol }} 成交量代理 · 指数无同价轴 VWAP
      </template>
      <template v-else-if="candles.length && !hasVWAP">
        · VWAP 数据不足</template
      >
    </p>
    <p v-else class="chart-note">
      腾讯证券 · 未复权
      <template v-if="day"> · 截至 {{ sessionDate(day) }}</template>
      <template v-if="cached"> · 本地缓存</template>
      <template v-if="zones.length"> · 观察区间</template>
      <template v-if="dailyWarmupVisible">
        · 指标从历史样本足够的日期开始</template
      >
    </p>
    <p v-if="intraday && issue" class="chart-note" role="status">
      {{ issue }} <button type="button" @click="retry++">重试</button>
    </p>
    <p
      v-if="!candles.length && !issue"
      class="chart-note chart-empty"
      role="status"
    >
      {{
        intraday
          ? loading || report?.Updating
            ? '正在读取 15 分钟行情…'
            : '这个交易日暂无已收盘的 15 分钟行情。'
          : '日线暂不可用。'
      }}
    </p>
    <div v-if="candle" class="chart-readout">
      <span>{{
        intraday ? asET(candle.Time) + ' ET' : sessionDate(candle.Time)
      }}</span>
      <span
        >收盘 <b>{{ price(candle.Close) }}</b></span
      >
      <span v-if="showEMA && hasEMA" class="ema"
        >EMA20 <b>{{ indicator?.EMA20?.toFixed(2) ?? '—' }}</b></span
      >
      <span v-if="intraday && showVWAP && hasVWAP" class="vwap"
        >VWAP <b>{{ candle.VWAP?.toFixed(2) ?? '—' }}</b></span
      >
      <span v-if="!intraday && showEMA50 && hasEMA50" class="ema50"
        >EMA50 <b>{{ indicator?.EMA50?.toFixed(2) ?? '—' }}</b></span
      >
      <span v-if="!intraday && showSMA200 && hasSMA200" class="sma200"
        >SMA200 <b>{{ indicator?.SMA200?.toFixed(2) ?? '—' }}</b></span
      >
      <span v-if="showVolumePane"
        >成交量
        <b>{{
          candle.Volume == null ? '—' : formatVolume.format(candle.Volume)
        }}</b></span
      >
      <template v-if="showMACDPane">
        <span class="dif"
          >DIF <b>{{ indicator?.DIF?.toFixed(2) ?? '—' }}</b></span
        >
        <span class="dea"
          >DEA <b>{{ indicator?.DEA?.toFixed(2) ?? '—' }}</b></span
        >
        <span
          >MACD 柱 <b>{{ indicator?.Histogram?.toFixed(2) ?? '—' }}</b></span
        >
      </template>
    </div>
    <div
      ref="el"
      v-show="candles.length"
      class="chart"
      :class="{
        'with-macd': showMACDPane || showVolumePane,
        'with-volume': showMACDPane && showVolumePane,
      }"
      role="img"
      :aria-label="symbol + (intraday ? ' 15 分钟 K 线与区间打点' : ' 日 K 线')"
    />
    <div v-if="intraday && signals.length" class="chart-note chart-signals">
      <span class="signal-touch">● 触及区间</span>
      <span class="signal-reclaim">↑ 支撑收复</span>
      <span class="signal-breakout">↑ 压力突破</span>
      <details>
        <summary>查看 {{ signals.length }} 条区间信号</summary>
        <ul>
          <li v-for="(s, i) in signals" :key="i">
            {{ asET(s.End).slice(-5) }} ET · {{ zoneEventLabel[s.Kind] }} ·
            {{ zoneRange(s.Zone) }}
          </li>
        </ul>
      </details>
      <p v-if="hoveredSignals.length">
        {{
          hoveredSignals
            .map((s) => zoneEventLabel[s.Kind] + ' ' + zoneRange(s.Zone))
            .join(' · ')
        }}
      </p>
    </div>
  </figure>
</template>
<style scoped>
.market-figure {
  margin: 0;
  min-width: 0;
}
.chart-toolbar,
.chart-frames,
.chart-studies {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 12px;
}
.chart-toolbar {
  justify-content: space-between;
  padding: 10px 16px 5px;
  border-top: 1px solid var(--line);
}
.chart-frames {
  gap: 4px;
}
.chart-frames button {
  padding: 5px 10px;
  font-size: 0.8rem;
}
.chart-frames button[aria-pressed='true'] {
  background: #e9f4ed;
  border-color: #9fc7b1;
  color: #15583f;
  font-weight: 600;
}
.chart-studies label {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 0;
  cursor: pointer;
  font-size: 0.77rem;
  white-space: nowrap;
}
.chart-studies input {
  width: auto;
  margin: 0;
  accent-color: #18715c;
}
.chart-note {
  padding: 4px 16px;
  color: var(--muted);
  font-size: 0.77rem;
}
.chart-empty {
  padding-block: 24px;
}
.chart-date {
  white-space: nowrap;
}
.chart-signals span {
  margin-right: 12px;
}
.chart-signals summary {
  cursor: pointer;
  margin-top: 3px;
}
.chart-signals ul {
  padding-left: 1.2em;
}
.chart-signals li {
  margin: 3px 0;
}
.signal-touch {
  color: #79520d;
}
.signal-reclaim {
  color: #18715c;
}
.signal-breakout {
  color: #355db2;
}
.chart.with-macd {
  height: clamp(370px, 43vw, 510px);
}
.chart.with-volume {
  height: clamp(430px, 50vw, 590px);
}
.chart-readout {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 3px 13px;
  padding: 2px 16px 7px;
  color: var(--muted);
  font-size: 0.77rem;
  font-variant-numeric: tabular-nums;
}
.chart-readout span {
  white-space: nowrap;
}
.chart-readout b {
  font-weight: 600;
}
.dif::before,
.dea::before,
.chart-readout .ema::before,
.chart-readout .ema50::before,
.chart-readout .sma200::before,
.chart-readout .vwap::before {
  content: '';
  display: inline-block;
  width: 12px;
  margin: 0 4px 3px 0;
  border-top: 2px solid #18715c;
}
.dea::before {
  border-color: #a3681e;
}
.chart-readout .ema::before {
  border-color: #7756a8;
}
.chart-readout .ema50::before {
  border-color: #b86b2c;
}
.chart-readout .sma200::before {
  border-color: #8f3d64;
}
.chart-readout .vwap::before {
  border-color: #2569a4;
}
@media (max-width: 720px) {
  .chart.with-macd {
    height: 355px;
  }
  .chart.with-volume {
    height: 420px;
  }
  .chart-toolbar,
  .chart-note {
    padding-inline: 10px;
  }
  .chart-frames button {
    min-height: 36px;
  }
  .chart-readout {
    padding-inline: 10px;
    gap: 2px 10px;
  }
}
</style>
