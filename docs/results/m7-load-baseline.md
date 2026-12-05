# Local load baseline (Milestone 7)

Run on 2026-11-22 (UTC) with k6 v2.4.0 (`grafana/k6:2.4.0`), against a fresh `make up-obs`, one profile after another
with a one-minute pause. This replaces the 2026-11-19 baseline (k6 1.3.0), whose figures are kept for comparison
under [Previous baseline](#previous-baseline-2026-11-19-k6-130).

This is a **local baseline**, not the verdict: it ran on a developer laptop in a Docker VM, with the observability
overlay on and other applications open (host load average 5.9 on 8 cores at the start). The numbers say what this
stack does here, not what the NFR targets demand of a deployment. Environment:
[`m7-load-environment.txt`](m7-load-environment.txt).

**This run did not pass everything** (two repeats on an idle host, below, changed the picture for steady but not for the spike). Throughput held every gate. Steady and spike each crossed a threshold
(k6 exit code 99), and the spike's projection lag is far above the PERF-3 target. Reconciliation was clean (invariant
and money supply) on all three, and no request failed, so correctness held; latency and the ability to deliver the
target rate did not, in part of the run. See [Misses and investigations](#misses-and-investigations).

## Results against the NFR-PERF targets

| NFR | Target | Measured (Prometheus unless stated) | Met |
|---|---|---|---|
| PERF-1: Wallet `POST /transfers`, 50 RPS | p50 < 80 ms, p95 < 200 ms, p99 < 500 ms | p50 13.6 ms, p95 114.1 ms, **p99 639.7 ms**; k6 p95 122.9 ms, **p99 766.1 ms** | **p99 missed** |
| PERF-2: ledger posting | p95 < 50 ms, p99 < 150 ms | at 50 RPS p95 38.8 ms, **p99 180.5 ms**; at 100 TPS p95 15.7 ms, p99 43.9 ms | **p99 missed at 50 RPS**; met at 100 TPS (caveat below) |
| PERF-3: projection lag | p95 < 2 s, p99 < 5 s | at 50 RPS p95 1.08 s, p99 3.84 s; at 100 TPS p95 0.32 s, p99 0.95 s; **spike p95 15.7 s, p99 27.1 s** | Met at 50 and 100 RPS; **missed in the spike** |
| PERF-4: throughput | >= 100 TPS for 5 min, error rate < 0.1% | 100.6 requests/s (99.3 transfers/s) for 5 min, 0 of 30,402 requests failed | Yes |

**PERF-2 caveat.** `ledger_posting_duration_seconds` times the repository's `Post` call inside the ledger, not the
HTTP request to `POST /ledger/postings`, which NFR-PERF-2 names. The HTTP handler adds JSON decoding and the
network hop, so the metric understates the endpoint latency by a small amount.

**Quantile precision.** Prometheus quantiles are interpolated within histogram buckets. The wallet histogram is
fine-grained around these values (bounds 22.4, 28.0, 33.6, ... 67.1, 89.5 ms), so p95 and p99 are good to a few
ms at low values; above 90 ms the buckets are wide and the p99 figures are coarser. The ledger histogram is coarse
(bounds 5, 10, 25, 50, 100, 250 ms) and the projection lag bounds are 0.05, 0.1, 0.25, 0.5, 1, 2 s (and wider above),
so values read as "in that bucket", not as exact points.

## Per profile

Client side is k6; server side is Prometheus over the same window (`m7-load-server-side.txt`).

| | steady (50 RPS, 5 min) | throughput (100 RPS, 5 min) | spike (10 to 200 RPS) |
|---|---|---|---|
| k6 exit code | **99** (threshold crossed) | 0 | **99** (threshold crossed) |
| k6 iterations | 14,924 (49.1/s) | 30,001 (99.3/s) | 18,017 (149/s average) |
| k6 requests failed | 0 of 15,325 | 0 of 30,402 | 0 of 18,418 |
| k6 checks passed | 100% | 100% | 100% |
| k6 dropped iterations | **77** (gate: 0) | 0 | **132** (gate: 0) |
| k6 VUs used (pre-allocated) | 59 (50) | 100 (100) | 144 (100) |
| k6 transfer latency | p95 122.9 ms, **p99 766.1 ms** (gate: 200 / 500 ms), max 2.26 s | (not gated) | max 1.08 s (gate: < 5000 ms) |
| Wallet transfer p50 / p95 / p99 | 13.6 / 114.1 / 639.7 ms | 10.8 / 41.9 / 106.8 ms | 12.8 / 74.4 / 243.6 ms |
| Ledger post p50 / p95 / p99 | 3.7 / 38.8 / 180.5 ms | 3.2 / 15.7 / 43.9 ms | 4.0 / 29.6 / 80.1 ms |
| Projection lag p50 / p95 / p99 | 0.08 / 1.08 / 3.84 s | 0.08 / 0.32 / 0.95 s | 1.59 / 15.7 / 27.1 s |
| Reconciliation at end | clean | clean | clean |

Raw k6 output: `load/steady-20261122T234210Z.*`, `load/throughput-20261122T234904Z.*`, `load/spike-20261122T235555Z.*`
(the `.json` files use k6 v2's machine-readable summary format). Grafana per run:
[`m7-load-steady-grafana.png`](m7-load-steady-grafana.png),
[`m7-load-throughput-grafana.png`](m7-load-throughput-grafana.png), [`m7-load-spike-grafana.png`](m7-load-spike-grafana.png).

## Misses and investigations

**Steady (PERF-1 p99, PERF-2 p99, 77 dropped iterations).** The Grafana panel shows the damage is one episode, not
the whole run: the request rate climbs to 50 RPS about 40 s in, transfer p99 jumps to roughly 750 to 900 ms around
23:43:30 to 23:44:00 and then decays slowly for the rest of the run, while p50 stays near 13 ms throughout. The
`docker stats` samples for that minute show the Wallet Service at 319% CPU in the first sample (JVM start-up and JIT),
then Postgres at 95 to 116% and Kafka at 174 to 201% around 23:43:30 to 23:44:00, with a short consumer-lag blip.
After 23:44:10 every container is quiet (Wallet around 20%). The 77 dropped iterations fit the same window: k6 needed
59 VUs, above the 50 pre-allocated, i.e. requests slowed down enough that arrivals outran free VUs.

The first reading from the timing was cold start (first profile on a freshly built stack, started about 30 s after it
reported ready). **The repeats rule that out as the explanation**: a cold run on an idle host passed steady easily (see
[Repeat on an idle host](#repeat-on-an-idle-host-2026-11-23)), as did the 2026-11-19 run and a plain `make up` run.
What remains is host contention (load average 5.9 at the start of this run), which fits but is not proven.

**Spike (dropped iterations, projection lag).** 132 iterations were dropped and k6 used 144 VUs against 100
pre-allocated; the worst transfer was 1.08 s, so the 5 s gate held. No container was near saturation in the
`docker stats` samples (peak CPU Kafka 155%, Postgres 81%, Wallet 79%). Projection lag was elevated for the whole
window (p50 1.59 s, p95 15.7 s, p99 27.1 s), against 0.14 / 0.54 / 0.94 s on 2026-11-19. I have not found why. Candidates are that the
projection was still draining earlier work (steady and throughput ran just before, though throughput's own lag was
low) or that the 144 VUs and slower transfers changed the arrival pattern at the partitions. Both are guesses.

**Update:** repeated on an idle host with and without warm-up; the spike's dropped iterations recurred in both, and the
warm run's projection lag was worse than the cold run's. See [Repeat on an idle host](#repeat-on-an-idle-host-2026-11-23).

Two things from earlier runs remain explained and were not re-measured here:

- **Dropped iterations and a high p95 in the 30 s smoke runs (Task 01).** Short runs that include JVM warm-up
  measure warm-up, not steady state. The steady run above shows the same effect at five-minute scale.
- **Sequence-gap parking.** On 2026-11-19, `projection_seq_gaps_total` rose about 1,400 per 5 minutes at 100 TPS
  while `projection_pending_entries` stayed 0 (ADR-0017). Not re-measured in this run.

## What bounds throughput here

From the 8-second `docker stats` samples (`m7-load-*-docker-stats.txt`), peak CPU per container:

| | steady | throughput | spike |
|---|---|---|---|
| kafka | 201% | 161% | 155% |
| wallet-service | 319% (JVM start-up and JIT; 51% in the next sample) | 141% | 79% |
| postgres | 116% | 71% | 81% |
| projection-service | 51% | not in top 5 | 45% |
| ledger-service | 33% | not in top 5 | 33% |
| jaeger | not in top 5 | 117% | not in top 5 |

Peak memory stays under 1 GB per container (Kafka about 1 GB, Wallet 700 MB at most, against a 4 GB VM). No
container sat near saturation of the VM's 8 CPUs outside the first-sample JVM spike, and yet the steady and spike
profiles missed gates, so the misses are not explained by CPU alone. This baseline does not find the saturation
point.

## Repeat on an idle host (2026-11-23)

To test the cold-start hypothesis, the same three profiles were repeated on two more fresh `make up-obs` stacks,
host load average 1.9 at the start (against 5.9 in the run above): **cold** (no warm-up, as before) and **warm**
(a 3-minute warm-up at 50 RPS, then a one-minute pause). Prometheus figures:
[`m7-load-repeat-server-side.txt`](m7-load-repeat-server-side.txt); raw k6 output in `load/*-20261123T*`.

| | steady (50 RPS) | throughput (100 RPS) | spike (10 to 200 RPS) |
|---|---|---|---|
| Run 1: 2026-11-22, busy host (above) | **fail**: 77 dropped, k6 p99 766 ms | pass | **fail**: 132 dropped, lag p95 15.7 s |
| Run 2: cold, idle host | pass: k6 p95 24.9 / p99 52.2 ms, 0 dropped | pass | **fail**: 12 dropped (101 VUs), lag p95 0.99 s, p99 3.7 s |
| Run 3: warm, idle host | pass: k6 p95 24.3 / p99 60.4 ms, 0 dropped | pass | **fail**: 258 dropped (146 VUs), wallet p99 693 ms, lag p95 27.1 s |

What this shows:

- **Cold start did not cause the steady miss.** The cold run, with no warm-up, passed steady comfortably (p99 52 ms
  against 500 ms; Prometheus p99 52 ms against 640 ms in run 1). Only run 1 failed it. What differed in run 1 is the
  host: load average 5.9 against 1.9. That fits host contention but one failing run cannot prove it.
- **Warm-up did not help the spike; the warm run was the worst.** Steady and throughput were fine in both repeats
  (PERF-1, PERF-2 and PERF-4 met, lag under 0.6 s). The spike dropped iterations in all three runs (132, 12, 258).
  Projection lag in the spike was 0.99 s p95 (cold) but 27.1 s p95 (warm), and the warm run's ledger post p99 was 230 ms
  and wallet p99 693 ms. The warm stack had carried the most traffic before the spike (warm-up plus steady plus
  throughput). Accumulated data or a backlog is one reading; three runs cannot establish it.
- **Part of the dropped iterations is the script, not the system.** In the cold run k6 used 101 VUs, one above the 100
  pre-allocated, and dropped 12 iterations at the moment it had to initialise that VU. The spike pre-allocates 100 VUs
  for a 200 RPS peak, so any slowdown makes k6 start VUs mid-run and drop arrivals while it does. Pre-allocating more
  (for example 250) is the standard remedy and would separate the load generator's limit from the system's. This has
  not been applied or tested.

Consequence for the gates: with `dropped_iterations: count==0` on the spike (added in the 2026-11-22 audit), the spike
profile failed in 3 of 3 runs on this stack. It did not fail on 2026-11-19 (k6 1.3.0, no such gate, none reported).
Until `preAllocatedVUs` is raised and the profile re-run, treat the spike's dropped-iteration failures as unresolved
rather than as a verdict on the system. The projection-lag misses in the spike (runs 1 and 3) are a separate and
more serious signal.

## Run on the plain stack (`make up`, 2026-11-22)

An earlier run the same day used `make up` (no observability overlay) and passed every gate, so it is a useful
second data point, with no Prometheus or `docker stats` capture:

| | steady | throughput | spike |
|---|---|---|---|
| k6 iterations | 15,001 (49.6/s) | 30,001 (99.7/s) | 18,149 (150/s average) |
| k6 dropped iterations | 0 | 0 | 0 |
| k6 transfer latency | p95 20.9 ms, p99 43.9 ms | (not gated) | max 449.0 ms |
| Gates | all held | all held | all held |

Raw output: `load/steady-20261122T011431Z.*`, `load/throughput-20261122T011937Z.*`, `load/spike-20261122T012439Z.*`.
That the same scripts and k6 version produced these results an hour or so earlier shows the outcome varies run to
run on this laptop. I did not establish what the variable is.

## Previous baseline (2026-11-19, k6 1.3.0)

Run against a fresh `make up-obs` with the same sequence; every gate held, reconciliation clean. Raw output
`load/steady-20261119T011829Z.*`, `load/throughput-20261119T012443Z.*`, `load/spike-20261119T013038Z.*`; the earlier
Prometheus tables are in git history (`m7-load-server-side.txt` at commit `9b4db84` and before).

| | steady | throughput | spike |
|---|---|---|---|
| k6 transfer latency | p95 30.0 ms, p99 78.0 ms | (not gated) | max 314.7 ms |
| Wallet transfer p50 / p95 / p99 (Prometheus) | 11.6 / 28.2 / 70.9 ms | 10.3 / 30.7 / 73.4 ms | 10.0 / 38.4 / 96.9 ms |
| Ledger post p50 / p95 / p99 | 3.0 / 9.4 / 26.4 ms | 3.1 / 9.8 / 33.1 ms | 3.2 / 15.1 / 41.1 ms |
| Projection lag p50 / p95 / p99 | 0.07 / 0.22 / 0.24 s | 0.08 / 0.23 / 0.29 s | 0.14 / 0.54 / 0.94 s |
| Dropped iterations | 0 | 0 | none reported |

Note that the 2026-11-19 scripts did not yet gate `checks` (all three) or spike `dropped_iterations`; the 14 November
smoke run had dropped 5 iterations at the spike peak, which that baseline did not gate.

## Follow-up (2026-12-05): cause of the spike misses

Two of the open points above are now explained. Details and evidence:
[`m7-spike-stalls-explained.md`](m7-spike-stalls-explained.md).

- **Dropped iterations were the script.** `preAllocatedVUs` is now 250 (commit `bf35fbb`). In the spike runs after
  that change, k6 dropped no iterations whenever the system kept up.
- **The latency and projection-lag misses are Postgres WAL flush stalls in the laptop's Docker VM.** With 1 s
  Prometheus data, Jaeger, and a sampler of Postgres wait events, the waits during a spike were almost all on the WAL
  (log-write lock 224 samples, flush 141, CPU 43, row locks 1). Wallet and Ledger share the Postgres instance, so both
  slowed at the same moments, and the Wallet's connection pool filled (20 of 20, 21 waiting). A diagnostic run with
  `synchronous_commit=off` removed every WAL wait (p95 32 → 11 ms). That setting is not acceptable for a ledger and
  was not kept.
- **The load is light for a real database server.** One transfer costs about 9.7 commits and 4.2 WAL flushes, so the
  200/s peak needs about 850 flushes per second. At the VM's measured 0.9 ms per flush, that keeps the WAL busy about
  75% of the time, and any slow flush on the Mac's SSD (shared with macOS swap and image builds) stops every service
  for seconds. A server SSD with power-loss protection would be busy about 2 to 4% of the time.

So a local spike failure during such a stall is a limit of this laptop, not a regression. The authoritative spike
numbers still need a deployed environment, with k6 on a separate machine.

## Not established

- The cause of the 2026-11-22 steady miss. Host contention fits, and the WAL flush stalls above are a likely
  mechanism, but that run had no wait-event sampling.
- The saturation point (where latency or errors start to rise). That needs a ramp past 200 RPS.
- Behaviour on a deployed environment (decision 3 in the milestone overview): the authoritative NFR numbers come
  from the later cloud run. The harness is portable: `BASE_URL`, `LEDGER_URL`, tokens as env vars.
- Idle-host conditions. Other applications were running.
