// Pure helpers behind the F&O price chart: folding a live price into the
// candles, placing signals on the right candle, and the forward path of a
// trade plan. Kept free of chart-library and React code so they are easy
// to check on their own.

export interface Bar {
  time: number // unix seconds
  open: number
  high: number
  low: number
  close: number
}

export type Bias = 'BULLISH' | 'BEARISH'

export interface SignalMark {
  time: number // unix seconds
  bias: Bias
  score: number
}

export interface BarMarker {
  time: number
  bias: Bias
  text: string
}

const DAY = 86_400

/** Seconds covered by one candle at a Yahoo interval. */
export function intervalSeconds(interval: string): number {
  switch (interval) {
    case '15m': return 15 * 60
    case '1h': return 3600
    case '1wk': return 7 * DAY
    default: return DAY
  }
}

/** True on Saturday/Sunday in India, where no daily candle should be started. */
function isWeekendIST(unixSec: number): boolean {
  const day = new Date((unixSec + 5.5 * 3600) * 1000).getUTCDay()
  return day === 0 || day === 6
}

/**
 * Folds a live price into the candles. Returns the candle to draw: the
 * current one with its high/low/close moved, or a fresh one when the price
 * belongs to a later bucket. Returns null when there is nothing to draw
 * (no candles yet, or a weekend tick that must not invent a daily candle).
 */
export function applyLive(
  bars: Bar[],
  ltp: number,
  nowSec: number,
  step: number,
): { bar: Bar; isNew: boolean } | null {
  const last = bars[bars.length - 1]
  if (!last || !(ltp > 0)) return null

  if (nowSec < last.time + step) {
    return {
      isNew: false,
      bar: { ...last, high: Math.max(last.high, ltp), low: Math.min(last.low, ltp), close: ltp },
    }
  }
  if (step >= DAY && isWeekendIST(nowSec)) return null
  const time = last.time + Math.floor((nowSec - last.time) / step) * step
  return { isNew: true, bar: { time, open: ltp, high: ltp, low: ltp, close: ltp } }
}

/**
 * Places signals on candles: each lands on the latest candle that started
 * at or before it (later than the last candle clamps to the last one).
 * Several signals on one candle in the same direction collapse to one
 * marker carrying a count. Sorted by time, as the chart requires.
 */
export function snapMarkers(bars: Bar[], signals: SignalMark[]): BarMarker[] {
  if (bars.length === 0) return []
  const groups = new Map<string, { time: number; bias: Bias; n: number }>()

  for (const s of signals) {
    if (s.time < bars[0].time) continue // before the visible range
    // Binary search: last bar with time <= s.time.
    let lo = 0
    let hi = bars.length - 1
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1
      if (bars[mid].time <= s.time) lo = mid
      else hi = mid - 1
    }
    const key = `${bars[lo].time}:${s.bias}`
    const g = groups.get(key)
    if (g) g.n += 1
    else groups.set(key, { time: bars[lo].time, bias: s.bias, n: 1 })
  }

  return [...groups.values()]
    .sort((a, b) => a.time - b.time || a.bias.localeCompare(b.bias))
    .map((g) => ({
      time: g.time,
      bias: g.bias,
      text: `${g.bias === 'BULLISH' ? 'BUY' : 'SELL'}${g.n > 1 ? ` ×${g.n}` : ''}`,
    }))
}

export interface PathPoint {
  time: number
  value: number
}

/** A straight scenario line from the last price out to a level `horizon` seconds ahead. */
export function projectionLine(fromTime: number, fromPrice: number, toPrice: number, horizon: number): PathPoint[] {
  return [
    { time: fromTime, value: fromPrice },
    { time: fromTime + horizon, value: toPrice },
  ]
}

/** How far ahead the scenario lines reach, per chart interval. */
export function horizonSeconds(interval: string): number {
  switch (interval) {
    case '15m': return DAY
    case '1h': return 2 * DAY
    case '1wk': return 28 * DAY
    default: return 7 * DAY
  }
}
