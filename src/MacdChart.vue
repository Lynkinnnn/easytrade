<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  createChart,
  HistogramSeries,
  LineSeries,
  type IChartApi,
  type UTCTimestamp,
} from 'lightweight-charts'
import type { IndicatorPoint } from './model'

const props = defineProps<{ points: IndicatorPoint[] }>()
const el = ref<HTMLElement>()
let chart: IChartApi | undefined
let stop: (() => void) | undefined
onMounted(() => {
  if (!el.value) return
  const plot = createChart(el.value, {
    autoSize: true,
    layout: { textColor: '#56665e' },
    grid: { vertLines: { visible: false }, horzLines: { color: '#edf1ef' } },
    rightPriceScale: { borderVisible: false },
    timeScale: { borderVisible: false },
    localization: { dateFormat: 'yyyy-MM-dd' },
    handleScroll: { vertTouchDrag: false },
  })
  chart = plot
  const common = { priceLineVisible: false, lastValueVisible: false }
  const histogram = plot.addSeries(HistogramSeries, common)
  const fast = plot.addSeries(LineSeries, {
    ...common,
    color: '#18715c',
    lineWidth: 2,
  })
  const signal = plot.addSeries(LineSeries, {
    ...common,
    color: '#a3681e',
    lineWidth: 2,
  })
  stop = watch(
    () => props.points,
    (points) => {
      const ready = points.filter((p) => p.DEA !== null)
      fast.setData(
        ready.map((p) => ({ time: p.Day as UTCTimestamp, value: p.DIF! })),
      )
      signal.setData(
        ready.map((p) => ({ time: p.Day as UTCTimestamp, value: p.DEA! })),
      )
      histogram.setData(
        ready.map((p) => ({
          time: p.Day as UTCTimestamp,
          value: p.Histogram!,
          color: p.Histogram! >= 0 ? '#87bba7' : '#db9d90',
        })),
      )
      plot.timeScale().fitContent()
    },
    { immediate: true },
  )
})
onBeforeUnmount(() => {
  stop?.()
  chart?.remove()
})
</script>
<template>
  <div
    class="macd-chart"
    ref="el"
    role="img"
    aria-label="日线 MACD 快线、信号线和柱状图"
  ></div>
</template>
<style scoped>
.macd-chart {
  height: 150px;
  min-width: 0;
}
</style>
