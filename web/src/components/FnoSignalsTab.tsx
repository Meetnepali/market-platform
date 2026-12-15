import { useCallback, useEffect, useMemo, useState } from 'react'
import { api, type FnoSignal, type FnoSignalType, type FnoUnderlying } from '../lib/api'
import { DataTable, type Column } from './DataTable'
import { Icon } from './Icon'
import { Banner, EmptyState } from './States'

type BiasFilter = 'ALL' | 'BULLISH' | 'BEARISH'

const READ: Record<FnoSignalType, { label: string; tone: 'up' | 'down' }> = {
  NEW_BUYERS: { label: 'New buyers', tone: 'up' },
  NEW_SELLERS: { label: 'New sellers', tone: 'down' },
  SELLERS_EXITING: { label: 'Sellers exiting', tone: 'up' },
  BUYERS_EXITING: { label: 'Buyers exiting', tone: 'down' },
}

const pct = (v?: number) => (v == null ? '—' : `${v >= 0 ? '+' : ''}${v.toFixed(1)}%`)

/** F&O signals: today's price-vs-open-interest reads, newest first.
 *  Strong reads need rising holdings; the weak ones are exits. */
export function FnoSignalsTab() {
  const [underlyings, setUnderlyings] = useState<FnoUnderlying[]>([])
  const [underlying, setUnderlying] = useState('')
  const [bias, setBias] = useState<BiasFilter>('ALL')
  const [signals, setSignals] = useState<FnoSignal[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    api.fnoUnderlyings().then(setUnderlyings).catch(console.error)
  }, [])

  const load = useCallback(() => {
    setLoading(true)
    setError('')
    api
      .fnoSignals(underlying)
      .then(setSignals)
      .catch(() => setError('Could not load F&O signals'))
      .finally(() => setLoading(false))
  }, [underlying])

  useEffect(load, [load])

  const shown = useMemo(
    () => (bias === 'ALL' ? signals : signals.filter((s) => s.bias === bias)),
    [signals, bias],
  )
  const count = (t: FnoSignalType) => signals.filter((s) => s.signal_type === t).length

  return (
    <section>
      <div className="heading-row">
        <div className="heading-stack">
          <h2>F&amp;O signals</h2>
          <span className="count left">Price move crossed with open interest</span>
        </div>
        <div className="toolbar-inline">
          <div className="segmented" role="group" aria-label="Bias">
            {(['ALL', 'BULLISH', 'BEARISH'] as const).map((b) => (
              <button key={b} type="button" className={bias === b ? 'active' : ''} onClick={() => setBias(b)}>
                {b === 'ALL' ? 'All' : b === 'BULLISH' ? 'Up' : 'Down'}
              </button>
            ))}
          </div>
          <label className="select-field">
            <span>Underlying</span>
            <select value={underlying} onChange={(e) => setUnderlying(e.target.value)}>
              <option value="">All</option>
              {underlyings.map((u) => (
                <option key={u.underlying} value={u.underlying}>
                  {u.underlying}
                </option>
              ))}
            </select>
            <Icon name="chevron" size={14} />
          </label>
        </div>
      </div>

      <div className="tile-row">
        <Tile label="New buyers" value={count('NEW_BUYERS')} sub="price up, holdings rising" tone="up" />
        <Tile label="New sellers" value={count('NEW_SELLERS')} sub="price down, holdings rising" tone="down" />
        <Tile label="Exits" value={count('SELLERS_EXITING') + count('BUYERS_EXITING')} sub="old positions closing" />
        <Tile label="Signals" value={signals.length} sub="latest reads" />
      </div>

      {error && (
        <Banner
          tone="error"
          action={
            <button type="button" onClick={load}>
              Retry
            </button>
          }
        >
          {error}
        </Banner>
      )}

      {error ? (
        <EmptyState icon="alert" title="Signals unavailable">
          The signal service did not respond. Check your connection and try again.
        </EmptyState>
      ) : (
        <DataTable
          columns={columns}
          rows={shown}
          rowKey={(s) => s.id}
          rowClassName={() => 'signal-row'}
          loading={loading}
          emptyIcon="plug"
          emptyTitle="No F&O signals yet"
          emptyMessage="Signals need open interest, which only streams over the live Kite feed. Once it is on, buildup reads appear here as they happen."
          maxHeight="60vh"
        />
      )}

      <p className="foot-note">
        <Icon name="info" size={13} />
        Open interest and option prices arrive only over the live Kite feed. Strong reads need rising
        holdings; weak reads are exits.
      </p>
    </section>
  )
}

function Tile({ label, value, sub, tone }: { label: string; value: number; sub: string; tone?: 'up' | 'down' }) {
  return (
    <div className="tile">
      <span className="tile-label">{label}</span>
      <b className={`tile-value ${tone ?? ''}`}>{value}</b>
      <span className="tile-sub">{sub}</span>
    </div>
  )
}

const columns: Column<FnoSignal>[] = [
  {
    key: 'contract',
    header: 'Contract',
    render: (s) => (
      <span className="stack">
        <span className="stock-symbol">{s.symbol}</span>
        <span className="num-muted">{s.underlying}</span>
      </span>
    ),
  },
  {
    key: 'read',
    header: 'Read',
    render: (s) => {
      const r = READ[s.signal_type]
      return <span className={`chg-pill ${r.tone}`}>{r.label}</span>
    },
  },
  {
    key: 'score',
    header: 'Score',
    render: (s) => (
      <span className="score-cell">
        <span className="score-track">
          <span
            className={`score-fill ${s.bias === 'BULLISH' ? 'up' : 'down'}`}
            style={{ width: `${Math.min(100, Math.max(0, s.score))}%` }}
          />
        </span>
        <b>{s.score.toFixed(0)}</b>
      </span>
    ),
  },
  {
    key: 'price',
    header: 'Price',
    align: 'right',
    render: (s) => (
      <span className="price-text">
        {s.price ? `₹${s.price.toLocaleString('en-IN', { minimumFractionDigits: 2 })}` : '—'}
      </span>
    ),
  },
  {
    key: 'pchg',
    header: 'Price chg',
    align: 'right',
    mobile: 'hide',
    render: (s) => {
      const v = s.metrics?.premium_change_percent ?? s.metrics?.underlying_change_percent
      return <span className={v == null ? 'num-muted' : v >= 0 ? 'up' : 'down'}>{pct(v)}</span>
    },
  },
  {
    key: 'oichg',
    header: 'OI chg',
    align: 'right',
    label: 'OI chg',
    render: (s) => <span className="num-muted">{pct(s.metrics?.oi_change_percent)}</span>,
  },
  {
    key: 'days',
    header: 'Days',
    align: 'right',
    mobile: 'hide',
    render: (s) => <span className="num-muted">{s.metrics?.days_to_expiry ?? '—'}</span>,
  },
  {
    key: 'why',
    header: 'Why',
    mobile: 'full',
    render: (s) => <span className="why-text">{(s.reasons ?? []).join(' · ')}</span>,
  },
]
