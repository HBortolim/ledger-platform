// SPEC.md §10.6: ramp from 10 to 200 RPS over 30 s. The system must either hold its SLOs or fail
// fast: no request may take longer than 5 s (note the Wallet Service's own ledger read timeout is
// 5 s, so this line is exactly where a stuck request would surface). Gated on max, not a percentile.
import { createPool, transfer, reconcile, invariantViolations, envInt } from './lib/pool.js';

export const options = {
  setupTimeout: '300s',
  teardownTimeout: '60s',
  scenarios: {
    spike: {
      executor: 'ramping-arrival-rate',
      startRate: 10,
      timeUnit: '1s',
      // Above the 200 RPS peak, so a slowdown is absorbed by idle VUs instead of k6 starting VUs mid-run and
      // dropping arrivals while it does (which would measure the load generator, not the system).
      preAllocatedVUs: 250,
      maxVUs: envInt('MAX_VUS', 1000),
      stages: [
        { target: 200, duration: '30s' },
        { target: 200, duration: '1m' },
        { target: 0, duration: '30s' },
      ],
    },
  },
  thresholds: {
    'http_req_duration{endpoint:transfer}': ['max<5000'],
    // The spike may shed load with errors (fail fast), so the check gate is looser than steady's.
    'checks{endpoint:transfer}': ['rate>0.99'],
    // If k6 runs out of VUs it sends LESS than the target rate; make that a failure, as in the other profiles.
    dropped_iterations: ['count==0'],
    invariant_violations: ['count==0'],
  },
};

export const setup = createPool;
export default function (wallets) { transfer(wallets); }
export function teardown() { invariantViolations.add(0); reconcile(); }
