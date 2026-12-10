<script setup lang="ts">
import { computed } from 'vue'
import {
  biasLabel,
  price,
  sessionDate,
  zonePosition,
  zoneRange,
  trendLabel,
  type IndicatorPoint,
  type PriceZone,
} from './model'
import { diffPP } from './decision'

const props = defineProps<{
  points?: IndicatorPoint[]
  error: boolean
  through: number
  zones: PriceZone[]
  quote: number
  review?: boolean
}>()
const emit = defineEmits<{ retry: [] }>()
const last = computed(() => props.points?.at(-1))
const nearest = computed(() => {
  const distance = (z: PriceZone) =>
    Math.max(z.Low - props.quote, props.quote - z.High, 0)
  return props.zones.reduce<PriceZone | undefined>(
    (best, z) => (!best || distance(z) < distance(best) ? z : best),
    undefined,
  )
})
const emaZone = computed(() => {
  const ema = last.value?.EMA20
  return ema == null
    ? undefined
    : props.zones.find((z) => z.Low <= ema && ema <= z.High)
})
const reading = computed(() => {
  const z = nearest.value,
    bias = last.value?.Bias
  if (!z || !bias || bias === 'pending') return ''
  if (props.quote > z.High)
    return bias === 'bear'
      ? '动量偏弱，留意回落至上沿 ' + price(z.High) + ' 后能否守住。'
      : '观察回踩上沿 ' + price(z.High) + ' 时能否获得支撑。'
  if (props.quote < z.Low)
    return bias === 'bull'
      ? '动量偏强，观察反弹能否收复下沿 ' + price(z.Low) + '。'
      : '观察反弹至下沿 ' + price(z.Low) + ' 时是否受阻。'
  if (bias === 'bull')
    return '区内动量偏强，关注收盘能否站上 ' + price(z.High) + '。'
  if (bias === 'bear')
    return '区内动量偏弱，关注收盘是否跌破 ' + price(z.Low) + '。'
  return '价格仍在区内，等待收盘穿越上沿或下沿。'
})
const number = (v: number | null | undefined) =>
  v == null ? '—' : v.toFixed(2)
const atrState = computed(() => {
  const rank = last.value?.ATRPercentile
  if (rank == null) return '样本不足'
  const status = rank <= 25 ? '波动挤压' : rank >= 75 ? '波动偏高' : '波动居中'
  return status + ' · 第 ' + rank.toFixed(0) + ' 分位'
})
</script>
<template>
  <section class="momentum" aria-label="关键区间与日线动量" id="momentum">
    <header>
      <h2>区间与日线动量</h2>
      <small v-if="through">指标截至 {{ sessionDate(through) }} 收盘</small>
    </header>
    <template v-if="last">
      <p class="judgment">
        <strong
          :class="{ up: last.Bias === 'bull', down: last.Bias === 'bear' }"
          >{{ biasLabel[last.Bias] }}</strong
        ><span v-if="last.Cross">
          · 当日 MACD {{ last.Cross === 'up' ? '金叉' : '死叉' }}</span
        >
      </p>
      <p v-if="nearest" class="reading">
        {{ review ? '复盘日收盘' : '最近报价'
        }}{{ zonePosition(nearest, quote) }}，最近区间为
        <b>{{ zoneRange(nearest) }}</b
        >。{{ reading }}
      </p>
      <p v-if="last.Bias === 'pending'" class="reading">
        当前有 {{ points?.length }} 根已收盘日线，完整判断需要 34 根。
      </p>
      <dl>
        <div>
          <dt>大趋势</dt>
          <dd>{{ last.Trend ? trendLabel[last.Trend] : '样本不足' }}</dd>
        </div>
        <div>
          <dt>波动率状态</dt>
          <dd>{{ atrState }}</dd>
        </div>
        <div>
          <dt>MACD 柱</dt>
          <dd>{{ number(last.Histogram) }}</dd>
        </div>
        <div>
          <dt>RSI 14</dt>
          <dd>
            {{ number(last.RSI) }}
            <small
              v-if="last.RSI != null && (last.RSI >= 70 || last.RSI <= 30)"
              >{{ last.RSI >= 70 ? '超买' : '超卖' }}</small
            >
          </dd>
        </div>
        <div>
          <dt>EMA 20</dt>
          <dd>{{ number(last.EMA20) }}</dd>
        </div>
        <div>
          <dt>EMA50 / SMA50</dt>
          <dd>{{ number(last.EMA50) }} / {{ number(last.SMA50) }}</dd>
        </div>
        <div>
          <dt>SMA200</dt>
          <dd>{{ number(last.SMA200) }}</dd>
        </div>
        <div>
          <dt>20 日均量比</dt>
          <dd>{{ last.RVOL20 == null ? '—' : number(last.RVOL20) + '×' }}</dd>
        </div>
        <div>
          <dt>ATR14</dt>
          <dd>{{ number(last.ATR14) }}</dd>
        </div>
      </dl>
      <p v-for="r in last.Relative" :key="r.Benchmark" class="reading">
        相对 {{ r.Benchmark }} · 5 日 {{ diffPP(r.RS5) }} · 20 日
        {{ diffPP(r.RS20) }}
      </p>
      <p v-if="emaZone" class="reading">
        20 日指数均线落在 {{ zoneRange(emaZone) }} 区间内。
      </p>
      <details>
        <summary>判断规则与计算口径</summary>
        <p>
          MACD 使用 12、26、9 周期，柱值取 DIF 减 DEA。柱值为正且 RSI 高于 50
          时标为偏强，柱值为负且 RSI 低于 50 时标为偏弱。RSI 按 Wilder 14
          日平滑计算。EMA 20
          用于比较均线与区间是否重合。各项使用腾讯未复权日线，历史窗口从首个完整周期均值起算。
        </p>
        <p>
          收盘价、EMA20、SMA50、SMA200
          依次由高到低为多头排列，依次由低到高为空头排列。均量比用本日成交量除以前
          20 日均量。ATR14 按 Wilder 平滑，将 ATR 除以收盘价，再与前 60
          个交易日比较。第 25
          分位及以下标为波动挤压。相对强弱比较同起止日期的累计涨跌幅。
        </p>
      </details>
    </template>
    <p v-else-if="error" role="status">
      指标暂时无法读取。 <button @click="emit('retry')">重试</button>
    </p>
    <p v-else role="status">
      {{ through ? '正在读取已收盘指标…' : '尚无可用于判断的前序收盘数据。' }}
    </p>
  </section>
</template>
<style scoped>
.momentum {
  margin: 12px 16px;
  padding: 14px;
  border: 1px solid var(--line);
  border-radius: 8px;
}
header,
dl {
  display: flex;
  gap: 5px 16px;
  flex-wrap: wrap;
  align-items: baseline;
}
header {
  justify-content: space-between;
}
small,
dt,
details {
  color: var(--muted);
  font-size: 0.78rem;
}
.judgment {
  margin: 12px 0 4px;
  font-size: 0.97rem;
}
.reading,
details p {
  font-size: 0.85rem;
  line-height: 1.65;
}
dl {
  margin: 12px 0;
  padding: 9px 12px;
  gap: 10px 26px;
  background: #f4f7f3;
  border-radius: 5px;
}
dd {
  font-weight: 650;
  margin-top: 2px;
}
summary {
  cursor: pointer;
}
details {
  margin-top: 9px;
}
details p {
  padding-top: 6px;
}
@media (max-width: 720px) {
  .momentum {
    margin: 10px;
    padding: 10px;
  }
}
</style>
