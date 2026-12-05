#!/usr/bin/env bash
# Verify NFR-OBS-5: a transfer is traceable end to end across all three
# services. Requires the observability stack (make up-obs) and at least one
# transfer already executed.
set -euo pipefail

JAEGER_URL="${JAEGER_URL:-http://localhost:16686}"
TIMEOUT="${VERIFY_TRACE_TIMEOUT:-30}"
EXPECTED_SERVICES=("wallet-service" "ledger-service" "projection-service")

# Jaeger 2.23+ serves only the v3 query API, which answers in OTLP JSON and needs an explicit time window.
iso() { date -u -d "@$1" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -r "$1" +%Y-%m-%dT%H:%M:%SZ; }

# Pick the newest trace that is actually a transfer. Selecting purely by
# recency picks up health-check, actuator-scrape, and scheduled-task traces,
# which have no downstream spans by design.
JQ_SELECT_TRANSFER='
  [ .result.resourceSpans[]?
    | (.resource.attributes[] | select(.key == "service.name") | .value.stringValue) as $svc
    | .scopeSpans[].spans[]
    | {trace: .traceId, svc: $svc, name: .name, start: (.startTimeUnixNano | tonumber)} ]
  | group_by(.trace)
  | map(select(any(.[]; .name | ascii_downcase | contains("/transfers"))))
  | (max_by(map(.start) | min) // empty)
  | {traceID: .[0].trace, services: (map(.svc) | unique)}
'

deadline=$((SECONDS + TIMEOUT))
trace=""
trace_id=""
services=""
missing=""

while :; do
  now=$(date +%s)
  response=$(curl -s -w '\n%{http_code}' -G "${JAEGER_URL}/api/v3/traces" \
    --data-urlencode "query.service_name=wallet-service" \
    --data-urlencode "query.start_time_min=$(iso $((now - 3600)))" \
    --data-urlencode "query.start_time_max=$(iso $((now + 60)))" \
    --data-urlencode "query.num_traces=50") || true
  code=${response##*$'\n'}
  case "$code" in
    200) trace=$(printf '%s' "${response%$'\n'*}" | jq -c "$JQ_SELECT_TRANSFER") ;;
    404) trace="" ;; # v3 answers 404 when no trace matches
    *)
      echo "FAIL: cannot query Jaeger at ${JAEGER_URL} (HTTP ${code:-none}) — is 'make up-obs' running?" >&2
      exit 1
      ;;
  esac

  if [ -n "$trace" ]; then
    trace_id=$(printf '%s' "$trace" | jq -r '.traceID')
    services=$(printf '%s' "$trace" | jq -r '.services[]')
    missing=""
    for svc in "${EXPECTED_SERVICES[@]}"; do
      printf '%s\n' "$services" | grep -qx "$svc" || missing="${missing}${svc} "
    done
    if [ -z "$missing" ]; then
      echo "PASS: NFR-OBS-5 — transfer trace ${trace_id} spans all three services"
      exit 0
    fi
  fi

  # Spans arrive via the OTel batch exporter, so a fresh transfer's downstream
  # spans land a few seconds after the response. Retry before declaring failure.
  [ "$SECONDS" -lt "$deadline" ] || break
  sleep 2
done

if [ -z "$trace" ]; then
  echo "FAIL: no transfer trace found in the last hour — run a transfer first" >&2
  exit 1
fi

echo "trace ${trace_id} contains services:" >&2
printf '  %s\n' $services >&2
for svc in $missing; do
  echo "FAIL: trace ${trace_id} has no spans from ${svc}" >&2
done
echo "FAIL: the end-to-end trace is broken — NFR-OBS-5 not satisfied" >&2
exit 1
