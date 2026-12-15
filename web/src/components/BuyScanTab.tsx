import { useCallback, useEffect, useState } from 'react'
import { api, type ScanPick, type ScanResponse } from '../lib/api'
import { DataTable, type Column } from './DataTable'
import { Icon } from './Icon'
import { Banner, EmptyState } from './States'

/** Buy Signals tab: the EOD scanner's ranked "pullback in an uptrend"
 *  picks — strong stocks that just dipped while selling pressure fades.
 *  Refreshed once per trading day by the scanner worker. */
export function BuyScanTab() {
  const [scan, setScan] = useState<ScanResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    setLoading(true)
    setError('')
    api
      .latestScan()
      .then(setScan)
      .catch(() => setError('Could not load scan results'))
      .finally(() => setLoading(false))
  }, [])

  useEffect(load, [load])

  // A scan older than a long weekend is not "today's picks".
  const scanAge = scan?.scan_date ? daysSince(scan.scan_date) : 0
  const stale = scanAge > 4

  return (
    <section>
      <div className="heading-row">
        <h2>Buy Signals</h2>
        <span className="count">
          {loading
            ? 'loading…'
            : error
              ? 'load failed'
              : scan?.scan_date
                ? `${scan.picks.length} picks · scanned ${scan.scan_date}${stale ? ` (${scanAge} days ago)` : ''}`
                : 'no scan yet'}
        </span>
      </div>
      <Banner>
        Strong stocks in an uptrend that just pulled back while selling volume dries up — ranked by
        bounce-back score. Picks with F&amp;O contracts show a call: nearest expiry with about ten
        days left, strike near price. Not investment advice; diversify across picks.
      </Banner>

      {stale && !error && (
        <Banner tone="error">
          These picks are {scanAge} days old (scanned {scan?.scan_date}) and may no longer apply. The scanner
          has not run since; it needs to run after each market close.
        </Banner>
      )}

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
        <EmptyState icon="alert" title="Scan results unavailable">
          The scan service did not respond. Check your connection and try again.
        </EmptyState>
      ) : (
        <DataTable
          columns={columns}
          rows={scan?.picks ?? []}
          rowKey={(p) => p.symbol}
          rowClassName={() => 'signal-row'}
          loading={loading}
          emptyTitle="No picks yet"
          emptyMessage="The scanner runs after market close. Results appear here once a scan qualifies stocks."
          emptyIcon="inbox"
          maxHeight="65vh"
        />
      )}

      {scan?.scan_date && !error && (
        <p className="foot-note">
          <Icon name="clock" size={13} />
          Scanner runs once after market close.
        </p>
      )}
    </section>
  )
}

/** Whole days from an ISO date (YYYY-MM-DD) to today's date in India. */
function daysSince(isoDate: string): number {
  const ist = new Date(Date.now() + 5.5 * 3600 * 1000)
  const today = Date.UTC(ist.getUTCFullYear(), ist.getUTCMonth(), ist.getUTCDate())
  const [y, m, d] = isoDate.split('-').map(Number)
  return Math.round((today - Date.UTC(y, m - 1, d)) / 86_400_000)
}

const rupees = (n: number) => `₹${Math.round(n).toLocaleString('en-IN')}`

/** The call that goes with a pick, with the real rupee cost of one lot
 *  when the live feed prices it. */
function OptionLine({ pick }: { pick: ScanPick }) {
  const o = pick.option
  if (!o) return <span className="num-muted">No F&amp;O contracts</span>
  return (
    <span className="option-line">
      <b className="option-name">
        {pick.symbol} {o.strike.toLocaleString('en-IN')} {o.kind}
      </b>
      <span className="num-muted">
        {o.expiry} · {o.days_to_expiry} days · lot {o.lot_size}
      </span>
      {o.priced && o.premium != null && o.cost_per_lot != null ? (
        <span className="option-cost">
          <span className="num-muted">
            ₹{o.premium.toFixed(2)} × {o.lot_size}
          </span>
          <b>{rupees(o.cost_per_lot)}</b>
        </span>
      ) : (
        <span className="option-cost unpriced">
          <Icon name="plug" size={12} />
          Cost needs live feed
        </span>
      )}
    </span>
  )
}

const columns: Column<ScanPick>[] = [
  {
    key: 'rank',
    header: '#',
    mobile: 'hide',
    render: (p) => <span className="num-muted">{p.rank}</span>,
  },
  {
    key: 'stock',
    header: 'Stock',
    render: (p) => <span className="stock-symbol">{p.symbol}</span>,
  },
  {
    key: 'score',
    header: 'Score',
    align: 'right',
    render: (p) => (
      <span className={`chg-pill ${p.score >= 60 ? 'up' : ''}`}>
        {p.score.toFixed(0)}/100
      </span>
    ),
  },
  {
    key: 'close',
    header: 'Close (₹)',
    align: 'right',
    render: (p) => (
      <span className="price-text">
        ₹{p.close.toLocaleString('en-IN', { minimumFractionDigits: 2 })}
      </span>
    ),
  },
  {
    key: 'pullback',
    header: 'Pullback',
    align: 'right',
    render: (p) => (
      <span className="num-muted">
        {p.metrics.pullback_pct != null ? `−${p.metrics.pullback_pct.toFixed(1)}%` : '—'}
      </span>
    ),
  },
  {
    key: 'rsi2',
    header: 'RSI(2)',
    align: 'right',
    render: (p) => (
      <span className="num-muted">
        {p.metrics.rsi2 != null ? p.metrics.rsi2.toFixed(0) : '—'}
      </span>
    ),
  },
  {
    key: 'option',
    header: 'Option idea',
    mobile: 'full',
    render: (p) => <OptionLine pick={p} />,
  },
  {
    key: 'reasons',
    header: 'Why it qualifies',
    mobile: 'full',
    render: (p) => (
      <span className="reasons-cell">
        {p.reasons.map((r) => (
          <span key={r} className="reason-chip">
            {r}
          </span>
        ))}
      </span>
    ),
  },
]
