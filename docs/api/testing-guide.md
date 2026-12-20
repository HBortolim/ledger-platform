# Local Testing Guide

How to generate JWT tokens and test the wallet-service endpoints from the command line.

## Prerequisites

- `openssl` — for key pair generation and token signing
- `curl` — for HTTP requests
- Java 21+ and Maven — to run the service
- The service running on `localhost:8080` (see [Starting the service](#starting-the-service))

---

## 1. Generate the RSA key pair and a JWT

All commands run from the **repo root** (`ledger-platform/`).

### Or log in

The seeded users can get a token without the script. The password is `DEMO_PASSWORD` in `docker-compose.yml`:

```sh
TOKEN=$(curl -s -X POST localhost:8080/auth/login -H "Content-Type: application/json" \
  -d '{"email":"ana@example.com","password":"demo-password"}' | jq -r .token)
ADMIN_TOKEN=$(curl -s -X POST localhost:8080/auth/login -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"demo-password"}' | jq -r .token)
```

### Generate a user token

```sh
TOKEN=$(./scripts/generate-jwt.sh 10000000-0000-0000-0000-000000000001)
```

On first run the script creates `keys/private.pem` and `keys/public.pem` automatically.
Subsequent runs reuse the existing key pair.

The token encodes:

| Claim | Value |
|-------|-------|
| `sub` | the user ID you passed (must be a UUID) |
| `role` | `user` (default) |
| `iat` | current Unix timestamp |
| `exp` | `iat + 86400` (valid for 24 hours) |

### Generate an admin token

```sh
ADMIN_TOKEN=$(./scripts/generate-jwt.sh 10000000-0000-0000-0000-000000000001 admin)
```

Pass any user UUID as the first argument and `admin` as the second. The `role: admin`
claim is required for deposits, withdrawals and the projection rebuild.

### Inspect a token

To decode the payload without a dedicated tool:

```sh
echo $TOKEN | cut -d. -f2 | python3 -c "import sys,base64; print(base64.urlsafe_b64decode(sys.stdin.read().strip()+'==').decode())" | python3 -m json.tool
```

Example output:

```json
{
    "sub": "10000000-0000-0000-0000-000000000001",
    "role": "user",
    "iat": 1748563200,
    "exp": 1748649600
}
```

---

## 2. Starting the service

Run from `services/wallet-service/`. The service needs to find the public key — the
path defaults to `keys/public.pem` relative to the working directory, so point it at
the key the script generated:

```sh
cd services/wallet-service
JWT_PUBLIC_KEY_PATH=../../keys/public.pem mvn spring-boot:run
```

The service is ready when you see `Started WalletServiceApplication` in the logs.

---

## 3. Testing the endpoints

### Public paths — no token required

```sh
curl -s http://localhost:8080/health/live
# {"status":"UP"}

curl -s http://localhost:8080/health/ready
# {"status":"UP"}
```

---

### Authentication checks

**No token → 401:**
```sh
curl -s -o /dev/null -w "%{http_code}\n" \
  -X POST http://localhost:8080/wallets \
  -H "Content-Type: application/json" \
  -d '{"ownerId":"10000000-0000-0000-0000-000000000001","currency":"USD"}'
# 401
```

**Tampered token → 401:**
```sh
curl -s -o /dev/null -w "%{http_code}\n" \
  -X POST http://localhost:8080/wallets \
  -H "Authorization: Bearer ${TOKEN}tampered"
# 401
```

**Wrong user in token trying to create a wallet for another user → 403:**
```sh
OTHER_TOKEN=$(./scripts/generate-jwt.sh 20000000-0000-0000-0000-000000000002)

curl -s -o /dev/null -w "%{http_code}\n" \
  -X POST http://localhost:8080/wallets \
  -H "Authorization: Bearer $OTHER_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"ownerId":"10000000-0000-0000-0000-000000000001","currency":"USD"}'
# 403 — token sub doesn't match ownerId
```

---

### `POST /wallets` — Create wallet

The only implemented endpoint. The `ownerId` in the request body **must match** the
`sub` claim in the JWT.

```sh
curl -s -X POST http://localhost:8080/wallets \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "ownerId": "10000000-0000-0000-0000-000000000001",
    "currency": "USD"
  }' | python3 -m json.tool
```

Expected `201 Created`:

```json
{
    "walletId": "019703a1-...",
    "ownerId": "10000000-0000-0000-0000-000000000001",
    "currency": "USD",
    "status": "ACTIVE",
    "createdAt": "2026-05-30T10:00:00.000Z"
}
```

**Validation errors:**

```sh
# Unsupported currency → 422
curl -s -X POST http://localhost:8080/wallets \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"ownerId":"10000000-0000-0000-0000-000000000001","currency":"BRL"}'
```

---

### Every endpoint

All Wallet Service endpoints are implemented. Their requests, responses and error codes are in the
[OpenAPI spec](wallet-service.openapi.yaml). Authentication is enforced first: a missing or invalid
token is `401` before anything else.

```sh
# No token -> 401
curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/wallets/some-id/balance
# 401
```

---

## 4. Key pair lifecycle

| File | Tracked in git | Purpose |
|------|---------------|---------|
| `keys/private.pem` | No (`keys/.gitignore`) | Signs tokens: the script uses it, and so does the Wallet Service for `POST /auth/login` (compose mounts it read-only) |
| `keys/public.pem` | Yes (safe to commit) | Verifies tokens; loaded by the service at startup |

To rotate the key pair, delete both files and re-run `./scripts/generate-jwt.sh`.
All previously issued tokens will be invalid (they were signed with the old private key).