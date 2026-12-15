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
                ? `${scan.picks.length} picks · scanned ${scan.scan_date}`
                : 'no scan yet'}
        </span>
      </div>
      <Banner>
        Strong stocks in an uptrend that just pulled back while selling volume dries up — ranked by
        bounce-back score. Not investment advice; diversify across picks.
      </Banner>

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
