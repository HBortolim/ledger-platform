# ledger-platform

[![CI](https://github.com/HBortolim/ledger-platform/actions/workflows/ci.yml/badge.svg)](https://github.com/HBortolim/ledger-platform/actions/workflows/ci.yml)

_v1 is tagged `v1` and used BRL; its recorded results are unchanged. What comes next is in [`docs/SPEC-v2.md`](docs/SPEC-v2.md)._

A double-entry wallet platform: users hold USD wallets, move money between them, and an admin moves money in
and out. Users log in and hold a credit card; a merchant authorizes, captures, voids and refunds against it.
Three services (Java and Go), one Postgres, one Kafka topic.

The features are ordinary. The point is the guarantees, each one tested and checked while the system runs:

- **No money is created or destroyed**, including under concurrent transfers. Every ledger transaction nets to zero, enforced by a database constraint.
- **A retry never double-posts.** Writes carry an idempotency key, and the ledger transaction ID is derived from it.
- **Exactly-once projection.** The read-side balance applies each ledger entry once, in order, and can be rebuilt from the ledger.
- **Continuous reconciliation.** A job compares the ledger with the projection and reports drift. It also checks that no account is below its minimum and that every captured card hold matches one capture.
- **Credit that cannot be overspent.** A card's available credit is its limit minus what it owes and what is held, decided under the card's row lock, so concurrent authorizations never exceed the limit.

**Why it is built this way.** The ledger is the only source of truth and is append-only by database permission. Balances are a derived, eventually consistent view, so the read path can fail or lag without touching the money. Each decision, with what was rejected, is an [ADR](docs/decisions/README.md).

## Architecture

```mermaid
flowchart LR
    client([Client / admin])
    wallet["Wallet Service :8080\nJava, Spring Boot\nAPI, JWT, idempotency"]
    ledger["Ledger Service :8081\nGo\nsource of truth, outbox, reconciliation"]
    kafka[["Kafka\nledger.posted.v1"]]
    proj["Projection Service :8082\nGo\nderived balances"]
    pg[("Postgres\nwallet_db / ledger_db / projection_db")]

    client -->|HTTPS + JWT| wallet
    wallet -->|HTTP| ledger
    ledger -->|outbox worker| kafka
    kafka --> proj
    wallet --> pg
    ledger --> pg
    proj --> pg
```

Only the Wallet Service faces clients. The Ledger and Projection services are internal. The
[Excalidraw board](https://app.excalidraw.com/s/8cyxMT2t7ZA/1bGCGRMQPox) documents 19 flows (transfer, idempotency, rebuild, reconciliation, failure drills, load, observability, CI). More detail:
[architecture overview](docs/architecture/overview.md), [data flow](docs/architecture/data-flow.md), [ADR index](docs/decisions/README.md).

## Quick start

You need Docker (with Compose), Make, and `openssl` (the dev JWT script uses it). The Quick Demo also uses `curl`, `jq` and `uuidgen`.

```sh
make up        # create the dev JWT key pair if missing, then build and start Postgres, Kafka and the three services
```

`make up` returns before the services are ready. Wait for all three:

```sh
for p in 8080 8081 8082; do
  until curl -sf localhost:$p/health/ready >/dev/null; do sleep 1; done
done; echo ready
```

| Service | Port | Called by |
|---|---|---|
| Wallet Service | 8080 | clients (JWT required) |
| Ledger Service | 8081 | Wallet Service; admin endpoints for debugging |
| Projection Service | 8082 | Wallet Service (rebuild only) |
| Postgres | 5432 | the services |
| Kafka | 9092 | the services |

`make down` stops the stack and deletes its volumes.

## Quick Demo

Run from the repo root, after the stack is ready. The first token script run creates a key pair in `keys/`.

```sh
# 1. Tokens: one user, one admin
USER_ID=00000000-0000-0000-0000-000000000001
TOKEN=$(./scripts/generate-jwt.sh $USER_ID 2>/dev/null)
ADMIN=$(./scripts/generate-jwt.sh $USER_ID admin 2>/dev/null)

# 2. Two wallets
mk() { curl -s -X POST localhost:8080/wallets -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"currency":"USD"}' | jq -r .walletId; }
A=$(mk); B=$(mk)

# 3. An admin deposit into A (the only way money enters)
curl -s -X POST localhost:8080/deposits -H "Authorization: Bearer $ADMIN" \
  -H "Idempotency-Key: $(uuidgen)" -H "Content-Type: application/json" \
  -d "{\"destinationWalletId\":\"$A\",\"amount\":\"500.00\"}" | jq

# 4. A transfer A -> B
curl -s -X POST localhost:8080/transfers -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: $(uuidgen)" -H "Content-Type: application/json" \
  -d "{\"sourceWalletId\":\"$A\",\"destinationWalletId\":\"$B\",\"amount\":\"120.00\"}" | jq

# 5. Balances. They come from the projection, so wait for it to catch up.
until curl -s localhost:8080/wallets/$B/balance -H "Authorization: Bearer $TOKEN" \
  | jq -e '.balance == 120' >/dev/null; do sleep 1; done
curl -s localhost:8080/wallets/$A/balance -H "Authorization: Bearer $TOKEN" | jq
curl -s localhost:8080/wallets/$B/balance -H "Authorization: Bearer $TOKEN" | jq

# 6. The ledger rows for A and B (the deposit's matching debit is on the system funding account)
docker compose exec postgres psql -U ledger -d ledger -c \
  "SELECT transaction_id, account_id, entry_type, amount FROM ledger_db.ledger_entries
    WHERE account_id IN ('$A','$B') ORDER BY created_at, entry_type;"

# 7. The Kafka events for those two postings (on a stack that has seen other traffic, --from-beginning shows older ones first)
docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
  --bootstrap-server kafka:29092 --topic ledger.posted.v1 --from-beginning --max-messages 2
```

### A card purchase

Same stack. Users log in with a password (the seeded users and their password come from `DEMO_PASSWORD` in `docker-compose.yml`). The merchant side is an admin-only simulator.

```sh
# 1. Log in as a user and as the admin
login() { curl -s -X POST localhost:8080/auth/login -H "Content-Type: application/json" \
  -d "{\"email\":\"$1\",\"password\":\"demo-password\"}" | jq -r .token; }
ANA=$(login ana@example.com); ADM=$(login admin@example.com)

# 2. Ana's card (201 the first time, 200 with the same card after), and the merchants
CARD=$(curl -s -X POST localhost:8080/cards -H "Authorization: Bearer $ANA" | jq -r .cardId)
curl -s localhost:8080/merchants -H "Authorization: Bearer $ANA" | jq
MERCHANT=20000000-0000-0000-0000-000000000001   # Volt Electronics

# 3. The merchant asks for 80.00: the credit is held, nothing is owed yet
AUTH=$(curl -s -X POST localhost:8080/admin/card-authorizations -H "Authorization: Bearer $ADM" \
  -H "Idempotency-Key: $(uuidgen)" -H "Content-Type: application/json" \
  -d "{\"cardId\":\"$CARD\",\"merchantId\":\"$MERCHANT\",\"amount\":\"80.00\"}" | jq -r .authorizationId)
curl -s localhost:8080/cards/$CARD -H "Authorization: Bearer $ANA" | jq    # held 80.00

# 4. The merchant captures it: Ana now owes 80.00 more
CAPTURE=$(curl -s -X POST localhost:8080/admin/card-authorizations/$AUTH/capture -H "Authorization: Bearer $ADM" \
  -H "Idempotency-Key: $(uuidgen)" -H "Content-Type: application/json" -d '{"amount":"80.00"}' | jq -r .transactionId)

# 5. A partial refund of 30.00: Ana owes 50.00
curl -s -X POST localhost:8080/admin/card-captures/$CAPTURE/refunds -H "Authorization: Bearer $ADM" \
  -H "Idempotency-Key: $(uuidgen)" -H "Content-Type: application/json" -d '{"amount":"30.00"}' | jq
curl -s localhost:8080/cards/$CARD -H "Authorization: Bearer $ANA" | jq    # owed goes up by 50.00 (on a new stack: owed 50.00, available 4950.00)

# 6. The projection catches up with what Ana owes, and reconciliation (including the card checks) is clean
OWED=$(curl -s localhost:8080/cards/$CARD -H "Authorization: Bearer $ANA" | jq -r .owed)
until [ "$(docker compose exec -T postgres psql -U ledger -d ledger -Atc \
  "SELECT -balance FROM projection_db.wallet_balances WHERE wallet_id = '$CARD'")" = "$OWED" ]; do sleep 1; done
curl -s -X POST localhost:8081/admin/reconciliation/run | jq '{clean, belowMinimum: .belowMinimum.clean, captureMismatch: .captureMismatch.clean}'
```

A card has one owner, so `GET /cards/{id}` of someone else's card is `403`. Replaying a request with the same `Idempotency-Key` returns the same answer and calls the ledger once; the card routes require the key.

The corrupt, reconcile and rebuild story is in the recorded transcript
[`docs/results/m6-reconciliation-drift.txt`](docs/results/m6-reconciliation-drift.txt): break a projection row by hand, watch reconciliation report it, rebuild it from the ledger.

## Results

- **Reconciliation and rebuild:** the [Milestone 6 transcript](docs/results/m6-reconciliation-drift.txt), recorded on a fresh local stack.
- **Load:** [local baseline](docs/results/m7-load-baseline.md). On a laptop in a Docker VM (environment and caveats in the file), 50 RPS held p95 28 ms and p99 71 ms at the Wallet Service, and 100 TPS ran for 5 minutes with 0 failed requests out of 30,402 and a clean reconciliation. Projection lag stayed under 0.3 s at p99, 0.94 s during the spike to 200 RPS. This shows the NFR-PERF targets are met with headroom locally; it does not find the saturation point, and it is not a deployed-environment result.
- **Chaos drills:** `make up-chaos && make chaos` kills the Ledger, Kafka, the Projection and the Wallet Service under load and adds 200 ms of Wallet to Ledger latency. [Transcript](docs/results/m7-chaos-transcript.txt) of a full run (the one recorded), all checks passing: 503s with `Retry-After` and no 500s, the `OutboxBacklog` alert firing and then draining, and exactly one ledger transaction per idempotency key after the Wallet Service was killed mid-burst. Money supply stayed at zero. Recording: [`docs/results/m7-chaos.cast`](docs/results/m7-chaos.cast), played with `asciinema play --idle-time-limit 3 docs/results/m7-chaos.cast` (about 17 minutes of real time).
- **Tracing:** [one transfer across wallet, ledger, outbox publish and projection apply](docs/results/m5-jaeger-end-to-end-trace.png) (Jaeger), and the [Grafana dashboard under a 60 s, 50 RPS run](docs/results/m5-grafana-transfers-overview.png). Local stack, short run; the dashboard is a view of the metrics, not a baseline.

### In pictures

One transfer across the wallet, ledger, outbox publish and projection apply:

![Jaeger trace of one transfer across all services](docs/results/m5-jaeger-end-to-end-trace.png)

The Transfers Overview dashboard while the chaos drills kill and restart services under load:

![Grafana during the chaos drills](docs/results/m7-chaos-grafana.png)

Every number above links to its raw output and environment. Nothing is quoted without one.

## Testing

- `make test` — unit + integration test suites for all three services (Testcontainers/dockertest manage their own ephemeral Postgres/Kafka; no `docker compose` stack required).
- `make up && make test-e2e` — end-to-end suite (`tests/e2e/`) against the full running stack. Requires `make up` first; never run by `make test` or CI.
- `make load`, `make load-throughput`, `make load-spike` — k6 load profiles, run in Docker against a running stack. Each ends with a reconciliation check that gates the result. Set `BASE_URL`, `LEDGER_URL`, `USER_TOKEN` and `ADMIN_TOKEN` to aim them at another deployment.
- `make up-chaos && make chaos` — failure drills under load (`scripts/chaos.sh`); stops and starts containers, so use a dev stack.
- `make lint` and `make fmt` — linters and formatters for every module.
- If `make test-e2e` fails with 401/403 errors, `keys/private.pem` and `keys/public.pem` are probably an out-of-sync pair. Regenerate both together with `rm -f keys/private.pem keys/public.pem && ./scripts/generate-jwt.sh 00000000-0000-0000-0000-000000000001`, then `docker compose restart wallet-service` if the stack was already running (so it picks up the new public key).

## Observability

```sh
make up-obs    # the stack plus Jaeger, Prometheus and Grafana
```

| Tool | URL |
|---|---|
| Grafana (dashboard: Transfers Overview) | http://localhost:3000 (anonymous viewer; admin / admin) |
| Jaeger (traces) | http://localhost:16686 |
| Prometheus | http://localhost:9090 |

`make down-obs` stops it. `scripts/verify-trace.sh` checks that a transfer produces one trace across all three services.

## Docs map

| Doc | What is in it |
|---|---|
| [`docs/SPEC.md`](docs/SPEC.md) | Requirements, data model, milestones |
| [`docs/SPEC-v2.md`](docs/SPEC-v2.md) | v2: login, cards, and what comes next |
| [`docs/architecture/`](docs/architecture/overview.md) | Overview and data flow, with diagrams |
| [`docs/decisions/`](docs/decisions/README.md) | Architecture decision records |
| [`docs/api/`](docs/api/README.md) | OpenAPI spec for the Wallet API |
| [`docs/api/testing-guide.md`](docs/api/testing-guide.md) | Tokens and curl examples |
