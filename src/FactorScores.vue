<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { request, zoneEventLabel, type ZoneEvent } from './model'
import { signedPct } from './decision'

type ScoreRow = {
  Side: string
  Kind: ZoneEvent
  Slice: string
  Direction: 'up' | 'down'
  Total: number
  Complete: number
  Incomplete: number
  Pending: number
  Right: number
  Reversed: number
  Return: number
  Favorable: number
  Adverse: number
}
const props = defineProps<{
  symbol: string
  day?: number
  revision?: number
  sample: string
  segment: string
}>()
const emit = defineEmits<{ expired: [] }>()
const selectors = [
  {
    key: 'trend',
    title: '均线方向',
    options: { aligned: '顺均线', opposed: '逆均线', mixed: '震荡 / 混合' },
  },
  {
    key: 'volume',
    title: '15 分钟量比',
    options: { high: '放量 ≥ 1.5×', low: '缩量 < 0.8×', mid: '量比居中' },
  },
  {
    key: 'term',
    title: 'VIX 期限结构',
    options: {
      inverted: '倒挂 > 1.0',
      contango: '正常升水 < 0.9',
      mid: '期限结构偏平',
    },
  },
  {
    key: 'range',
    title: 'ATR 波幅消耗',
    options: { full: '已达 100%', under: '低于 100%' },
  },
  {
    key: 'expiry',
    title: '期权到期',
    options: { opex: 'OpEx / 四巫日', other: '非期权到期日' },
  },
] as { key: string; title: string; options: Record<string, string> }[]
const eventOptions: Record<string, string> = {
  event: '事件日',
  ordinary: '无已知事件',
}
const scope = ref('')
const compare = ref('')
const filters = reactive<Record<string, string>>(
  Object.fromEntries(selectors.map((item) => [item.key, ''])),
)
const scores = ref<ScoreRow[]>()
const error = ref(false)
const retry = ref(0)
const groups = computed(() =>
  ['支撑', '压力'].map((side) => ({
    side,
    rows: scores.value?.filter((s) => s.Side === side) ?? [],
  })),
)
const query = computed(() => {
  const q = new URLSearchParams({
    symbol: props.symbol,
    scope: scope.value,
    compare: compare.value,
    sample: props.sample,
    segment: props.segment,
    ...filters,
  })
  if (props.day) q.set('day', String(props.day))
  return q.toString()
})
watch(
  () => [query.value, props.revision, retry.value],
  (_, __, onCleanup) => {
    let active = true
    let timer: ReturnType<typeof setTimeout>
    scores.value = undefined
    error.value = false
    async function load() {
      try {
        const rows = await request<ScoreRow[]>('decision-scores?' + query.value)
        if (!active) return
        scores.value = rows
        error.value = false
      } catch (e) {
        if (!active) return
        if ((e as { status?: number }).status === 401) emit('expired')
        else error.value = true
      }
      if (active && !props.day) timer = setTimeout(load, 60000)
    }
    void load()
    onCleanup(() => {
      active = false
      clearTimeout(timer)
    })
  },
  { immediate: true },
)
const rate = (n: number, total: number) =>
  total ? ((100 * n) / total).toFixed(1) + '% (' + n + '/' + total + ')' : '—'
function sliceLabel(key: string) {
  const options =
    compare.value === 'event'
      ? eventOptions
      : selectors.find((s) => s.key === compare.value)?.options
  return options?.[key] ?? '因子缺样本'
}
</script>

<template>
  <section class="factor-scores" aria-label="因子成绩单">
    <div class="fields">
      <label
        >标的范围
        <select v-model="scope" aria-label="标的范围">
          <option value="">当前标的 {{ symbol }}</option>
          <option value="all">全部标的</option>
          <option value="index">指数 / ETF</option>
          <option value="tech">科技股</option>
          <option value="speculative">投机观察</option>
        </select>
      </label>
      <label
        >对比维度
        <select v-model="compare" aria-label="对比维度">
          <option value="">不拆分</option>
          <option value="event">事件日 / 普通日</option>
          <option v-for="s in selectors" :key="s.key" :value="s.key">
            {{ s.title }}
          </option>
        </select>
      </label>
    </div>
    <details>
      <summary>组合筛选因子</summary>
      <div class="fields">
        <label v-for="s in selectors" :key="s.key"
          >{{ s.title }}
          <select v-model="filters[s.key]" :aria-label="s.title">
            <option value="">全部</option>
            <option v-for="(name, key) in s.options" :key="key" :value="key">
              {{ name }}
            </option>
            <option value="unknown">因子缺样本</option>
          </select>
        </label>
      </div>
    </details>
    <p>
      最近 90 天，以信号后连续 4 根 15
      分钟线衡量表现。触及支撑、收复、突破和回踩确认观察向上，触及压力、支撑失守及突破失败观察向下。上涨或下跌与观察方向相符时计为方向一致。
    </p>
    <p v-if="error" role="alert">
      成绩单读取失败。 <button type="button" @click="retry++">重试</button>
    </p>
    <p v-else-if="!scores" role="status">正在汇总样本…</p>
    <p v-else-if="!scores.length" role="status">当前筛选条件下暂无样本。</p>
    <section
      v-for="g in groups.filter((group) => group.rows.length)"
      :key="g.side"
      class="side"
    >
      <h3>{{ g.side }}类信号</h3>
      <div class="results">
        <article
          v-for="s in g.rows"
          :key="[s.Kind, s.Slice, s.Direction].join('/')"
        >
          <h4>
            {{ zoneEventLabel[s.Kind] }}
            <small>· {{ s.Direction === 'up' ? '向上' : '向下' }}</small>
          </h4>
          <b v-if="compare">{{ sliceLabel(s.Slice) }}</b>
          <dl>
            <dt>一小时方向一致</dt>
            <dd>{{ rate(s.Right, s.Complete) }}</dd>
            <dt>反向穿越区间确认边界</dt>
            <dd>{{ rate(s.Reversed, s.Complete) }}</dd>
            <dt>平均方向变动</dt>
            <dd>{{ s.Complete ? signedPct(s.Return) : '—' }}</dd>
            <dt>平均最大有利 / 不利</dt>
            <dd>
              {{
                s.Complete
                  ? s.Favorable.toFixed(2) + '% / ' + s.Adverse.toFixed(2) + '%'
                  : '—'
              }}
            </dd>
          </dl>
          <small
            >完整 {{ s.Complete }} / {{ s.Total }} · 待观察 {{ s.Pending }} ·
            数据不足 {{ s.Incomplete }}</small
          >
        </article>
      </div>
    </section>
  </section>
</template>

<style scoped>
.factor-scores {
  margin: 8px 0 16px;
}
.fields {
  display: flex;
  gap: 8px 14px;
  flex-wrap: wrap;
}
.fields label {
  min-width: 135px;
  margin: 5px 0;
}
details {
  margin-top: 8px;
}
summary {
  cursor: pointer;
}
p,
small {
  color: var(--muted);
  font-size: 0.8rem;
  margin: 8px 0;
}
.side {
  margin-top: 16px;
}
.results {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(235px, 100%), 1fr));
  gap: 8px;
  margin-top: 6px;
}
article {
  background: #f4f7f3;
  border-radius: 6px;
  padding: 12px;
}
h4 {
  margin: 0 0 5px;
  font-size: 0.93rem;
}
dl {
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 4px 8px;
  margin: 8px 0;
  font-size: 0.78rem;
}
dd {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
</style>
