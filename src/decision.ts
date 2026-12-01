import type { PriceZone, ZoneEvent } from './model'

export type Factors = {
  VWAP: number | null
  Close?: number | null
  RVOL: number | null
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
  }
  Calendar: { Events: CalendarEvent[]; Missing: string[] }
  Signals: Signal[]
  Scores: Score[]
  Breadth: Breadth | null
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
export const diffPP = (v: number | null) =>
  v == null ? '—' : (v >= 0 ? '+' : '') + v.toFixed(2) + ' 个百分点'
