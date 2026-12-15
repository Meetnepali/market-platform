-- Which F&O contracts the ingestion service streams. A user cannot hand-pick
-- hundreds of strikes, so each row is a rule per underlying: the nearest N
-- option expiries, the nearest future, and K strikes either side of the
-- current price. The broker connection allows ~3,000 instruments, so the
-- window must stay narrow.
create table fno_watch (
  underlying        text primary key,
  enabled           boolean not null default true,
  expiries          integer not null default 2  check (expiries between 1 and 6),
  strikes_each_side integer not null default 10 check (strikes_each_side between 1 and 50),
  include_future    boolean not null default true
);

alter table fno_watch enable row level security;
create policy "fno_watch readable" on fno_watch for select using (true);

insert into fno_watch (underlying) values ('NIFTY'), ('BANKNIFTY')
on conflict do nothing;
