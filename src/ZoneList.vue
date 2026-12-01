<script setup lang="ts">
import { computed } from 'vue'
import {
  sessionDate,
  zonePosition,
  zoneRange,
  type Bar,
  type PriceZone,
} from './model'
const props = defineProps<{ zones: PriceZone[]; quote: number; day?: Bar }>()
const source = computed(() => props.zones[0])
function distance(z: PriceZone) {
  const gap = Math.max(z.Low - props.quote, props.quote - z.High, 0)
  return gap && props.quote > 0
    ? '，距区间 ' + ((gap / props.quote) * 100).toFixed(2) + '%'
    : ''
}
</script>
<template>
  <div class="zone-list" v-if="source">
    <p class="basis" v-if="!source.Touches">
      {{ source.Source }} · {{ sessionDate(source.Basis) }} 收录<span
        v-if="source.ValidUntil"
      >
        · 有效至
        {{
          source.ValidUntil
        }}（美东，含当天）。到期后以新标注或日线测算接替。</span
      >
    </p>
    <p class="basis" v-else>
      技术测算 · 最近一次计算使用截至 {{ sessionDate(source.Basis) }} 的 40
      根已收盘日线。收到新收盘日线后重算。两次独立转折标为中，三次及以上标为强。
    </p>
    <ol>
      <li v-for="z in zones" :key="zoneRange(z)">
        <div class="zone-title">
          <strong>{{ zoneRange(z) }}</strong
          ><span>{{ z.Role }}</span
          ><b>{{ z.Strength === '未标注' ? '强度未标注' : z.Strength }}</b>
        </div>
        <p>{{ z.Note }}</p>
        <small v-if="day"
          >{{
            day.Low <= z.High && day.High >= z.Low
              ? '当日价格范围与区间重叠'
              : '当日价格范围在区间之外'
          }}
          · 收盘{{ zonePosition(z, quote) }}</small
        >
        <small v-else
          >最近报价{{ zonePosition(z, quote) }}{{ distance(z) }}</small
        >
        <details v-if="z.Touches">
          <summary>{{ z.Touches.length }} 次历史转折</summary>
          <small>{{ z.Touches.map(sessionDate).join('、') }}</small>
        </details>
      </li>
    </ol>
  </div>
  <p v-else class="basis">
    暂无可核实区间。技术测算需要 40 根已收盘日线，并至少有两次相隔 4
    个交易日的相近转折。
  </p>
</template>
<style scoped>
.zone-list ol {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(225px, 100%), 1fr));
  gap: 8px;
  margin: 10px 0;
  padding: 0;
  list-style: none;
}
.zone-list li {
  padding: 9px 11px;
  background: #f7f8f4;
  border-left: 3px solid #b78b43;
  border-radius: 2px;
}
.zone-title {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.zone-title strong {
  font-size: 1.04rem;
}
.zone-title span,
.zone-title b {
  font-size: 0.76rem;
  color: #795b27;
}
.zone-list li p {
  font-size: 0.84rem;
  margin: 3px 0;
}
.zone-list small,
.basis,
summary {
  color: var(--muted);
  font-size: 0.78rem;
  line-height: 1.6;
}
summary {
  cursor: pointer;
}
</style>
