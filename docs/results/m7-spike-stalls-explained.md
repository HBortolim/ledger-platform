# Spike-test stalls: where we are and what is wrong

Status on 2026-12-05. This note sums up the recent work, says what the spike-test problem is, and explains
whether it would also happen in a production-like deployment (EKS with separate databases).

## 1. Where we are

Recent work, oldest first:

| Area | What changed | State |
|---|---|---|
| CI | Spotless (Java format), golangci-lint v2.15, `GOWORK=off`, Node 24 action versions | Green on `main` |
| Dependencies | Dependabot for every ecosystem; merged the first batch (Maven, Go, npm, Docker, Compose) | Merged |
| Upgrades from that batch | Spring Boot's Jackson 3, Postgres 19, Jaeger 2.23, k6 2.4, Toxiproxy 2.13 | Merged, regression and smoke tests pass |
| Load harness | Tighter k6 gates; the spike profile pre-allocates 250 VUs (k6 no longer drops arrivals) | Committed (`bf35fbb`) |
| `scripts/verify-trace.sh` | Jaeger 2.23 removed the old `/api/traces` API, so the script stopped finding traces. It now uses `/api/v3/traces` | Fixed (`9d4818a`) |

The steady and throughput load profiles pass. The **spike** profile (10 → 200 transfers per second in 30 s,
then 1 minute at 200) usually passes, but sometimes fails. That failure is the open problem.

## 2. The problem in one paragraph

Sometimes, during the spike, every database commit stops for 2 to 6 seconds. While commits are stopped, no
transfer can finish. Requests pile up, the Wallet Service's connection pool fills, some requests pass the
5 s limit, and the spike gate fails. The projection lag rises at the same time, but it is a consequence, not a
cause. The commits stop because Postgres waits for the disk to confirm that its log is written, and the
disk in our local setup is sometimes very slow to confirm.

## 3. How a transfer uses the database

```
client ──► Wallet Service ──► Ledger Service ──► (outbox) ──► Kafka ──► Projection Service
              │                    │                                         │
              └──────── commit ────┴──────────── commit ─────────────────────┘ commit
                                         one Postgres instance (local setup)
```

Each transfer makes several commits in Postgres. For each commit, Postgres writes a record to its
**write-ahead log (WAL)** and then asks the disk to **flush** it (fsync). Postgres reports "committed" only
after the disk confirms. This is what makes a committed transfer survive a crash. A ledger must keep it.

Postgres writes the WAL one flush at a time. While one flush is in progress, other commits wait in a queue.
If one flush takes 2 seconds, every commit in the database waits 2 seconds, in all three services.

## 4. What we measured

We ran the spike many times with Prometheus (1 s resolution), Jaeger, and a sampler that recorded what each
Postgres connection waited for every 0.5 s.

| Evidence | Result |
|---|---|
| What Postgres connections waited for during a spike | WAL log-write lock 224 samples, WAL flush 141, CPU 43, row locks 1 |
| Wallet and Ledger | Slow at the same moments, so the cause is shared (the database), not one service |
| Wallet connection pool | Seen full: 20 of 20 in use, 21 requests waiting |
| Disk flush speed in the Docker VM | About 1,160 flushes per second, about 0.9 ms each, with occasional long stalls |
| CPU, memory, temperature during runs | No CPU saturation, no swapping during the run, no thermal limit |
| Diagnostic run with `synchronous_commit=off` (Postgres does not wait for the flush) | WAL waits went to zero; average 15 → 5 ms, p95 32 → 11 ms |

The last row proves the cause. We used that setting only as a test. **It must never be used for the ledger**:
a crash could lose transfers that the API already confirmed.

The upgrades (Postgres 19, new app images) add about 10 ms to p95. They did not cause any stall in 13 runs.

### How much load is the spike?

We measured the database cost of one transfer: 300 transfers, one at a time, on a fresh stack, with Postgres's
own counters (`pg_stat_database`, `pg_stat_io`). We subtracted an idle baseline of 30 s.

| Per transfer | Measured | At the 200/s spike peak |
|---|---|---|
| Commits (all services) | about 9.7 | about 1,950 per second |
| WAL flushes (commits that write data) | about 4.2 | about 850 per second, if no two commits share a flush |
| WAL volume | about 4.9 KB | about 1 MB per second |

The other ~5.5 commits per transfer are read-only and do not flush. When the system is idle, it makes about 21
read-only commits per second (polling) and almost no flushes.

For a dedicated database server, this is a light load. A server SSD with power-loss protection flushes in
about 20–50 µs, so 850 flushes per second keeps the WAL busy for about 2–4% of the time. In the laptop's Docker
VM, one flush takes about 0.9 ms, so the same 850 flushes keep the WAL busy about 75% of the time. Postgres
shares one flush between commits that wait at the same moment, which lowers this, but the WAL still runs
close to its limit. At that level, any slow flush builds a queue at once. A disk pause of seconds then stops
everything.

## 5. Is it the laptop, or would it also happen on EKS?

Short answer: **the mechanism exists everywhere; the multi-second stalls come mostly from the laptop.**

The mechanism (each commit waits for a disk flush, and commits queue behind each other) is how every durable
Postgres works. EKS does not remove it. What changes is how long and how regular the flushes are, and how
many services share one queue.

| Factor | Laptop (now) | EKS, one pod per service, separate database instances |
|---|---|---|
| Disk under Postgres | A virtual disk inside the OrbStack VM, on the Mac's SSD | Cloud block storage (for example RDS on gp3 or io2) with a provisioned IOPS rate |
| Flush time, typical | About 0.9 ms | About 0.5 to 2 ms; higher with Multi-AZ, because the standby must also confirm |
| Flush time, worst case | Seconds. The Mac SSD also holds macOS swap (3.2 GB) and receives writes from image builds and test runs | Normally tens of ms. Long stalls are rare, but can happen at the IOPS limit or with exhausted burst credits |
| Who shares the WAL queue | Wallet, Ledger and Projection share one Postgres | Each service has its own instance and its own WAL, so one service's flushes do not delay another's |
| Who shares CPU and memory | All services, Kafka, the obs stack and k6 in one 4 GB VM | Separate pods and nodes; the load generator runs elsewhere |

So, on EKS with separate database instances:

- **Typical latency** would be about the same, or a little higher with Multi-AZ. Cloud disks are not faster
  per flush than a laptop SSD. They are more predictable.
- **Multi-second stalls** would be much less likely, because the main cause (a shared, unpredictable
  virtual disk) is gone. They are not impossible. The usual cloud causes are reaching the volume's IOPS limit
  and burst-credit exhaustion.
- **Coupling** between services would go down, because each service flushes its own WAL.

We have not measured this on EKS. It is a reasoned expectation, not a result. To make it a result, run the
same spike against a deployed environment, with k6 on a separate machine.

### What would still matter in production

- **Commits per transfer.** Each commit costs one flush wait. Fewer commits per transfer means less
  sensitivity to disk latency, everywhere.
- **IOPS budget.** At 200 transfers per second with several commits each, the WAL alone needs hundreds to
  thousands of flushes per second. Size the volume's IOPS for this.
- **Connection pool size.** The Wallet pool (20) is large enough when commits are fast. It fills in less than
  a second during any stall. A larger pool does not fix a stall; it only changes where requests wait.

## 6. Options

| Option | Effect | Keeps durability | Effort |
|---|---|---|---|
| Group commit (`commit_delay`, `commit_siblings`) | Postgres flushes several commits in one flush, so fewer flushes under load | Yes | One config change and one spike run to test |
| Fewer commits per transfer | Fewer flush waits per transfer, in every environment | Yes | Design change |
| Separate database instances per service | Removes the shared WAL queue | Yes | Infrastructure change (natural on EKS) |
| Run the spike against a deployed environment | Gives numbers that do not depend on the laptop | Yes | Needs an environment |
| `synchronous_commit=off` | Removes flush waits | **No: can lose confirmed transfers** | Rejected |

For the local setup, the practical step is to document that the local spike is limited by the disk flush,
and treat a local spike failure during a stall as an environment limit, not a regression. The baseline doc
(`m7-load-baseline.md`) and the README Results section do not say this yet.

## 7. Terms

- **WAL (write-ahead log):** the log where Postgres records each change before it changes the data files.
  After a crash, Postgres replays it.
- **Flush (fsync):** the call that makes the disk confirm data is stored permanently, not only in a cache.
- **Group commit:** Postgres waits a very short time so that several commits share one flush.
- **Hikari pool:** the Wallet Service's pool of database connections (maximum 20).
- **Projection lag:** the time between a ledger posting and the moment the Projection Service shows it in
  balances.
