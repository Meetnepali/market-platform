import { memo, useEffect, useMemo, useRef, useState } from 'react'
import type { Session } from '@supabase/supabase-js'
import { supabase } from './lib/supabase'
import { api, type Quote, type Signal } from './lib/api'
import { useSignals } from './hooks/useSignals'
import { useQuotes } from './hooks/useQuotes'
import { StockDetail } from './components/StockDetail'
import { FnoTab } from './components/FnoTab'
import { FnoSignalsTab } from './components/FnoSignalsTab'
import { BuyScanTab } from './components/BuyScanTab'
import { DataTable, type Column } from './components/DataTable'
import { Icon } from './components/Icon'
import { Banner, EmptyState } from './components/States'

const ALL = ['*'] // stream every stock the backend tracks
const ALLOWED_EMAIL = 'meetnepali922@gmail.com'

export default function App() {
  const [session, setSession] = useState<Session | null>(null)

  useEffect(() => {
    supabase.auth.getSession().then(({ data }) => setSession(data.session))
    const { data: sub } = supabase.auth.onAuthStateChange((_e, s) => setSession(s))
    return () => sub.subscription.unsubscribe()
  }, [])

  // Belt and braces on top of the DB-side signup trigger: any session that
  // isn't the allowed account gets dropped immediately.
  useEffect(() => {
    if (session && session.user.email !== ALLOWED_EMAIL) supabase.auth.signOut()
  }, [session])

  if (!session || session.user.email !== ALLOWED_EMAIL) return <SignIn />
  return <Dashboard email={session.user.email ?? ''} />
}

function SignIn() {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const signIn = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setBusy(true)
    const { error } = await supabase.auth.signInWithPassword({ email, password })
    setBusy(false)
    if (error) setError('Invalid email or password')
  }

  return (
    <main className="signin">
      <section className="signin-statement">
        <div className="brand">
          <span className="logo-mark">
            <Icon name="trending-up" size={18} />
          </span>
          <h1>Market Platform</h1>
        </div>
        <div>
          <h2>
            NSE and BSE,
            <br />
            streaming live.
          </h2>
          <p>
            Quotes for every tracked stock, index and F&amp;O underlying, plus end-of-day buy scans ranked by score.
          </p>
        </div>
        <div className="signin-trace" aria-hidden>
          <svg viewBox="0 0 648 110" preserveAspectRatio="none">
            <line x1="0" y1="100" x2="648" y2="100" stroke="#2a3644" strokeDasharray="4 4" />
            <polyline
              fill="none"
              stroke="#4c8dff"
              strokeWidth="2"
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
              points="0,100 50,88 100,94 150,70 200,76 250,52 300,60 350,40 400,52 450,30 500,38 550,16 600,24 648,6"
            />
          </svg>
        </div>
        <div className="readouts">
          <div>
            <span>NIFTY 50</span>
            <b>24,318.55</b>
          </div>
          <div>
            <span>SENSEX</span>
            <b>79,845.60</b>
          </div>
          <div>
            <span>TRACKED</span>
            <b>2,184</b>
          </div>
        </div>
      </section>

      <section className="signin-form-wrap">
        <div className="signin-card">
          <h2>Sign in</h2>
          <p>Private workspace. Access is limited to the account owner.</p>
          <form onSubmit={signIn}>
            <label className="field">
              <span>Email</span>
              <span className="input-wrap">
                <Icon name="mail" />
                <input
                  type="email"
                  required
                  autoComplete="email"
                  placeholder="you@example.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                />
              </span>
            </label>
            <label className="field">
              <span>Password</span>
              <span className="input-wrap">
                <Icon name="lock" />
                <input
                  type="password"
                  required
                  autoComplete="current-password"
                  placeholder="••••••••"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </span>
            </label>
            <button type="submit" className="btn-primary" disabled={busy}>
              {busy ? 'Signing in…' : 'Sign in'}
            </button>
            {error && (
              <p className="error-msg" role="alert">
                <Icon name="alert" size={14} />
                {error}
              </p>
            )}
          </form>
        </div>
      </section>
    </main>
  )
}

const MAX_ROWS = 300

// Two top-level sections. Equity holds everything stock-related as
// sub-tabs; F&O is self-contained (underlying picker, chain, futures).
type Section = 'equity' | 'fno'
type EquityTab = 'watchlist' | 'buy' | 'sell' | 'stats'

const SECTIONS: { key: Section; label: string }[] = [
  { key: 'equity', label: 'Equity' },
  { key: 'fno', label: 'F&O' },
]

const EQUITY_TABS: { key: EquityTab; label: string }[] = [
  { key: 'watchlist', label: 'Watchlist' },
  { key: 'buy', label: 'Buy Signals' },
  { key: 'sell', label: 'Sell Signals' },
  { key: 'stats', label: 'Weekly Stats' },
]

const INDICES = ['NIFTY 50', 'NIFTY BANK', 'NIFTY IT', 'NIFTY FIN SERVICE', 'SENSEX']

function Dashboard({ email }: { email: string }) {
  const [symbolById, setSymbolById] = useState<Record<number, string>>({})
  useEffect(() => {
    api
      .instruments()
      .then((list) =>
        setSymbolById(Object.fromEntries(list.map((i) => [i.id, i.symbol]))),
      )
      .catch(console.error)
  }, [])

  const quotes = useQuotes(ALL)
  const signals = useSignals(symbolById)
  const [section, setSection] = useState<Section>('equity')
  const [equityTab, setEquityTab] = useState<EquityTab>('watchlist')
  const [fnoTab, setFnoTab] = useState<'signals' | 'contracts'>('signals')

  const buySignals = useMemo(
    () => signals.filter((s) => s.signal_type.startsWith('BUY')),
    [signals],
  )
  const sellSignals = useMemo(
    () => signals.filter((s) => s.signal_type.startsWith('SELL')),
    [signals],
  )

  return (
    <>
      <header className="app-header">
        <div className="brand">
          <span className="logo-mark">
            <Icon name="trending-up" size={16} />
          </span>
          <h1>Market Platform</h1>
          <span className="live-badge">
            <span className="live-dot" aria-hidden />
            LIVE
          </span>
        </div>
        <div className="user-nav">
          <span className="who">{email}</span>
          <button className="btn-signout" onClick={() => supabase.auth.signOut()}>
            Sign out
          </button>
        </div>
      </header>

      <IndicesStrip quotes={quotes} />

      {/* Primary section switch: Equity vs F&O — two distinct worlds,
          each with its own instruments, own analysis, own workflow. */}
      <nav className="section-nav">
        {SECTIONS.map((s) => (
          <button
            key={s.key}
            className={section === s.key ? 'section-tab active' : 'section-tab'}
            onClick={() => setSection(s.key)}
          >
            {s.label}
            {s.key === 'equity' && buySignals.length + sellSignals.length > 0 && (
              <span className="pill">{buySignals.length + sellSignals.length}</span>
            )}
          </button>
        ))}
      </nav>

      <main className="content">
        {section === 'equity' && (
          <>
            <nav className="tabs">
              {EQUITY_TABS.map((t) => (
                <button
                  key={t.key}
                  className={equityTab === t.key ? 'tab active' : 'tab'}
                  onClick={() => setEquityTab(t.key)}
                >
                  {t.label}
                  {t.key === 'buy' && buySignals.length > 0 && (
                    <span className="pill buy-pill">{buySignals.length}</span>
                  )}
                  {t.key === 'sell' && sellSignals.length > 0 && (
                    <span className="pill sell-pill">{sellSignals.length}</span>
                  )}
                </button>
              ))}
            </nav>

            {equityTab === 'watchlist' && <MarketTab quotes={quotes} />}
            {equityTab === 'buy' && <BuyScanTab />}
            {equityTab === 'sell' && (
              <SignalTab
                title="Sell Signals"
                hint="Stocks up ≥20% over the last week — overbought, consider booking profit."
                signals={sellSignals}
                tone="down"
              />
            )}
            {equityTab === 'stats' && <StatsTab quotes={quotes} />}
          </>
        )}

        {section === 'fno' && (
          <>
            <nav className="tabs">
              {(['signals', 'contracts'] as const).map((t) => (
                <button
                  key={t}
                  className={fnoTab === t ? 'tab active' : 'tab'}
                  onClick={() => setFnoTab(t)}
                >
                  {t === 'signals' ? 'Signals' : 'Contracts'}
                </button>
              ))}
            </nav>
            {fnoTab === 'signals' ? <FnoSignalsTab /> : <FnoTab quotes={quotes} />}
          </>
        )}
      </main>
    </>
  )
}

/* ── Indices strip (always visible) ───────────────────────────────── */

function IndicesStrip({ quotes }: { quotes: Record<string, Quote> }) {
  const available = INDICES.map((sym) => {
    const q = quotes[`NSE:${sym}`] ?? quotes[`BSE:${sym}`]
    return q ? { sym, q } : null
  }).filter(Boolean) as { sym: string; q: Quote }[]

  if (available.length === 0) return null
  return (
    <div className="indices-strip">
      {available.map(({ sym, q }) => {
        const chg = q.previous_close
          ? ((q.ltp - q.previous_close) / q.previous_close) * 100
          : 0
        return (
          <div key={sym} className="index-card">
            <span className="index-name">{sym}</span>
            <span className="index-reading">
              <b>{q.ltp.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</b>
              <span className={chg >= 0 ? 'up' : 'down'}>
                {chg >= 0 ? '+' : ''}
                {chg.toFixed(2)}%
              </span>
            </span>
          </div>
        )
      })}
    </div>
  )
}

/* ── Market tab (the streaming watchlist) ─────────────────────────── */

function MarketTab({ quotes }: { quotes: Record<string, Quote> }) {
  const [search, setSearch] = useState('')
  const [sortBy, setSortBy] = useState<'symbol' | 'change' | 'week'>('change')
  const [selected, setSelected] = useState<Quote | null>(null)

  const rows = useMemo(() => {
    const q = Object.values(quotes)
    const needle = search.trim().toUpperCase()
    const filtered = needle ? q.filter((x) => x.instrument.includes(needle)) : q
    filtered.sort((a, b) =>
      sortBy === 'symbol'
        ? a.instrument.localeCompare(b.instrument)
        : sortBy === 'week'
          ? weekPct(b) - weekPct(a)
          : changePct(b) - changePct(a),
    )
    return filtered
  }, [quotes, search, sortBy])

  const visible = rows.slice(0, MAX_ROWS)

  const waiting = Object.keys(quotes).length === 0

  return (
    <section>
      <div className="heading-row">
        <h2>Live Watchlist</h2>
        <span className="count">
          {waiting
            ? 'connecting to feed…'
            : `${rows.length.toLocaleString('en-IN')} stocks streaming${rows.length > MAX_ROWS ? ` · showing top ${MAX_ROWS}` : ''}`}
        </span>
      </div>

      <div className="toolbar">
        <div className="search-box">
          <Icon name="search" size={15} />
          <input
            type="search"
            placeholder="Search symbol, e.g. RELIANCE, TCS"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        <div className="filter-group">
          <button
            className={`filter-btn ${sortBy === 'change' ? 'active' : ''}`}
            onClick={() => setSortBy('change')}
          >
            Day Movers
          </button>
          <button
            className={`filter-btn ${sortBy === 'week' ? 'active' : ''}`}
            onClick={() => setSortBy('week')}
          >
            1W Movers
          </button>
          <button
            className={`filter-btn ${sortBy === 'symbol' ? 'active' : ''}`}
            onClick={() => setSortBy('symbol')}
          >
            A–Z
          </button>
        </div>
      </div>

      {waiting && (
        <Banner tone="info" icon="loader">
          Waiting for live price updates from feed…
        </Banner>
      )}

      <DataTable
        columns={watchlistColumns}
        rows={visible}
        rowKey={(q) => `${q.exchange}:${q.instrument}`}
        onRowClick={setSelected}
        loading={waiting}
        emptyTitle="No stocks match"
        emptyMessage="Try a different symbol."
        emptyIcon="search"
        maxHeight="65vh"
      />

      {selected && <StockDetail quote={selected} onClose={() => setSelected(null)} />}
    </section>
  )
}

/* ── Buy / Sell signal tabs ───────────────────────────────────────── */

function SignalTab({
  title,
  hint,
  signals,
  tone,
}: {
  title: string
  hint: string
  signals: Signal[]
  tone: 'up' | 'down'
}) {
  return (
    <section>
      <div className="heading-row">
        <h2>{title}</h2>
        <span className="count">{signals.length} generated</span>
      </div>
      <Banner>{hint}</Banner>

      <DataTable
        columns={signalColumns(tone)}
        rows={signals.slice(0, 200)}
        rowKey={(s) => s.id}
        rowClassName={() => 'signal-row'}
        emptyTitle="No signals active yet"
        emptyMessage="Incoming signals appear here as soon as a stock crosses the threshold."
        emptyIcon="clock"
        maxHeight="55vh"
      />
    </section>
  )
}

function signalColumns(tone: 'up' | 'down'): Column<Signal>[] {
  return [
    {
      key: 'time',
      header: 'Time',
      render: (s) => (
        <span className="num-muted">
          {new Date(s.created_at).toLocaleTimeString('en-IN', {
            hour: '2-digit',
            minute: '2-digit',
            second: '2-digit',
          })}
        </span>
      ),
    },
    { key: 'stock', header: 'Stock', render: (s) => <span className="stock-symbol">{s.symbol}</span> },
    { key: 'signal', header: 'Signal', render: (s) => <span className="signal-badge">{s.signal_type}</span> },
    {
      key: 'price',
      header: 'Trigger Price',
      align: 'right',
      render: (s) => (
        <span className="price-text">
          {s.price != null ? `₹${Number(s.price).toLocaleString('en-IN', { minimumFractionDigits: 2 })}` : '—'}
        </span>
      ),
    },
    {
      key: 'week',
      header: '1W Move',
      align: 'right',
      render: (s) =>
        s.metrics?.week_change_percent != null ? (
          <span className={`chg-pill ${tone}`}>
            <span className="arrow">{Number(s.metrics.week_change_percent) >= 0 ? '▲' : '▼'}</span>
            {Math.abs(Number(s.metrics.week_change_percent)).toFixed(2)}%
          </span>
        ) : (
          <span className="num-muted">—</span>
        ),
    },
  ]
}

/* ── Weekly stats tab ─────────────────────────────────────────────── */

function StatsTab({ quotes }: { quotes: Record<string, Quote> }) {
  const stats = useMemo(() => {
    const all = Object.values(quotes).filter((q) => (q.week_ago_close ?? 0) > 0)
    const bucket = (lo: number, hi: number) =>
      all.filter((q) => weekPct(q) >= lo && weekPct(q) < hi).length
    const losers = [...all].sort((a, b) => weekPct(a) - weekPct(b)).slice(0, 10)
    const gainers = [...all].sort((a, b) => weekPct(b) - weekPct(a)).slice(0, 10)
    return {
      total: all.length,
      down20: all.filter((q) => weekPct(q) <= -20).length,
      down10: bucket(-20, -10),
      down5: bucket(-10, -5),
      flat: bucket(-5, 5),
      up5: bucket(5, 10),
      up10: bucket(10, 20),
      up20: all.filter((q) => weekPct(q) >= 20).length,
      losers,
      gainers,
    }
  }, [quotes])

  if (stats.total === 0) {
    return (
      <section>
        <div className="heading-row">
          <h2>Market Breadth &amp; Distribution</h2>
          <span className="count">0 stocks tracked</span>
        </div>
        <EmptyState icon="chart" title="Weekly data is still loading">
          Values populate as price history aggregates. This usually takes a few minutes after market open.
        </EmptyState>
      </section>
    )
  }

  const buckets: { label: string; n: number; tone: 'up' | 'down' | '' }[] = [
    { label: 'Down >20%', n: stats.down20, tone: 'down' },
    { label: 'Down 10–20%', n: stats.down10, tone: 'down' },
    { label: 'Down 5–10%', n: stats.down5, tone: 'down' },
    { label: '±5% neutral', n: stats.flat, tone: '' },
    { label: 'Up 5–10%', n: stats.up5, tone: 'up' },
    { label: 'Up 10–20%', n: stats.up10, tone: 'up' },
    { label: 'Up >20%', n: stats.up20, tone: 'up' },
  ]
  const maxN = Math.max(1, ...buckets.map((b) => b.n))

  return (
    <section>
      <div className="heading-row">
        <h2>Market Breadth &amp; Distribution</h2>
        <span className="count">{stats.total.toLocaleString('en-IN')} stocks tracked</span>
      </div>

      <div className="panel">
        <div className="panel-head">
          <h3>1-week move distribution</h3>
          <span>bar height √ scaled</span>
        </div>
        <div className="stat-grid">
          {buckets.map((b) => (
            <div key={b.label} className={`stat-card ${b.tone}`}>
              <b>{b.n.toLocaleString('en-IN')}</b>
              <span>{b.label}</span>
              <div className="stat-bar-well">
                <div className="stat-bar" style={{ height: `${Math.max(3, Math.sqrt(b.n / maxN) * 100)}%` }} />
              </div>
            </div>
          ))}
        </div>
      </div>

      <div className="two-col">
        <div>
          <h3 className="sub-heading">Top 10 weekly losers</h3>
          <MoversTable rows={stats.losers} />
        </div>
        <div>
          <h3 className="sub-heading">Top 10 weekly gainers</h3>
          <MoversTable rows={stats.gainers} />
        </div>
      </div>
    </section>
  )
}

const moversColumns: Column<Quote>[] = [
  {
    key: 'stock',
    header: 'Stock',
    render: (q) => (
      <div className="stock-name-cell">
        <span className="stock-symbol">{q.instrument}</span>
        <span className="exch-badge">{q.exchange}</span>
      </div>
    ),
  },
  {
    key: 'ltp',
    header: 'LTP',
    align: 'right',
    render: (q) => <span className="price-text">₹{fmtCurrency(q.ltp)}</span>,
  },
  { key: 'week', header: '1W Move', align: 'right', render: (q) => <ChangePill pct={weekPct(q)} /> },
]

function MoversTable({ rows }: { rows: Quote[] }) {
  return (
    <DataTable
      columns={moversColumns}
      rows={rows}
      rowKey={(q) => `${q.exchange}:${q.instrument}`}
      maxHeight={false}
    />
  )
}

/* ── Shared helper functions & QuoteRow ───────────────────────────── */

function changePct(q: Quote): number {
  return q.previous_close ? ((q.ltp - q.previous_close) / q.previous_close) * 100 : 0
}

function weekPct(q: Quote): number {
  const base = q.week_ago_close ?? 0
  return base > 0 ? ((q.ltp - base) / base) * 100 : 0
}

function fmtCurrency(val: number): string {
  return val.toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })
}

function fmtVolume(vol: number): string {
  if (vol >= 10000000) {
    return `${(vol / 10000000).toFixed(2)} Cr`
  }
  if (vol >= 100000) {
    return `${(vol / 100000).toFixed(2)} L`
  }
  return vol.toLocaleString('en-IN')
}

/** Live LTP cell — flashes green/red on each tick via a per-row ref,
 *  the one piece of the watchlist row that needs its own hook state. */
const PriceCell = memo(function PriceCell({ q }: { q: Quote }) {
  const prev = useRef(q.ltp)
  const dir = q.ltp > prev.current ? 'tick-up' : q.ltp < prev.current ? 'tick-down' : ''
  useEffect(() => {
    prev.current = q.ltp
  }, [q.ltp])
  return (
    <span key={q.ltp} className={`ltp price-text ${dir}`}>
      ₹{fmtCurrency(q.ltp)}
    </span>
  )
})

function ChangePill({ pct }: { pct: number }) {
  const isUp = pct >= 0
  return (
    <span className={`chg-pill ${isUp ? 'up' : 'down'}`}>
      <span className="arrow">{isUp ? '▲' : '▼'}</span>
      {Math.abs(pct).toFixed(2)}%
    </span>
  )
}

const watchlistColumns: Column<Quote>[] = [
  {
    key: 'stock',
    header: 'Stock',
    render: (q) => (
      <div className="stock-name-cell">
        <span className="stock-symbol">{q.instrument}</span>
        <span className="exch-badge">{q.exchange}</span>
      </div>
    ),
  },
  { key: 'ltp', header: 'LTP (₹)', align: 'right', render: (q) => <PriceCell q={q} /> },
  {
    key: 'day',
    header: 'Day Change',
    align: 'right',
    render: (q) => <ChangePill pct={changePct(q)} />,
  },
  {
    key: 'week',
    header: '1W Move',
    align: 'right',
    render: (q) => (q.week_ago_close ? <ChangePill pct={weekPct(q)} /> : <span className="num-muted">—</span>),
  },
  {
    key: 'range',
    header: 'Day Range (L – H)',
    align: 'right',
    mobile: 'hide',
    render: (q) => (
      <span className="num-muted">
        {q.low && q.high ? `${fmtCurrency(q.low)} – ${fmtCurrency(q.high)}` : '—'}
      </span>
    ),
  },
  {
    key: 'volume',
    header: 'Volume',
    align: 'right',
    mobile: 'hide',
    render: (q) => <span className="num-muted">{fmtVolume(q.volume)}</span>,
  },
]
