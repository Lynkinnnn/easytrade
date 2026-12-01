<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, watch } from 'vue'
import {
  createChart,
  type IPrimitivePaneRenderer,
  CandlestickSeries,
  ColorType,
  type IChartApi,
  type ISeriesApi,
  type UTCTimestamp,
} from 'lightweight-charts'
import { type Bar, type PriceZone, zoneRange } from './model'
const props = defineProps<{
  zones?: PriceZone[]
  bars: Bar[]
  symbol: string
}>()
const el = ref<HTMLElement>()
let chart: IChartApi, series: ISeriesApi<'Candlestick'>, ro: ResizeObserver
let fitted = false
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
    layout: {
      background: { type: ColorType.Solid, color: '#fff' },
      textColor: '#576863',
      fontFamily: 'Arial, sans-serif',
      attributionLogo: true,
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
  ro = new ResizeObserver(() => {
    if (el.value) {
      chart.resize(el.value.clientWidth, el.value.clientHeight)
      chart.timeScale().fitContent()
    }
  })
  ro.observe(el.value)
  render()
})
watch(() => [props.bars, props.zones], render)
onBeforeUnmount(() => {
  ro?.disconnect()
  chart?.remove()
})
</script>
<template>
  <div
    ref="el"
    class="chart"
    role="img"
    :aria-label="symbol + ' 腾讯证券历史日 K 线'"
  ></div>
</template>
