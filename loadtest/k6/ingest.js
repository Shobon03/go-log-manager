import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';
import { BASE_URL, buildLogBatch } from './lib/data.js';

// Treat 202 (Accepted) and 429 (expected backpressure) as non-failing HTTP statuses
// while tracking 429 and 5xx explicitly in custom metrics.
const expectedStatuses = http.expectedStatuses(202, 429);

const acceptedRequests = new Counter('ingest_accepted_total');
const rateLimitedRequests = new Counter('ingest_rate_limited_total');
const serverErrors = new Counter('ingest_server_errors_total');
const clientErrors = new Counter('ingest_client_errors_total');
const logsAccepted = new Counter('ingest_logs_accepted_total');

const rateLimitedRate = new Rate('ingest_rate_limited_rate');
const serverErrorRate = new Rate('ingest_server_error_rate');
const ingestLatency = new Trend('ingest_latency_ms', true);

const MIN_BATCH = Number(__ENV.MIN_BATCH || 50);
const MAX_BATCH = Number(__ENV.MAX_BATCH || 200);

export const options = {
  stages: [
    { duration: '20s', target: 10 }, // warm-up
    { duration: '30s', target: 30 }, // steady load
    { duration: '30s', target: 60 }, // high throughput
    { duration: '30s', target: 100 }, // peak / backpressure probe
    { duration: '20s', target: 0 }, // cool-down
  ],
  thresholds: {
    ingest_latency_ms: ['p(95)<250', 'p(99)<600'],
    ingest_server_error_rate: ['rate<0.01'],
    checks: ['rate>0.99'],
  },
};

export default function () {
  const batch = buildLogBatch(MIN_BATCH, MAX_BATCH);
  const res = http.post(`${BASE_URL}/api/v1/logs`, JSON.stringify(batch), {
    headers: { 'Content-Type': 'application/json' },
    responseCallback: expectedStatuses,
    tags: { endpoint: 'ingest' },
  });

  ingestLatency.add(res.timings.duration);

  const isAccepted = res.status === 202;
  const isRateLimited = res.status === 429;
  const isServerError = res.status >= 500 || res.status === 0;

  if (isAccepted) {
    acceptedRequests.add(1);
    logsAccepted.add(batch.length);
  } else if (isRateLimited) {
    rateLimitedRequests.add(1);
  } else if (isServerError) {
    serverErrors.add(1);
  } else {
    clientErrors.add(1);
  }

  rateLimitedRate.add(isRateLimited);
  serverErrorRate.add(isServerError);

  check(res, {
    'status is 202 or 429 (expected backpressure)': (r) => r.status === 202 || r.status === 429,
  });

  sleep(0.05);
}
