-- System-generated F&O signals (open-interest buildup reads). Unlike rows
-- in `signals` these do not belong to a user's strategy, so they live in
-- their own table that any signed-in user can read.
create table fno_signals (
  id            uuid primary key default gen_random_uuid(),
  instrument_id bigint not null references instruments (id),
  symbol        text not null,
  underlying    text not null,
  kind          text not null check (kind in ('FUT','CE','PE')),
  signal_type   text not null
    check (signal_type in ('NEW_BUYERS','NEW_SELLERS','SELLERS_EXITING','BUYERS_EXITING')),
  bias          text not null check (bias in ('BULLISH','BEARISH')),
  score         numeric not null,
  price         numeric,
  reasons_json  jsonb not null default '[]',
  metrics_json  jsonb not null default '{}',
  created_at    timestamptz not null default now()
);

create index fno_signals_underlying_idx on fno_signals (underlying, created_at desc);
create index fno_signals_created_idx on fno_signals (created_at desc);

alter table fno_signals enable row level security;
create policy "authenticated read fno signals" on fno_signals
  for select to authenticated using (true);

-- Same road as strategy signals: new rows are pushed to the browser.
alter publication supabase_realtime add table fno_signals;
