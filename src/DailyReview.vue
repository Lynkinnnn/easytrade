<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import DecisionPanel from './DecisionPanel.vue'
import MarketChart from './MarketChart.vue'
import { useDailyIndicators } from './useDailyIndicators'
import ZoneList from './ZoneList.vue'
import MomentumPanel from './MomentumPanel.vue'
import PublicRecords from './PublicRecords.vue'
import {
  request,
  type PriceZone,
  price,
  sessionDate,
  type Bar,
  type ReferenceLevels,
} from './model'

const props = defineProps<{
  bars: Bar[]
  levels?: ReferenceLevels
  symbol: string
  cached: boolean
}>()

// BaseDay is the most recent complete bar accepted by the reference feed.

const sessions = computed(() =>
  props.bars.filter((b) => b.Time <= (props.levels?.BaseDay ?? 0)),
)
const chosen = ref<number>()
const index = computed(() => {
  const i = sessions.value.findIndex((b) => b.Time === chosen.value)
  return i >= 0 ? i : sessions.value.length - 1
})
const day = computed(() => sessions.value[index.value])
const emit = defineEmits<{ expired: [] }>()
const indicatorDay = computed(() => sessions.value[index.value - 1]?.Time ?? 0)
const { points, error: indicatorError, retry: retryIndicators } = useDailyIndicators(
  () => props.symbol, () => indicatorDay.value, () => emit('expired'),
)
const barsToDate = computed(() => sessions.value.slice(0, index.value + 1))
const zones = ref<PriceZone[]>(),
  issue = ref('')
watch(
  () => [props.symbol, day.value?.Time] as const,
  async ([symbol, time], _, onCleanup) => {
    let active = true
    onCleanup(() => {
      active = false
    })
    zones.value = undefined
    issue.value = ''
    if (!time) return
    try {
      const result = await request<PriceZone[]>(
        'zone-review?symbol=' + encodeURIComponent(symbol) + '&day=' + time,
      )
      if (active) zones.value = result
    } catch (e) {
      if (!active) return
      if ((e as { status?: number }).status === 401) emit('expired')
      else issue.value = '本日区间读取失败，请重新选择日期或刷新。'
    }
  },
  { immediate: true },
)
function step(offset: number) {
  const bar = sessions.value[index.value + offset]
  if (bar) chosen.value = bar.Time
}
</script>

<template>
  <div v-if="day" class="review">
    <div class="session-picker">
      <label
        >交易日
        <select
          aria-label="复盘交易日"
          :value="day.Time"
          @change="chosen = Number(($event.target as HTMLSelectElement).value)"
        >
          <option
            v-for="b in sessions.slice().reverse()"
            :key="b.Time"
            :value="b.Time"
          >
            {{ sessionDate(b.Time) }}
          </option>
        </select>
      </label>
      <button :disabled="index <= 0" @click="step(-1)">上一交易日</button>
      <button :disabled="index >= sessions.length - 1" @click="step(1)">
        下一交易日
      </button>
    </div>
    <div class="review-grid">
      <div class="review-plot">
        <div class="chartlabel">
          <span>截至 {{ sessionDate(day.Time) }} 的日 K 线</span
          ><span>未复权</span>
        </div>
        <MarketChart
          :key="day.Time"
          :symbol="symbol"
          :bars="barsToDate"
          :points="points"
          :zones="zones"
        />
        <p class="source">
          腾讯证券 · 已收盘日线<span v-if="cached"> · 本地缓存</span>
        </p>
      </div>
      <section class="review-outcome" aria-label="当日点位复核">
        <h3>当日区间复核</h3>
        <p class="source">
          {{ sessionDate(day.Time) }} · 收盘 {{ price(day.Close) }} · 当日
          {{ price(day.Low) }}–{{ price(day.High) }}
        </p>
        <ZoneList v-if="zones" :zones="zones" :quote="day.Close" :day="day" />
        <p v-else class="source" role="status">
          {{ issue || '正在读取当时的观察区间…' }}
        </p>
      </section>
    </div>
    <MomentumPanel
      :points="points"
      :error="indicatorError"
      :through="indicatorDay"
      :zones="zones ?? []"
      :quote="day.Close"
      review
      @retry="retryIndicators"
    />
    <DecisionPanel :symbol="symbol" :day="day.Time" @expired="emit('expired')" />
    <PublicRecords :symbol="symbol" :before="sessionDate(day.Time)" />
  </div>
  <p v-else class="empty">等待更多已收盘日线。</p>
</template>

<style scoped>
.session-picker,
.session-picker label {
  display: flex;
  align-items: center;
  gap: 8px;
}
.session-picker {
  flex-wrap: wrap;
  padding: 12px 16px;
}
.session-picker label,
.session-picker select {
  width: auto;
  margin: 0;
}
.session-picker button {
  font-size: 0.84rem;
}
.review-grid {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(245px, 1fr);
}
.review-plot {
  min-width: 0;
  padding-bottom: 10px;
}
.review-plot .source {
  padding: 8px 16px 0;
}
.review-outcome {
  border-left: 1px solid var(--line);
  padding: 10px 18px 16px;
}
.review-outcome h3 {
  font-size: 1rem;
}
.source {
  color: var(--muted);
  font-size: 0.8rem;
  line-height: 1.6;
}
.review-outcome .source {
  margin: 6px 0;
}
@media (max-width: 720px) {
  .review-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .review-outcome {
    border-left: 0;
    border-top: 1px solid var(--line);
  }
}
</style>
