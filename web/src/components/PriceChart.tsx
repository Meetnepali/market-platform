import { useEffect, useRef, useState } from 'react'
import {
  createChart,
  LineStyle,
  type IChartApi,
  type IPriceLine,
  type ISeriesApi,
  type SeriesMarker,
  type Time,
  type UTCTimestamp,
} from 'lightweight-charts'
import { api } from '../lib/api'
import {
  applyLive,
  horizonSeconds,
  intervalSeconds,
  projectionLine,
  snapMarkers,
  type Bar,
  type SignalMark,
} from '../lib/chartOverlay'

const RANGES = [
  { key: '5d', interval: '15m', label: '1W' },
  { key: '1mo', interval: '1h', label: '1M' },
  { key: '3mo', interval: '1d', label: '3M' },
  { key: '1y', interval: '1d', label: '1Y' },
  { key: '5y', interval: '1wk', label: '5Y' },
]

const UP = '#0b8f5b'
const DOWN = '#d32f45'
const MUTED = '#8794a6'

/** Levels of a trade plan drawn on the chart. All in the underlying's price. */
export interface PlanOverlay {
  bullish: boolean
  target: number
  stop: number
  breakeven?: number
}

interface Props {
  symbol: string
  exchange: string
  /** Latest live price; moves the current candle and the price tag. */
  livePrice?: number
  /** Buy/sell signals to mark on the candles they happened on. */
  signals?: SignalMark[]
  /** Where the current plan expects price to go, and where it is wrong. */
  plan?: PlanOverlay | null
  /** Called with the last historical close once candles load. */
  onLastClose?: (price: number) => void
}

/**
 * Candlestick chart fed by the backend's Yahoo history proxy. Optionally
 * follows a live price, marks buy/sell signals on the candles, and draws a
 * trade plan's target, stop and breakeven plus the path forward from now.
 */
export function PriceChart({ symbol, exchange, livePrice, signals, plan, onLastClose }: Props) {
  const el = useRef<HTMLDivElement>(null)
  const chartRef = useRef<IChartApi | null>(null)
  const seriesRef = useRef<ISeriesApi<'Candlestick'> | null>(null)
  const barsRef = useRef<Bar[]>([])
  const onLastCloseRef = useRef(onLastClose)
  onLastCloseRef.current = onLastClose
  const [range, setRange] = useState(RANGES[2])
  const [error, setError] = useState('')
  // Bumped whenever history (re)loads, so the overlays redraw on fresh candles.
  const [loaded, setLoaded] = useState(0)

  // ── Chart + history ───────────────────────────────────────────────
  useEffect(() => {
    if (!el.current) return
    const styles = getComputedStyle(el.current)
    const chart = createChart(el.current, {
      height: 280,
      layout: {
        background: { color: 'transparent' },
        textColor: MUTED,
        fontFamily: styles.getPropertyValue('--font-data') || 'monospace',
        fontSize: 11,
      },
      grid: {
        vertLines: { visible: false, color: '#e8ecf1' },
        horzLines: { color: '#e8ecf1' },
      },
      rightPriceScale: { borderVisible: false },
      timeScale: { borderVisible: false },
    })
    const series = chart.addCandlestickSeries({
      upColor: UP, downColor: DOWN,
      wickUpColor: UP, wickDownColor: DOWN,
      borderVisible: false,
    })
    chartRef.current = chart
    seriesRef.current = series
    barsRef.current = []

    let cancelled = false
    setError('')
    api
      .history(symbol, exchange, range.key, range.interval)
      .then((bars) => {
        if (cancelled) return
        barsRef.current = bars.map((b) => ({
          time: b.time, open: b.open, high: b.high, low: b.low, close: b.close,
        }))
        series.setData(barsRef.current.map((b) => ({ ...b, time: b.time as UTCTimestamp })))
        chart.timeScale().fitContent()
        const last = barsRef.current[barsRef.current.length - 1]
        if (last) onLastCloseRef.current?.(last.close)
        setLoaded((n) => n + 1)
      })
      .catch(() => !cancelled && setError('Chart data unavailable'))

    const onResize = () => el.current && chart.applyOptions({ width: el.current.clientWidth })
    onResize()
    window.addEventListener('resize', onResize)
    return () => {
      cancelled = true
      window.removeEventListener('resize', onResize)
      chart.remove()
      chartRef.current = null
      seriesRef.current = null
    }
  }, [symbol, exchange, range])

  // ── Live price: move the current candle (or start the next one) ───
  useEffect(() => {
    const series = seriesRef.current
    if (!series || !livePrice || barsRef.current.length === 0) return
    const res = applyLive(barsRef.current, livePrice, Date.now() / 1000, intervalSeconds(range.interval))
    if (!res) return
    if (res.isNew) barsRef.current.push(res.bar)
    else barsRef.current[barsRef.current.length - 1] = res.bar
    series.update({ ...res.bar, time: res.bar.time as UTCTimestamp })
  }, [livePrice, loaded, range])

  // ── Buy / sell markers on the candles themselves ──────────────────
  useEffect(() => {
    const series = seriesRef.current
    if (!series || loaded === 0) return
    const markers: SeriesMarker<Time>[] = snapMarkers(barsRef.current, signals ?? []).map((m) => {
      const buy = m.bias === 'BULLISH'
      return {
        time: m.time as UTCTimestamp,
        position: buy ? 'belowBar' : 'aboveBar',
        shape: buy ? 'arrowUp' : 'arrowDown',
        color: buy ? UP : DOWN,
        text: m.text,
      }
    })
    series.setMarkers(markers)
  }, [signals, loaded])

  // ── Plan: target / stop / breakeven lines and the path ahead ──────
  // Quantised to 0.05% of price so small moves in the option's premium (which
  // shift the stop a little on every tick) do not redraw the lines or reset zoom.
  const q = plan ? Math.max(1, plan.target * 0.0005) : 1
  const planKey = plan
    ? `${plan.bullish}:${Math.round(plan.target / q)}:${Math.round(plan.stop / q)}:${plan.breakeven ? Math.round(plan.breakeven / q) : ''}`
    : ''
  useEffect(() => {
    const chart = chartRef.current
    const series = seriesRef.current
    const bars = barsRef.current
    if (!chart || !series || !plan || bars.length === 0) return

    const last = bars[bars.length - 1]
    const from = livePrice && livePrice > 0 ? livePrice : last.close
    const horizon = horizonSeconds(range.interval)

    const lines: IPriceLine[] = [
      series.createPriceLine({ price: plan.target, color: UP, lineWidth: 1, lineStyle: LineStyle.Dashed, axisLabelVisible: true, title: 'Target' }),
      series.createPriceLine({ price: plan.stop, color: DOWN, lineWidth: 1, lineStyle: LineStyle.Dashed, axisLabelVisible: true, title: 'Stop' }),
    ]
    if (plan.breakeven) {
      lines.push(
        series.createPriceLine({ price: plan.breakeven, color: MUTED, lineWidth: 1, lineStyle: LineStyle.Dotted, axisLabelVisible: true, title: 'Breakeven' }),
      )
    }

    // The path forward: a line to the target (where the plan expects price
    // to go) and one to the stop (where it is wrong). Scenarios, not forecasts.
    const toTarget = chart.addLineSeries({ color: UP, lineWidth: 2, lineStyle: LineStyle.Dashed, lastValueVisible: false, priceLineVisible: false, crosshairMarkerVisible: false })
    const toStop = chart.addLineSeries({ color: DOWN, lineWidth: 1, lineStyle: LineStyle.Dashed, lastValueVisible: false, priceLineVisible: false, crosshairMarkerVisible: false })
    const asData = (pts: { time: number; value: number }[]) => pts.map((p) => ({ time: p.time as UTCTimestamp, value: p.value }))
    toTarget.setData(asData(projectionLine(last.time, from, plan.target, horizon)))
    toStop.setData(asData(projectionLine(last.time, from, plan.stop, horizon)))
    chart.timeScale().fitContent()

    return () => {
      // The chart may already be gone (range change / unmount).
      try {
        lines.forEach((l) => series.removePriceLine(l))
        chart.removeSeries(toTarget)
        chart.removeSeries(toStop)
      } catch {
        /* disposed with the chart */
      }
    }
    // livePrice is deliberately not a dependency: the lines are laid out when
    // the plan changes, not redrawn on every tick.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [planKey, loaded, range])

  const hasOverlay = (signals && signals.length > 0) || plan

  return (
    <div className="price-chart">
      <div className="chart-head">
        <div className="chart-live">
          {livePrice ? (
            <>
              <span className="live-dot" aria-hidden />
              <span className="live-tag">LIVE</span>
              <b>{livePrice.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</b>
            </>
          ) : (
            <span className="live-tag idle">No live price</span>
          )}
        </div>
        <div className="chart-ranges">
          {RANGES.map((r) => (
            <button
              key={r.label}
              className={r.label === range.label ? 'active' : ''}
              onClick={() => setRange(r)}
            >
              {r.label}
            </button>
          ))}
        </div>
      </div>
      <div ref={el} />
      {error && <p className="empty">{error}</p>}
      {hasOverlay && (
        <ul className="chart-legend">
          <li><i className="lg-buy" />BUY signal</li>
          <li><i className="lg-sell" />SELL signal</li>
          {plan && (
            <>
              <li><i className="lg-target" />Target · where the plan expects price to go</li>
              <li><i className="lg-stop" />Stop · where it is wrong</li>
            </>
          )}
        </ul>
      )}
    </div>
  )
}
