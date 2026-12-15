import { supabase } from './supabase'

const API_URL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

export interface Instrument {
  id: number
  exchange: 'NSE' | 'BSE'
  symbol: string
  active: boolean
}

export interface Quote {
  instrument: string
  exchange: 'NSE' | 'BSE'
  ltp: number
  open: number
  high: number
  low: number
  previous_close: number
  volume: number
  week_ago_close?: number
  event_time: string
}

export interface Signal {
  id: string
  strategy_id: string
  symbol: string
  signal_type: string
  price: number
  metrics: Record<string, number>
  created_at: string
}

export interface StockDetails {
  symbol: string
  name?: string
  exchange: string
  fifty_two_week_high?: number
  fifty_two_week_low?: number
  market_cap?: number
  trailing_pe?: number
  price_to_book?: number
  trailing_eps?: number
  dividend_yield?: number
  book_value?: number
  debt_to_equity?: number
  roe?: number
  beta?: number
  alpha_annual?: number
  vol_annual?: number
  year_return?: number
}

export interface HistoryBar {
  time: number
  open: number
  high: number
  low: number
  close: number
  volume: number
}

export interface FnoContract {
  symbol: string
  kind: 'FUT' | 'CE' | 'PE'
  expiry: string
  strike?: number
  lot_size: number
}

export interface FnoContracts {
  underlying: string
  futures: FnoContract[]
  options_by_expiry: Record<string, FnoContract[]>
}

export interface FnoUnderlying {
  underlying: string
  futures: number
  options: number
}

export interface FnoIdea {
  symbol: string
  kind: string
  strike: number
  expiry: string
  days_to_expiry: number
  lot_size: number
  priced: boolean
  premium?: number
  cost_per_lot?: number
  note?: string
}

export type FnoSignalType = 'NEW_BUYERS' | 'NEW_SELLERS' | 'SELLERS_EXITING' | 'BUYERS_EXITING'

export interface FnoSignal {
  id: string
  symbol: string
  underlying: string
  kind: 'FUT' | 'CE' | 'PE'
  signal_type: FnoSignalType
  bias: 'BULLISH' | 'BEARISH'
  score: number
  price: number
  reasons: string[] | null
  metrics: Record<string, number> | null
  created_at: string
}

export interface FnoPlan {
  underlying: string
  bias: 'BULLISH' | 'BEARISH'
  spot: number
  contract: string
  kind: 'CE' | 'PE'
  strike: number
  expiry: string
  days_to_expiry: number
  lot_size: number
  /** False without a live option price; only the levels below are then filled. */
  priced: boolean
  entry: number
  cost_per_lot: number
  breakeven_at_expiry: number
  breakeven_move_pct: number
  target_underlying: number
  target_source: string
  target_premium: number
  profit_per_lot: number
  return_at_target: number
  stop_premium: number
  stop_underlying: number
  loss_per_lot: number
  reward_risk: number
  verdict: 'TAKE' | 'SKIP'
  reasons: string[]
  caveat: string
}

export type FnoPlanResponse =
  | { available: true; plan: FnoPlan }
  | { available: false; reason: string }

export interface LadderRead {
  underlying: string
  expiry: string
  call_oi: number
  put_oi: number
  put_call_ratio: number
  max_call_strike: number
  max_put_strike: number
  strikes: number
  updated_at: string
}

export interface ScanPick {
  symbol: string
  rank: number
  score: number
  close: number
  reasons: string[]
  metrics: Record<string, number>
  option?: FnoIdea
}

export interface ScanResponse {
  scan_date: string
  picks: ScanPick[]
}

export interface Candle {
  time: string
  open: number
  high: number
  low: number
  close: number
  volume: number
}

async function accessToken(): Promise<string> {
  const { data } = await supabase.auth.getSession()
  const token = data.session?.access_token
  if (!token) throw new Error('Not signed in')
  return token
}

async function get<T>(path: string): Promise<T> {
  const token = await accessToken()
  const res = await fetch(`${API_URL}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
  })
  if (!res.ok) throw new Error(`${res.status}: ${await res.text()}`)
  return res.json()
}

async function post<T>(path: string, body?: unknown): Promise<T> {
  const token = await accessToken()
  const res = await fetch(`${API_URL}${path}`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) throw new Error(`${res.status}: ${await res.text()}`)
  return res.json()
}

export const api = {
  instruments: (): Promise<Instrument[]> =>
    fetch(`${API_URL}/api/instruments`).then((r) => r.json()),
  quote: (symbol: string) => get<Quote>(`/api/quotes/${symbol}`),
  stockDetails: (symbol: string, exchange = 'NSE') =>
    get<StockDetails>(`/api/stocks/${symbol}?exchange=${exchange}`),
  history: (symbol: string, exchange = 'NSE', range = '3mo', interval = '1d') =>
    get<HistoryBar[]>(
      `/api/history/${encodeURIComponent(symbol)}?exchange=${exchange}&range=${range}&interval=${interval}`,
    ),
  fnoUnderlyings: () => get<FnoUnderlying[]>('/api/fno/underlyings'),
  fnoContracts: (underlying: string) => get<FnoContracts>(`/api/fno/${underlying}`),
  fnoSignals: (underlying = '', limit = 100) =>
    get<FnoSignal[]>(`/api/fno/signals?limit=${limit}${underlying ? `&underlying=${underlying}` : ''}`),
  fnoLadder: (underlying: string) => get<LadderRead[]>(`/api/fno/${underlying}/ladder`),
  fnoPlan: (underlying: string, bias?: 'bullish' | 'bearish') =>
    get<FnoPlanResponse>(`/api/fno/${underlying}/plan${bias ? `?bias=${bias}` : ''}`),
  candles: (symbol: string, limit = 500) =>
    get<Candle[]>(`/api/candles/${symbol}?limit=${limit}`),
  signals: (limit = 100) => get<Signal[]>(`/api/signals?limit=${limit}`),
  latestScan: () => get<ScanResponse>('/api/scans/latest'),
  createStrategy: (body: {
    name: string
    configuration: unknown
    instrument_ids: number[]
  }) => post<{ id: string }>('/api/strategies', body),
  enableStrategy: (id: string) => post(`/api/strategies/${id}/enable`),
  disableStrategy: (id: string) => post(`/api/strategies/${id}/disable`),

  /** Live quotes via SSE. Returns a cleanup function. */
  streamQuotes: async (
    symbols: string[],
    onQuote: (q: Quote) => void,
  ): Promise<() => void> => {
    const token = await accessToken()
    const url = `${API_URL}/ws/quotes?symbols=${symbols.join(',')}&token=${token}`
    const es = new EventSource(url)
    es.onmessage = (ev) => onQuote(JSON.parse(ev.data) as Quote)
    return () => es.close()
  },
}
