import { useEffect, useMemo, useState } from 'react'
import {
  api,
  type FnoContract,
  type FnoContracts,
  type FnoPlan,
  type FnoPlanResponse,
  type FnoSignal,
  type FnoUnderlying,
  type LadderRead,
  type Quote,
} from '../lib/api'
import { PriceChart, type PlanOverlay } from './PriceChart'
import { DataTable, type Column } from './DataTable'
import { Icon } from './Icon'
import { Banner } from './States'

interface StrikeRow {
  strike: number
  ce?: string
  pe?: string
  isAtm: boolean
}

/**
 * F&O tab: browse the real derivative contract master (futures +
 * option strike ladders per expiry) with a chart of the underlying.
 * Live premiums/OI need the Kite feed — surfaced honestly until then.
 */
export function FnoTab({ quotes }: { quotes: Record<string, Quote> }) {
  const [underlyings, setUnderlyings] = useState<FnoUnderlying[]>([])
  const [selected, setSelected] = useState('NIFTY')
  const [contracts, setContracts] = useState<FnoContracts | null>(null)
  const [expiry, setExpiry] = useState('')
  const [ladder, setLadder] = useState<LadderRead[] | null>(null)

  useEffect(() => {
    api.fnoUnderlyings().then(setUnderlyings).catch(console.error)
  }, [])

  useEffect(() => {
    setContracts(null)
    api
      .fnoContracts(selected)
      .then((c) => {
        setContracts(c)
        const expiries = Object.keys(c.options_by_expiry).sort()
        setExpiry(expiries[0] ?? '')
      })
      .catch(console.error)
  }, [selected])

  useEffect(() => {
    setLadder(null)
    api.fnoLadder(selected).then(setLadder).catch(() => setLadder([]))
  }, [selected])

  // Spot price: options are filed under "NIFTY" but the index streams as
  // "NIFTY 50", and SENSEX lives on BSE; stocks use their own name.
  const { exchange: spotExchange, symbol: spotSymbol } = spotRef(selected)
  const spot = quotes[`${spotExchange}:${spotSymbol}`]
  // Without a live price, centre the chain on the chart's last close so it
  // does not open on strikes thousands of points away.
  const [lastClose, setLastClose] = useState<number | null>(null)
  useEffect(() => setLastClose(null), [selected])
  const refPrice = spot?.ltp ?? lastClose

  // Buy/sell signals for this underlying, newest first.
  const [signals, setSignals] = useState<FnoSignal[]>([])
  useEffect(() => {
    let off = false
    setSignals([])
    const load = () =>
      api.fnoSignals(selected, 200).then((s) => !off && setSignals(s)).catch(() => {})
    load()
    const t = setInterval(load, 30_000)
    return () => {
      off = true
      clearInterval(t)
    }
  }, [selected])

  // Scenario: follow the latest signal, or pick a side to see its plan.
  const [scenario, setScenario] = useState<Scenario>('auto')
  const bias: 'bullish' | 'bearish' | null =
    scenario === 'bullish' || scenario === 'bearish'
      ? scenario
      : scenario === 'auto' && signals.length > 0
        ? (signals[0].bias === 'BULLISH' ? 'bullish' : 'bearish')
        : null

  const [planResp, setPlanResp] = useState<FnoPlanResponse | null>(null)
  useEffect(() => {
    setPlanResp(null)
    if (!bias) return
    let off = false
    const load = () =>
      api
        .fnoPlan(selected, bias)
        .then((r) => !off && setPlanResp(r))
        .catch(() => !off && setPlanResp({ available: false, reason: 'Plan unavailable right now' }))
    load()
    const t = setInterval(load, 10_000)
    return () => {
      off = true
      clearInterval(t)
    }
  }, [selected, bias])

  const plan: FnoPlan | null = planResp?.available ? planResp.plan : null
  const overlay: PlanOverlay | null =
    plan && plan.target_underlying > 0
      ? {
          bullish: plan.bias === 'BULLISH',
          target: plan.target_underlying,
          stop: plan.stop_underlying,
          breakeven: plan.priced ? plan.breakeven_at_expiry : undefined,
        }
      : null
  const marks = useMemo(
    () => signals.map((g) => ({ time: Date.parse(g.created_at) / 1000, bias: g.bias, score: g.score })),
    [signals],
  )

  const chain: StrikeRow[] = useMemo(() => {
    if (!contracts || !expiry) return []
    const rows = contracts.options_by_expiry[expiry] ?? []
    const byStrike = new Map<number, { ce?: string; pe?: string }>()
    for (const c of rows) {
      const e = byStrike.get(c.strike ?? 0) ?? {}
      if (c.kind === 'CE') e.ce = c.symbol
      else e.pe = c.symbol
      byStrike.set(c.strike ?? 0, e)
    }
    let strikes = [...byStrike.entries()].sort((a, b) => a[0] - b[0])
    // trim to ±12 strikes around spot when we know it
    let atm = -1
    if (refPrice) {
      atm = 0
      for (let i = 1; i < strikes.length; i++) {
        if (Math.abs(strikes[i][0] - refPrice) < Math.abs(strikes[atm][0] - refPrice)) atm = i
      }
      if (strikes.length > 25) {
        const lo = Math.max(0, atm - 12)
        strikes = strikes.slice(lo, atm + 13)
        atm -= lo
      }
    }
    return strikes.map(([strike, e], i) => ({ strike, ce: e.ce, pe: e.pe, isAtm: i === atm }))
  }, [contracts, expiry, refPrice])

  const expiries = contracts ? Object.keys(contracts.options_by_expiry).sort() : []

  const spotChg = spot?.previous_close ? ((spot.ltp - spot.previous_close) / spot.previous_close) * 100 : null

  return (
    <section>
      <div className="toolbar">
        <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
          <label className="select-field">
            <span>Underlying</span>
            <select value={selected} onChange={(e) => setSelected(e.target.value)}>
              {underlyings.map((u) => (
                <option key={u.underlying} value={u.underlying}>
                  {u.underlying} ({u.options} opts)
                </option>
              ))}
            </select>
            <Icon name="chevron" size={14} />
          </label>
          {spot && (
            <div className="spot">
              <span>SPOT</span>
              <b>₹{spot.ltp.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</b>
              {spotChg != null && (
                <span className={spotChg >= 0 ? 'up' : 'down'}>
                  {spotChg >= 0 ? '+' : ''}
                  {spotChg.toFixed(2)}%
                </span>
              )}
            </div>
          )}
        </div>
      </div>

      <LadderTotals read={ladder?.find((l) => l.expiry === expiry)} loading={ladder === null} />

      <div className="panel">
        <div className="panel-head">
          <h3>{spotSymbol} · price history</h3>
        </div>
        <PriceChart
          symbol={spotSymbol}
          exchange={spotExchange}
          livePrice={spot?.ltp}
          signals={marks}
          plan={overlay}
          onLastClose={setLastClose}
        />
        <ScenarioBar scenario={scenario} onChange={setScenario} latest={signals[0]?.bias} />
        {scenario !== 'off' && <PlanPanel bias={bias} resp={planResp} plan={plan} />}
      </div>

      <div className="derivs">
        <div>
          <h3 className="sub-heading">Futures</h3>
          {!contracts ? (
            <p className="empty">Loading contracts…</p>
          ) : (
            <DataTable
              columns={futuresColumns}
              rows={contracts.futures}
              rowKey={(f) => f.symbol}
              maxHeight="30vh"
              emptyTitle="No futures"
              emptyMessage="No futures contracts for this underlying."
            />
          )}
          <Banner tone="info" icon="plug">
            Live premiums need the Kite feed. Strikes, expiries and lot sizes are live from the exchange
            contract master; premiums, OI and IV stream in once Kite Connect (₹500/mo) is enabled.
          </Banner>
        </div>

        <div>
          <div className="chain-head">
            <h3 className="sub-heading">Option chain</h3>
            {expiries.length > 0 && (
              <label className="select-field">
                <span>Expiry</span>
                <select value={expiry} onChange={(e) => setExpiry(e.target.value)}>
                  {expiries.map((e) => (
                    <option key={e} value={e}>
                      {e}
                    </option>
                  ))}
                </select>
                <Icon name="chevron" size={14} />
              </label>
            )}
          </div>
          {chain.length === 0 ? (
            <p className="empty">No option contracts for this underlying.</p>
          ) : (
            <>
              <DataTable
                className="chain"
                columns={chainColumns}
                rows={chain}
                rowKey={(r) => String(r.strike)}
                rowClassName={(r) => (r.isAtm ? 'atm' : undefined)}
                maxHeight="55vh"
              />
              <p className="atm-note">
                <span className="atm-swatch" />
                At the money: strike nearest {spot ? 'the live price' : 'the last close (no live price yet)'}
              </p>
            </>
          )}
        </div>
      </div>
    </section>
  )
}

const futuresColumns: Column<FnoContract>[] = [
  { key: 'contract', header: 'Contract', render: (f) => <span className="sym">{f.symbol}</span> },
  { key: 'expiry', header: 'Expiry', render: (f) => <span className="num-muted">{f.expiry}</span> },
  { key: 'lot', header: 'Lot', align: 'right', render: (f) => <span className="num-muted">{f.lot_size}</span> },
  { key: 'price', header: 'Price', align: 'right', render: () => <span className="empty">Kite feed</span> },
]

const chainColumns: Column<StrikeRow>[] = [
  { key: 'ce', header: 'Call (CE)', render: (r) => r.ce ?? '—' },
  {
    key: 'strike',
    header: 'Strike',
    align: 'center',
    width: '120px',
    render: (r) => <b>{r.strike.toLocaleString('en-IN')}</b>,
  },
  { key: 'pe', header: 'Put (PE)', align: 'right', render: (r) => r.pe ?? '—' },
]

const crore = (n: number) =>
  n >= 1e7 ? `${(n / 1e7).toFixed(2)} Cr` : n >= 1e5 ? `${(n / 1e5).toFixed(1)} L` : n.toLocaleString('en-IN')

/** Call vs put open interest across the strikes we watch for one expiry. */
function LadderTotals({ read, loading }: { read?: LadderRead; loading: boolean }) {
  if (loading) {
    return (
      <div className="tile-row">
        {[0, 1, 2, 3, 4].map((i) => (
          <div key={i} className="tile">
            <span className="skeleton-bar" style={{ width: '50%' }} />
            <span className="skeleton-bar" style={{ width: '70%', height: 24 }} />
          </div>
        ))}
      </div>
    )
  }
  if (!read) {
    return (
      <Banner tone="info" icon="plug">
        No open-interest totals for this expiry yet. Strike-ladder totals stream in with the live Kite
        feed.
      </Banner>
    )
  }
  const total = read.call_oi + read.put_oi
  const callShare = total ? (read.call_oi / total) * 100 : 50
  return (
    <>
      <div className="tile-row five">
        <div className="tile">
          <span className="tile-label">Total call OI</span>
          <b className="tile-value down">{crore(read.call_oi)}</b>
          <span className="tile-sub">holdings betting up</span>
        </div>
        <div className="tile">
          <span className="tile-label">Total put OI</span>
          <b className="tile-value up">{crore(read.put_oi)}</b>
          <span className="tile-sub">holdings betting down</span>
        </div>
        <div className="tile">
          <span className="tile-label">Put / call ratio</span>
          <b className="tile-value">{read.put_call_ratio.toFixed(2)}</b>
          <span className="tile-sub">{read.put_call_ratio >= 1 ? 'more puts than calls' : 'more calls than puts'}</span>
        </div>
        <div className="tile">
          <span className="tile-label">Call wall</span>
          <b className="tile-value">{read.max_call_strike ? read.max_call_strike.toLocaleString('en-IN') : '—'}</b>
          <span className="tile-sub">most call holdings · resistance</span>
        </div>
        <div className="tile">
          <span className="tile-label">Put wall</span>
          <b className="tile-value">{read.max_put_strike ? read.max_put_strike.toLocaleString('en-IN') : '—'}</b>
          <span className="tile-sub">most put holdings · support</span>
        </div>
      </div>
      <div className="oi-balance" title="Call vs put open interest">
        <span className="oi-call" style={{ width: `${callShare}%` }} />
        <span className="oi-put" style={{ width: `${100 - callShare}%` }} />
      </div>
      <Banner tone="info">
        Totals cover the {read.strikes} strikes around spot that we watch, not the full ladder, so the
        walls and ratio are a partial read.
      </Banner>
    </>
  )
}


type Scenario = 'auto' | 'bullish' | 'bearish' | 'off'

const SPOTS: Record<string, { exchange: 'NSE' | 'BSE'; symbol: string }> = {
  NIFTY: { exchange: 'NSE', symbol: 'NIFTY 50' },
  BANKNIFTY: { exchange: 'NSE', symbol: 'NIFTY BANK' },
  FINNIFTY: { exchange: 'NSE', symbol: 'NIFTY FIN SERVICE' },
  SENSEX: { exchange: 'BSE', symbol: 'SENSEX' },
}

function spotRef(underlying: string) {
  return SPOTS[underlying] ?? { exchange: 'NSE' as const, symbol: underlying }
}

const inr = (n: number) => `₹${n.toLocaleString('en-IN', { maximumFractionDigits: 2 })}`
const pts = (n: number) => n.toLocaleString('en-IN', { maximumFractionDigits: 0 })

/** Choose which way to read the market: follow the signals or force a side. */
function ScenarioBar({
  scenario,
  onChange,
  latest,
}: {
  scenario: Scenario
  onChange: (s: Scenario) => void
  latest?: 'BULLISH' | 'BEARISH'
}) {
  const opts: { key: Scenario; label: string }[] = [
    { key: 'auto', label: latest ? `Follow signal (${latest === 'BULLISH' ? 'buy' : 'sell'})` : 'Follow signal' },
    { key: 'bullish', label: 'If it rises' },
    { key: 'bearish', label: 'If it falls' },
    { key: 'off', label: 'Hide plan' },
  ]
  return (
    <div className="scenario-bar" role="group" aria-label="Trade plan scenario">
      <span>Trade plan</span>
      <div className="chart-ranges">
        {opts.map((o) => (
          <button key={o.key} className={o.key === scenario ? 'active' : ''} onClick={() => onChange(o.key)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}

/** The plan in rupees: what to buy, what it costs, what it can make or lose. */
function PlanPanel({
  bias,
  resp,
  plan,
}: {
  bias: 'bullish' | 'bearish' | null
  resp: FnoPlanResponse | null
  plan: FnoPlan | null
}) {
  if (!bias) {
    return (
      <Banner tone="info" icon="plug">
        No buy or sell signal yet for this underlying. Pick “If it rises” or “If it falls” to see a plan for
        that scenario.
      </Banner>
    )
  }
  if (!resp) return <p className="empty">Working out the plan…</p>
  if (!resp.available) {
    return (
      <Banner tone="info" icon="plug">
        {resp.reason}. Plans need a live price for the underlying.
      </Banner>
    )
  }
  if (!plan) return null

  const buy = plan.bias === 'BULLISH'
  return (
    <div className="plan">
      <div className="plan-head">
        <span className={`plan-verdict ${plan.verdict === 'TAKE' ? 'take' : 'skip'}`}>
          {plan.verdict === 'TAKE' ? (buy ? 'BUY' : 'BUY PUT') : 'SKIP'}
        </span>
        <b className="sym">{plan.contract}</b>
        <span className="num-muted">
          {plan.kind === 'CE' ? 'call' : 'put'} · strike {pts(plan.strike)} · expires {plan.expiry} ({plan.days_to_expiry}d) · lot {plan.lot_size}
        </span>
      </div>

      {plan.priced ? (
        <div className="tile-row five">
          <div className="tile">
            <span className="tile-label">Buy at</span>
            <b className="tile-value">{inr(plan.entry)}</b>
            <span className="tile-sub">{inr(plan.cost_per_lot)} per lot · the most you can lose</span>
          </div>
          <div className="tile">
            <span className="tile-label">Target</span>
            <b className="tile-value up">{pts(plan.target_underlying)}</b>
            <span className="tile-sub">option ≈ {inr(plan.target_premium)}</span>
          </div>
          <div className="tile">
            <span className="tile-label">Profit at target</span>
            <b className="tile-value up">+{inr(plan.profit_per_lot)}</b>
            <span className="tile-sub">per lot · +{plan.return_at_target.toFixed(0)}%</span>
          </div>
          <div className="tile">
            <span className="tile-label">Stop</span>
            <b className="tile-value down">{pts(plan.stop_underlying)}</b>
            <span className="tile-sub">exit if option falls to {inr(plan.stop_premium)}</span>
          </div>
          <div className="tile">
            <span className="tile-label">Loss at stop</span>
            <b className="tile-value down">−{inr(plan.loss_per_lot)}</b>
            <span className="tile-sub">per lot · reward {plan.reward_risk.toFixed(1)}× risk</span>
          </div>
        </div>
      ) : (
        <Banner tone="info" icon="plug">
          Direction and levels only: target {pts(plan.target_underlying)}, stop {pts(plan.stop_underlying)}. The
          option’s live price, cost and profit need the Kite feed.
        </Banner>
      )}

      <ul className="plan-reasons">
        {plan.reasons.map((r) => (
          <li key={r}>{r}</li>
        ))}
      </ul>
      <p className="plan-caveat">{plan.caveat}</p>
    </div>
  )
}
