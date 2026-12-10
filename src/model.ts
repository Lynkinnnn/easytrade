export type Bar = {
  Time: number
  Open: number
  High: number
  Low: number
  Close: number
  Volume?: number | null
}
export type User = { ID: number; Name: string; Role: string; Username?: string; NeedsSetup?: boolean }
export type PriceZone = {
  Low: number
  High: number
  Role: string
  Strength: string
  Note: string
  Source: string
  Basis: number
  ValidUntil?: string
  Touches?: number[]
}
export type ReferenceLevels = {
  BaseDay: number
  Zones: PriceZone[]
  Stale: boolean
}
export const biasLabel = {
  bull: '日线动量偏强',
  bear: '日线动量偏弱',
  mixed: '两项指标方向不一致',
  neutral: '指标处于中性边界',
  pending: '历史日线不足',
}
export type IndicatorPoint = {
  Day: number
  EMA20: number | null
  DIF: number | null
  DEA: number | null
  Histogram: number | null
  RSI: number | null
  EMA50?: number
  SMA50?: number
  SMA200?: number
  RVOL20?: number
  ATR14?: number
  ATRPercentile?: number
  Trend?: 'bull' | 'bear' | 'mixed'
  Relative?: { Benchmark: string; RS5: number | null; RS20: number | null }[]
  Cross?: 'up' | 'down'
  Bias: keyof typeof biasLabel
}
export const trendLabel = {
  bull: '多头排列',
  bear: '空头排列',
  mixed: '震荡 / 混合排列',
}
export type ZoneEvent = 'enter' | 'above' | 'below' | 'touch15' | 'reclaim' | 'support_lost' | 'breakout' | 'retest' | 'break_failed'
export const zoneEventLabel: Record<ZoneEvent, string> = {
  touch15: '15 分钟触及',
  reclaim: '支撑收复',
  support_lost: '支撑失效',
  breakout: '压力突破',
  retest: '回踩守住',
  break_failed: '突破失败',
  enter: '进入观察区',
  above: '上穿区间上沿',
  below: '跌破区间下沿',
}
export const zonePosition = (z: PriceZone, p: number) =>
  p < z.Low ? '在区间下方' : p > z.High ? '在区间上方' : '在区间内'
export const zoneGap = (z: PriceZone, p: number) =>
  Math.max(z.Low - p, p - z.High, 0)
export function zoneRange(z: PriceZone) {
  const fmt = (p: number) =>
    p.toLocaleString('zh-CN', { useGrouping: false, maximumFractionDigits: 2 })
  return fmt(z.Low) + '–' + fmt(z.High)
}
export const sessionDate = (day: number) =>
  new Date(day * 1000).toISOString().slice(0, 10)
export const price = (n: number) =>
  n.toLocaleString('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })
export async function request<T>(path: string, data?: unknown): Promise<T> {
  const res = await fetch(
    '/api/' + path,
    data === undefined
      ? {}
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(data),
        },
  )
  if (!res.ok) {
    const err = new Error((await res.text()).trim())
    Object.assign(err, { status: res.status })
    throw err
  }
  return res.json()
}
