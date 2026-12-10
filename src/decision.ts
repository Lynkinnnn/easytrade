import { sessionDate, type PriceZone, type ZoneEvent } from './model'

export type Factors = {
  VWAP: number | null
  Close?: number | null
  RVOL: number | null
  VWAPPct?: number
  VWAPBands?: { Lower2: number; Lower1: number; Upper1: number; Upper2: number }
  Samples: number
  Relative: number | null
  SectorRelative: number | null
  SectorMarket: number | null
  VolumeSymbol: string
  Benchmark: string
  Sector: string
}
export type CalendarEvent = {
  Date: string
  TimeET: string
  Name: string
  Source: string
  URL: string
}
type Breadth = {
  Source: string
  MembersDate: string
  AsOf: number
  Up: number
  Down: number
  Flat: number
  Total: number
}
export type VixReading = {
  Value: number
  Day: number
  AsOf: number
  Basis: 'spot' | 'close'
  ComparisonDay: number
  ChangePct: number | null
  Percentile: number | null
  Samples: number
  Stale: boolean
}
export type Signal = {
  End: number
  Kind: ZoneEvent
  Side: string
  Sample: string
  EventClass: string
  ObservedAt?: number
  Zone: PriceZone
  Price: number
  Target: number | null
  RewardRisk: number | null
  Factors: Factors
  Events: CalendarEvent[]
  Breadth?: Breadth
  VIX?: VixReading
  Structure?: StructureReading
  Quality?: { CLV: number; UpperWick: number; LowerWick: number }
  TermRatio?: number
  OpEx?: boolean
}
type StructureReading = {
  PDH: number | null
  PDL: number | null
  WeekHigh: number | null
  WeekLow: number | null
  ORB15High: number | null
  ORB15Low: number | null
  ORB30High: number | null
  ORB30Low: number | null
  GapPct: number | null
  GapATR: number | null
  GapFilled: boolean | null
  RangeATR: number | null
  Trend: '' | 'bull' | 'bear' | 'mixed'
}
type MacroQuote = {
  Symbol: string
  AsOf: number
  Value: number
  Change: number | null
  RelativeSPY: number | null
}
type Score = {
  Rule: string
  Total: number
  Complete: number
  Pending: number
  Incomplete: number
  Lost: number
  FalseBreak: number
  FalseBase: number
  Adverse: number
  Paired: number
  Wait: number
  Cost: number
  Missed: number
  MissBase: number
}
export type DecisionReport = {
  Updating: boolean
  Checked: number
  Issue: string
  Day: null | {
    Day: number
    End: number
    Price: number
    PlanReady: boolean
    Gapped: boolean
    Factors: Factors
    Structure?: StructureReading
  }
  Calendar: { Events: CalendarEvent[]; Missing: string[] }
  Signals: Signal[]
  Scores: Score[]
  Breadth: Breadth | null
  VIX: VixReading | null
  Macro?: { Quotes: MacroQuote[]; TermRatio: number | null; TermAsOf: number }
}
const clock = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})
export const asET = (sec: number) => clock.format(new Date(sec * 1000))
export const vixTime = (v: VixReading) =>
  v.Basis === 'close'
    ? sessionDate(v.Day) + ' 官方收盘'
    : asET(v.AsOf) + ' ET · 延时报价'
export function vixRegime(v: VixReading) {
  if (v.Percentile == null) return '样本不足'
  if (v.Percentile >= 75) return '波动预期偏高'
  if (v.Percentile <= 25) return '波动预期偏低'
  return '波动预期居中'
}
export const diffPP = (v: number | null | undefined) =>
  v == null ? '—' : (v >= 0 ? '+' : '') + v.toFixed(2) + ' 个百分点'
export const signedPct = (v: number | null | undefined) =>
  v == null ? '—' : (v > 0 ? '+' : '') + v.toFixed(2) + '%'
export const termLabel = (v: number) =>
  v > 1 ? '倒挂' : v < 0.9 ? '正常升水' : '期限结构偏平'
export const fractionPct = (v: number | null | undefined) =>
  v == null ? '—' : (100 * v).toFixed(1) + '%'
