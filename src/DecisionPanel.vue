<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  price,
  request,
  sessionDate,
  trendLabel,
  zoneEventLabel,
  zoneRange,
} from './model'
import FactorScores from './FactorScores.vue'
import {
  asET,
  diffPP,
  fractionPct,
  signedPct,
  termLabel,
  vixRegime,
  vixTime,
  type DecisionReport,
  type VixReading,
} from './decision'
const props = defineProps<{ symbol: string; day?: number; revision?: number }>()
const emit = defineEmits<{
  expired: []
  volatility: [value: VixReading | null]
}>()
const view = ref<'evidence' | 'scores'>('evidence')
const report = ref<DecisionReport>(),
  error = ref(''),
  sample = ref(''),
  segment = ref('')
const retry = ref(0)
watch(
  () => [props.symbol, props.day],
  () => {
    report.value = undefined
    error.value = ''
  },
)
watch(
  () => [
    props.symbol,
    props.day,
    props.revision,
    sample.value,
    segment.value,
    retry.value,
  ],
  (_, __, onCleanup) => {
    let alive = true,
      timer: ReturnType<typeof setTimeout>
    const params = new URLSearchParams({
      symbol: props.symbol,
      sample: sample.value,
      segment: segment.value,
    })
    if (props.day) params.set('day', String(props.day))
    async function read() {
      try {
        const data = await request<DecisionReport>('decisions?' + params)
        if (!alive) return
        report.value = data
        emit('volatility', data.VIX)
        error.value = ''
      } catch (e) {
        if (!alive) return
        if ((e as { status?: number }).status === 401) {
          emit('expired')
          return
        }
        error.value = '判断数据读取失败'
      }
      if (alive && (!props.day || report.value?.Updating || error.value))
        timer = setTimeout(read, report.value?.Updating ? 6000 : 60000)
    }
    onCleanup(() => {
      alive = false
      clearTimeout(timer)
    })
    void read()
  },
  { immediate: true },
)
const f = computed(() => report.value?.Day?.Factors)
const structure = computed(() => report.value?.Day?.Structure)
const macro = computed(() => report.value?.Macro)
const macroNames: Record<string, string> = {
  '^TNX': '美国 10 年期收益率',
  '^VIX3M': 'VIX3M',
  '^VXN': '纳指波动率 VXN',
  IWM: 'IWM · 小盘股',
  HYG: 'HYG · 高收益债',
  'BTC-USD': 'BTC 现货',
}
const macroCards = computed(() =>
  Object.entries(macroNames)
    .filter(([symbol]) => symbol !== 'BTC-USD' || props.symbol === 'MSTR')
    .map(([symbol, name]) => ({
      symbol,
      name,
      q: macro.value?.Quotes.find((q) => q.Symbol === symbol),
    })),
)
const pair = (high?: number | null, low?: number | null) =>
  high == null || low == null ? '—' : price(high) + ' / ' + price(low)
const vwapPosition = computed(() => {
  if (f.value?.Close == null || f.value.VWAP == null) return ''
  const bands = f.value.VWAPBands
  if (bands && f.value.Close > bands.Upper2) return '高于 +2σ'
  if (bands && f.value.Close < bands.Lower2) return '低于 −2σ'
  if (f.value.Close > f.value.VWAP) return '收盘高于均价'
  if (f.value.Close < f.value.VWAP) return '收盘低于均价'
  return '收盘等于均价'
})
const br = computed(() => report.value?.Breadth)
const vix = computed(() => report.value?.VIX)
const vixNote = computed(() => {
  const v = vix.value
  if (!v || v.Percentile == null) return '历史样本不足，暂时只展示指数读数。'
  if (v.Percentile >= 75 && (v.ChangePct ?? 0) > 0)
    return '波动预期已在近三个月高位且继续上升。触及支撑时，重点看 15 分钟收盘能否收回上沿；突破压力后，观察回踩能否守住。'
  if (v.Percentile >= 75)
    return '波动预期仍在近三个月高位。观察区间边缘时，结合收盘与回踩确认，单次触及可能只是价格摆动。'
  if (v.Percentile <= 25)
    return '波动预期处于近三个月低位。观察突破时，结合量比和上涨参与度，检查价格能否在区间外站稳。'
  return '波动预期处于近三个月中段。判断支撑或压力时，继续看标的自身的量价和区间收盘位置。'
})
const covered = computed(() =>
  br.value ? br.value.Up + br.value.Down + br.value.Flat : 0,
)
const rate = (n: number, total: number) =>
  total ? ((100 * n) / total).toFixed(1) + '% (' + n + '/' + total + ')' : '—'
</script>
<template>
  <section class="decisions" id="decision-panel" aria-label="盘中判断">
    <header class="decision-head">
      <div>
        <h2>{{ symbol }} 盘中判断</h2>
        <p v-if="report?.Day">
          新浪美股 · 已收盘 15 分钟线 · {{ asET(report.Day.End) }} ET
        </p>
      </div>
      <div class="switch" aria-label="判断视图">
        <button :aria-pressed="view === 'evidence'" @click="view = 'evidence'">
          判断依据
        </button>
        <button :aria-pressed="view === 'scores'" @click="view = 'scores'">
          提醒成绩单
        </button>
      </div>
    </header>
    <p v-if="error" role="alert">
      {{ error }} <button @click="retry++">重试</button>
    </p>
    <p v-if="!report && !error" role="status">正在读取盘中判断…</p>
    <template v-if="report">
      <section class="vix" aria-label="VIX 市场波动环境">
        <h3>VIX · 市场波动环境</h3>
        <template v-if="vix">
          <div class="vix-line">
            <strong>{{ price(vix.Value) }}</strong>
            <b>{{ vixRegime(vix) }}</b>
            <span v-if="vix.ChangePct != null"
              >较 {{ sessionDate(vix.ComparisonDay) }} 收盘
              {{ vix.ChangePct >= 0 ? '+' : ''
              }}{{ vix.ChangePct.toFixed(2) }}%</span
            >
          </div>
          <small
            >{{ vix.Basis === 'close' ? 'Cboe' : 'Yahoo Finance · ^VIX' }} ·
            {{ vixTime(vix) }}{{ vix.Stale ? ' · 留存读数' : '' }}</small
          >
          <p v-if="vix.Percentile != null">
            此前 60 个交易日中，{{ vix.Percentile.toFixed(0) }}% 的 VIX
            收盘值低于或等于这个读数。
          </p>
          <p>{{ vixNote }}</p>
          <small v-if="vix.Stale || vix.Basis === 'close'"
            >以上判断对应所示行情时间。盘中确认请结合更新的 VIX 报价。</small
          >
        </template>
        <p v-else class="quiet">暂无这个时点可核对的 VIX 数据。</p>
        <details>
          <summary>VIX 对 {{ symbol }} 有什么参考意义？</summary>
          <p>
            VIX 由标普 500 指数期权价格推算，衡量未来约 30
            天的年化隐含波动率。数值反映预期波幅，涨跌方向仍需结合价格判断。{{
              ['SPY', 'SPX'].includes(symbol)
                ? '它与当前标的对应同一市场。'
                : '这里将它用作美股大盘背景，当前标的有自己的波动率。'
            }}
          </p>
          <p>
            本站按此前 60 个交易日的官方收盘值划分环境，75 分位及以上为偏高，25
            分位及以下为偏低。盘中读数使用现货指数延时行情。<a
              href="https://www.cboe.com/tradable-products/vix"
              target="_blank"
              rel="noopener noreferrer"
              >Cboe 指数说明</a
            >
          </p>
        </details>
      </section>
      <p v-if="report.Issue" class="issue">
        {{ report.Issue }}，已标注最近数据时间。
      </p>
      <template v-if="view === 'evidence'">
        <div class="block">
          <h3>宏观与跨资产</h3>
          <div class="metrics">
            <div>
              <span>VIX / VIX3M</span>
              <strong>{{
                macro?.TermRatio == null
                  ? '—'
                  : macro.TermRatio.toFixed(2) +
                    ' · ' +
                    termLabel(macro.TermRatio)
              }}</strong>
              <small v-if="macro?.TermAsOf"
                >{{ asET(macro.TermAsOf) }} ET · 延时</small
              >
              <small v-else>等待可对齐报价</small>
            </div>
            <div v-for="{ symbol: key, name, q } in macroCards" :key="key">
              <span>{{ name }}</span>
              <strong>{{
                q ? price(q.Value) + (key === '^TNX' ? '%' : '') : '—'
              }}</strong>
              <small v-if="q">
                {{ key === 'BTC-USD' ? '滚动 24 小时' : '较前收' }}
                {{
                  key === '^TNX'
                    ? q.Change == null
                      ? '—'
                      : (q.Change > 0 ? '+' : '') + q.Change.toFixed(1) + ' bp'
                    : signedPct(q.Change)
                }}
              </small>
              <small v-if="q && (key === 'IWM' || key === 'HYG')"
                >相对 SPY {{ diffPP(q.RelativeSPY) }}</small
              >
              <small v-if="q">{{ asET(q.AsOf) }} ET · 延时</small>
              <small v-else>暂无留存报价</small>
            </div>
          </div>
          <details>
            <summary>跨资产计算口径</summary>
            <p>
              Yahoo Finance 延时行情。VIX 与 VIX3M
              对齐到同一美东交易日、相差不超过 15 分钟。比值大于 1.0
              为倒挂，小于 0.9 为正常升水。IWM 和 HYG 用各自较前收的涨跌幅减 SPY
              同时段涨跌幅。BTC 比较近 24 小时的现货价格。
            </p>
          </details>
        </div>
        <div v-if="structure" class="block">
          <h3>日内结构位</h3>
          <div class="metrics">
            <div>
              <span>前日高 / 低 · PDH / PDL</span
              ><strong>{{ pair(structure.PDH, structure.PDL) }}</strong>
            </div>
            <div>
              <span>上周高 / 低</span
              ><strong>{{
                pair(structure.WeekHigh, structure.WeekLow)
              }}</strong>
            </div>
            <div>
              <span>开盘 15 分钟高 / 低</span
              ><strong>{{
                pair(structure.ORB15High, structure.ORB15Low)
              }}</strong>
            </div>
            <div>
              <span>开盘 30 分钟高 / 低</span
              ><strong>{{
                pair(structure.ORB30High, structure.ORB30Low)
              }}</strong>
            </div>
            <div>
              <span>开盘跳空</span
              ><strong>{{ signedPct(structure.GapPct) }}</strong>
              <small
                >{{
                  structure.GapATR == null
                    ? '—'
                    : structure.GapATR.toFixed(2) + '× ATR'
                }}
                ·
                {{
                  structure.GapPct === 0
                    ? '平开'
                    : structure.GapFilled == null
                      ? '回补状态待核'
                      : structure.GapFilled
                        ? '已回补'
                        : '尚未回补'
                }}</small
              >
            </div>
            <div>
              <span>日内波幅 / ATR14</span
              ><strong>{{ fractionPct(structure.RangeATR) }}</strong>
              <small
                v-if="structure.RangeATR != null && structure.RangeATR >= 1"
                >已达前日 ATR，观察突破后能否维持</small
              >
            </div>
          </div>
        </div>
        <div v-if="f" class="metrics">
          <div>
            <span>同一时段量比</span
            ><strong>{{
              f.RVOL == null ? '—' : f.RVOL.toFixed(2) + '×'
            }}</strong
            ><small>{{ f.VolumeSymbol }} · {{ f.Samples }} / 20 个交易日</small>
          </div>
          <div>
            <span>日内 VWAP</span
            ><strong>{{ f.VWAP == null ? '—' : price(f.VWAP) }}</strong
            ><small
              >{{ f.VolumeSymbol }} · USD{{
                f.VolumeSymbol !== symbol ? ' · ETF 代理' : ''
              }}<template v-if="vwapPosition">
                · {{ vwapPosition }}</template
              ></small
            >
            <small v-if="f.VWAPPct != null"
              >{{ f.VolumeSymbol }} 收盘偏离 {{ signedPct(f.VWAPPct) }}</small
            >
            <small v-if="f.VWAPBands"
              >±1σ {{ price(f.VWAPBands.Lower1) }}–{{
                price(f.VWAPBands.Upper1)
              }}</small
            >
            <small v-if="f.VWAPBands"
              >±2σ {{ price(f.VWAPBands.Lower2) }}–{{
                price(f.VWAPBands.Upper2)
              }}</small
            >
          </div>
          <div>
            <span>相对 {{ f.Benchmark }}</span
            ><strong>{{ diffPP(f.Relative) }}</strong
            ><small>对齐收盘时刻 · 从开盘起算</small>
          </div>
          <div v-if="f.Sector">
            <span>相对参考 ETF {{ f.Sector }}</span
            ><strong>{{ diffPP(f.SectorRelative) }}</strong
            ><small
              >{{ f.Sector }} 相对 {{ f.Benchmark }}
              {{ diffPP(f.SectorMarket) }}</small
            >
          </div>
        </div>
        <p v-else class="quiet">
          {{
            report.Updating
              ? '正在采集并核对分钟线…'
              : '这个交易日暂无可核对的已收盘分钟线。'
          }}
        </p>
        <div
          v-if="br || ['QQQ', 'SPY', 'NDX', 'SPX'].includes(symbol)"
          class="breadth"
        >
          <h3>上涨参与度</h3>
          <template v-if="br && covered">
            <b
              >{{ br.Up }} 涨 · {{ br.Down }} 跌 · {{ br.Flat }} 平 · 上涨占
              {{ ((100 * br.Up) / covered).toFixed(1) }}%</b
            >
            <div class="breadth-bar" aria-hidden="true">
              <i :style="{ width: (br.Up / covered) * 100 + '%' }"></i
              ><i :style="{ width: (br.Down / covered) * 100 + '%' }"></i>
            </div>
            <small
              >{{ br.Source }} · 覆盖 {{ covered }} / {{ br.Total }} ·
              {{ asET(br.AsOf) }} ET · 名单 {{ br.MembersDate }}</small
            >
          </template>
          <p v-else>暂无可核对的成分股快照。</p>
        </div>
        <div class="block">
          <h3>区间信号</h3>
          <p v-if="report.Day?.Gapped" class="issue">
            分钟线存在缺口，确认信号只计算到首个缺口前。
          </p>
          <p v-if="!report.Signals.length" class="quiet">
            {{
              report.Day && !report.Day.PlanReady
                ? '可用日线不足以还原当日区间。'
                : '当前记录中尚无满足条件的区间信号。'
            }}
          </p>
          <details
            v-for="s in report.Signals"
            :key="[s.End, s.Kind, s.Zone.Low, s.Zone.High].join('-')"
          >
            <summary>
              <b>{{ zoneEventLabel[s.Kind] }}</b> {{ zoneRange(s.Zone) }}
              <small>{{ asET(s.End).split(' ')[1] }} ET · {{ s.Sample }}</small>
            </summary>
            <p>
              {{ s.Side }} · {{ s.Zone.Source }} · 收盘 {{ price(s.Price) }} ·
              {{ s.EventClass }}
            </p>
            <p v-if="s.ObservedAt">
              系统确认于 {{ asET(s.ObservedAt) }} ET，距该根线收盘
              {{ Math.round((s.ObservedAt - s.End) / 60) }} 分钟。
            </p>
            <p>
              {{ s.Factors.VolumeSymbol }} 量比
              {{ s.Factors.RVOL?.toFixed(2) ?? '—' }}× · VWAP
              {{ s.Factors.VWAP?.toFixed(2) ?? '—' }} · 相对
              {{ s.Factors.Benchmark }} {{ diffPP(s.Factors.Relative) }}
            </p>
            <p v-if="s.Target != null && s.RewardRisk != null">
              下一上方区间 {{ price(s.Target) }} · 下沿
              {{ price(s.Zone.Low) }} · 上行空间 / 至下沿距离
              {{ s.RewardRisk.toFixed(2) }} 倍
            </p>
            <p v-for="e in s.Events" :key="e.Name">
              {{ e.TimeET }} ET · {{ e.Name }}
            </p>
            <p v-if="s.Breadth">
              当时上涨 {{ s.Breadth.Up }} /
              {{ s.Breadth.Up + s.Breadth.Down + s.Breadth.Flat }} 个有报价成分
            </p>
            <p v-if="s.VIX">
              该信号的 VIX 参考值 {{ price(s.VIX.Value) }} ·
              {{ vixRegime(s.VIX) }} · {{ vixTime(s.VIX) }}
            </p>
            <p v-if="s.Quality">
              触发 K 线 · CLV {{ fractionPct(s.Quality.CLV) }} · 上影
              {{ fractionPct(s.Quality.UpperWick) }} · 下影
              {{ fractionPct(s.Quality.LowerWick) }}
            </p>
            <p v-if="s.Structure || s.TermRatio != null || s.OpEx != null">
              <template v-if="s.Structure?.Trend"
                >{{ trendLabel[s.Structure.Trend] }} ·
              </template>
              波幅 / ATR {{ fractionPct(s.Structure?.RangeATR) }}
              <template v-if="s.TermRatio != null">
                · VIX / VIX3M {{ s.TermRatio.toFixed(2) }}
                {{ termLabel(s.TermRatio) }}</template
              >
              <template v-if="s.OpEx"> · OpEx / 四巫日</template>
            </p>
          </details>
          <details>
            <summary>如何确认支撑与突破</summary>
            <p>
              支撑区先记录触及，15
              分钟收盘回到上沿之上才记为收复。若收盘跌破下沿，后续反抽下沿仍收在其下，记为支撑失守。
            </p>
            <p>
              压力区收盘越过上沿，记为突破。后续回踩上沿并收在其上或持平，记为回踩确认。突破后收回下沿之下，记为突破失效。
            </p>
            <p>
              同一区间每种信号每天最多一次。近期分钟线会等待数据源更新并复核；时间显示该根线的收盘时刻。
            </p>
            <p>
              缺口回补指价格重新触及前收。日内波幅使用开盘至当前的高低差与前一日
              ATR14 比较。VWAP 波动带以各根 15
              分钟线的成交额除以成交量得到均价，再按成交量加权计算标准差。CLV
              以最低价为 0%、最高价为 100%。
            </p>
          </details>
        </div>
        <div class="block">
          <h3>{{ day ? '当日重大事件' : '未来 7 天重大事件' }}</h3>
          <ul v-if="report.Calendar.Events.length">
            <li v-for="e in report.Calendar.Events" :key="e.Date + e.Name">
              <time
                >{{ e.Date }} · {{ e.TimeET
                }}{{ e.TimeET.includes(':') ? ' ET' : '' }}</time
              >
              <b>{{ e.Name }}</b>
              <a :href="e.URL" target="_blank" rel="noopener noreferrer">{{
                e.Source
              }}</a>
            </li>
          </ul>
          <p v-else>已收录的排期中暂无事件。</p>
          <small v-if="report.Calendar.Missing.length"
            >部分日期的{{
              report.Calendar.Missing.join('、')
            }}排期待核实。</small
          >
        </div>
      </template>
      <template v-else>
        <div class="filters">
          <label
            >样本<select v-model="sample" aria-label="样本">
              <option value="">全部样本</option>
              <option>运行记录</option>
              <option>历史回算</option>
            </select></label
          >
          <label
            >交易环境<select v-model="segment" aria-label="交易环境">
              <option value="">全部交易日</option>
              <option>事件日</option>
              <option>无已知事件</option>
              <option>排期不全</option>
            </select></label
          >
        </div>
        <FactorScores
          :symbol="symbol"
          :day="day"
          :revision="revision"
          :sample="sample"
          :segment="segment"
          @expired="emit('expired')"
        />
        <details>
          <summary>当前标的 · 原有提醒口径</summary>
          <p class="quiet">
            保留最近 90 天。按信号收盘价比较之后连续 4 根 15
            分钟线，交易日内不足一小时的样本单列。
          </p>
          <p class="quiet">
            回落比例只统计收盘已到达或超过上沿的信号。漏掉上涨的比例只统计触及后一小时内曾上涨至少
            1% 的样本。
          </p>
          <div class="score-grid">
            <article v-for="s in report.Scores" :key="s.Rule">
              <h3>{{ s.Rule }}</h3>
              <b>{{ s.Complete }} 个完整样本</b>
              <dl>
                <dt>收盘跌破下沿</dt>
                <dd>{{ rate(s.Lost, s.Complete) }}</dd>
                <dt>站上上沿后回落</dt>
                <dd>{{ rate(s.FalseBreak, s.FalseBase) }}</dd>
                <dt>平均最大不利波动</dt>
                <dd>{{ s.Complete ? s.Adverse.toFixed(2) + '%' : '—' }}</dd>
                <template v-if="s.Rule === '首次触及'"
                  ><dt>涨幅达 1% 且一小时未确认</dt>
                  <dd>{{ rate(s.Missed, s.MissBase) }}</dd></template
                >
                <template v-else
                  ><dt>平均确认等待</dt>
                  <dd>{{ s.Paired ? s.Wait.toFixed(0) + ' 分钟' : '—' }}</dd>
                  <dt>较触及价平均变化</dt>
                  <dd>
                    {{ s.Paired ? s.Cost.toFixed(2) + '%' : '—' }}
                  </dd></template
                >
              </dl>
              <small
                >总计 {{ s.Total }} · 待观察 {{ s.Pending }} · 数据不足
                {{ s.Incomplete }}</small
              >
            </article>
          </div>
        </details>
      </template>
    </template>
  </section>
</template>
<style scoped>
.vix {
  margin: 14px 0;
  padding: 14px;
  border: 1px solid var(--line);
  border-left: 3px solid #577363;
  border-radius: 6px;
}
.vix-line {
  display: flex;
  align-items: baseline;
  gap: 6px 12px;
  flex-wrap: wrap;
}
.vix-line strong {
  font-size: 1.55rem;
  font-variant-numeric: tabular-nums;
}
.vix summary {
  cursor: pointer;
  margin-top: 6px;
}
.decisions {
  margin: 14px 16px;
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 9px;
  scroll-margin-top: 12px;
}
.decision-head,
.filters {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}
.decisions p,
.decisions small,
.decisions time,
.metrics span,
.score-grid dt {
  color: var(--muted);
  font-size: 0.82rem;
  line-height: 1.55;
}
.decisions .issue {
  color: #855a28;
}
.decision-head p {
  margin-top: 3px;
}
.decisions h3 {
  font-size: 0.92rem;
  margin-bottom: 6px;
}
.switch {
  display: flex;
  background: #f0f4f1;
  padding: 3px;
  border-radius: 7px;
}
.switch button {
  min-height: 36px;
  border: 0;
  padding: 4px 10px;
  background: transparent;
  font-size: 0.88rem;
}
.switch button[aria-pressed='true'] {
  background: white;
  color: var(--green);
  box-shadow: 0 1px 4px #16362020;
  font-weight: 650;
}
.metrics,
.score-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 155px), 1fr));
  gap: 12px;
  margin: 14px 0;
}
.metrics > div,
.score-grid article {
  min-width: 0;
  padding: 10px;
  background: #f5f8f5;
  border-radius: 6px;
}
.metrics span,
.metrics strong,
.metrics small {
  display: block;
}
.metrics strong {
  font-size: 1.04rem;
  margin: 3px 0;
}
.breadth,
.block {
  border-top: 1px solid var(--line);
  padding-top: 12px;
  margin-top: 12px;
}
.breadth b,
.block summary,
.block li {
  font-size: 0.9rem;
}
.breadth-bar {
  display: flex;
  height: 6px;
  border-radius: 4px;
  overflow: hidden;
  background: #bfc7c0;
  margin: 7px 0;
}
.breadth-bar i:first-child {
  background: #26795f;
}
.breadth-bar i + i {
  background: #ba6554;
}
.block details {
  padding: 7px 0;
}
.block summary {
  cursor: pointer;
}
.block summary small {
  margin-left: 6px;
}
.block ul {
  list-style: none;
  margin: 0;
  padding: 0;
}
.block li {
  padding: 3px 0;
}
.block li b {
  margin: 0 6px;
}
.filters {
  justify-content: flex-start;
}
.filters label {
  min-width: 110px;
}
.score-grid dl {
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 5px;
}
.score-grid dd {
  font-size: 0.85rem;
  text-align: right;
}
@media (max-width: 540px) {
  .decisions {
    margin: 10px 8px;
    padding: 12px;
  }
  .metrics {
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }
  .score-grid {
    grid-template-columns: 1fr;
  }
  .switch button {
    min-height: 42px;
  }
}
</style>
