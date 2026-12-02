<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import {
  createChart,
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
  price,
  sessionDate,
  zoneRange,
} from './model'
const props = defineProps<{
  zones?: PriceZone[]
  bars: Bar[]
  symbol: string
  points?: IndicatorPoint[]
}>()
const el = ref<HTMLElement>()
let chart: IChartApi, series: ISeriesApi<'Candlestick'>
let macd:
  | {
      histogram: ISeriesApi<'Histogram'>
      dif: ISeriesApi<'Line'>
      dea: ISeriesApi<'Line'>
    }
  | undefined
const candlesByDay = computed(() => new Map(props.bars.map((b) => [b.Time, b])))
const indicators = computed(() =>
  (props.points ?? []).flatMap((p) => {
    if (
      !candlesByDay.value.has(p.Day) ||
      p.DIF == null ||
      p.DEA == null ||
      p.Histogram == null
    )
      return []
    return [
      {
        time: p.Day as UTCTimestamp,
        dif: p.DIF,
        dea: p.DEA,
        histogram: p.Histogram,
      },
    ]
  }),
)
const hoveredDay = ref<number>()
const readoutDay = computed(
  () =>
    hoveredDay.value ??
    indicators.value.at(-1)?.time ??
    props.bars.at(-1)?.Time,
)
const candle = computed(() => candlesByDay.value.get(readoutDay.value ?? 0))
const indicator = computed(() =>
  indicators.value.find((p) => p.time === readoutDay.value),
)
let fitted = false
function renderMacd() {
  if (!chart) return
  const rows = indicators.value
  if (!rows.length) {
    if (macd) {
      chart.removeSeries(macd.histogram)
      chart.removeSeries(macd.dif)
      chart.removeSeries(macd.dea)
      macd = undefined
    }
    return
  }
  if (!macd) {
    const options = { priceLineVisible: false, lastValueVisible: false }
    macd = {
      histogram: chart.addSeries(HistogramSeries, options, 1),
      dif: chart.addSeries(
        LineSeries,
        { ...options, color: '#18715c', lineWidth: 2 },
        1,
      ),
      dea: chart.addSeries(
        LineSeries,
        { ...options, color: '#a3681e', lineWidth: 2 },
        1,
      ),
    }
    chart.panes()[0].setStretchFactor(7)
    chart.panes()[1].setStretchFactor(3)
  }
  macd.histogram.setData(
    rows.map((p) => ({
      time: p.time,
      value: p.histogram,
      color: p.histogram >= 0 ? '#87bba7' : '#db9d90',
    })),
  )
  macd.dif.setData(rows.map((p) => ({ time: p.time, value: p.dif })))
  macd.dea.setData(rows.map((p) => ({ time: p.time, value: p.dea })))
}
function render() {
  if (!chart || !el.value) return
  series.setData(
    props.bars.map((b) => ({
      time: b.Time as UTCTimestamp,
      open: b.Open,
      high: b.High,
      low: b.Low,
      close: b.Close,
    })),
  )
  if (!fitted) {
    chart.timeScale().fitContent()
    fitted = props.bars.length > 0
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
      borderColor: '#dee6e1',
    },
    localization: { dateFormat: 'yyyy-MM-dd' },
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
  function visibleBands() {
    return (props.zones ?? []).flatMap((z) => {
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
      target.useMediaCoordinateSpace(({ context: ctx }) => {
        ctx.font = '600 11px system-ui, sans-serif'
        ctx.textBaseline = 'middle'
        let last = -16
        for (const { top, bottom, label } of visibleBands().sort(
          (a, b) => a.top - b.top,
        )) {
          const y = Math.max(last + 16, (top + bottom) / 2)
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
      const zones = props.zones ?? []
      if (!zones.length) return null
      return {
        priceRange: {
          minValue: Math.min(...zones.map((z) => z.Low)),
          maxValue: Math.max(...zones.map((z) => z.High)),
        },
      }
    },
  })
  chart.subscribeCrosshairMove(({ time }) => {
    hoveredDay.value = typeof time === 'number' ? time : undefined
  })
  render()
  renderMacd()
})
watch(() => [props.bars, props.zones], render)
watch(indicators, renderMacd)
onBeforeUnmount(() => {
  chart?.remove()
})
</script>
<template>
  <figure class="market-figure">
    <figcaption v-if="candle" class="chart-readout">
      <span>{{ sessionDate(candle.Time) }}</span>
      <span
        >K 线价 <b>{{ price(candle.Close) }}</b></span
      >
      <template v-if="indicators.length">
        <span class="dif"
          >DIF <b>{{ indicator?.dif.toFixed(2) ?? '—' }}</b></span
        >
        <span class="dea"
          >DEA <b>{{ indicator?.dea.toFixed(2) ?? '—' }}</b></span
        >
        <span
          >MACD 柱 <b>{{ indicator?.histogram.toFixed(2) ?? '—' }}</b></span
        >
      </template>
      <span v-else-if="points">MACD 样本不足</span>
    </figcaption>
    <div
      ref="el"
      class="chart"
      :class="{ 'with-macd': indicators.length }"
      role="img"
      :aria-label="
        symbol +
        (indicators.length
          ? ' 日 K 线与 MACD，共用日期轴'
          : ' 腾讯证券历史日 K 线')
      "
    ></div>
  </figure>
</template>
<style scoped>
.market-figure {
  margin: 0;
  min-width: 0;
}
.chart.with-macd {
  height: clamp(370px, 43vw, 510px);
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
.dea::before {
  content: '';
  display: inline-block;
  width: 12px;
  margin: 0 4px 3px 0;
  border-top: 2px solid #18715c;
}
.dea::before {
  border-color: #a3681e;
}
@media (max-width: 720px) {
  .chart.with-macd {
    height: 355px;
  }
  .chart-readout {
    padding-inline: 10px;
    gap: 2px 10px;
  }
}
</style>
