-- Stream SENSEX options too (BSE's index; its contracts trade on BFO).
insert into fno_watch (underlying) values ('SENSEX')
on conflict do nothing;
