import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';
import {
  BASE_URL,
  FTS_QUERIES,
  LEVELS,
  SERVICES,
  buildLogBatch,
  buildTimeWindow,
  encodeQuery,
  randomInt,
  randomItem,
} from './lib/data.js';

const ingestExpectedStatuses = http.expectedStatuses(202, 429);

const ingestAccepted = new Counter('mixed_ingest_accepted_total');
const ingestRateLimited = new Counter('mixed_ingest_rate_limited_total');
const ingestLogsAccepted = new Counter('mixed_ingest_logs_accepted_total');
const ingestRateLimitedRate = new Rate('mixed_ingest_rate_limited_rate');
const serverErrorRate = new Rate('mixed_server_error_rate');

const ingestLatency = new Trend('mixed_ingest_latency_ms', true);
const searchLatency = new Trend('mixed_search_latency_ms', true);

const MIN_BATCH = Number(__ENV.MIN_BATCH || 50);
const MAX_BATCH = Number(__ENV.MAX_BATCH || 150);

export const options = {
  scenarios: {
    ingest_writers: {
      executor: 'ramping-vus',
      exec: 'ingestScenario',
      startVUs: 5,
      stages: [
        { duration: '20s', target: 15 },
        { duration: '60s', target: 35 },
        { duration: '20s', target: 0 },
      ],
    },
    search_pagination: {
      executor: 'ramping-vus',
      exec: 'paginationScenario',
      startVUs: 2,
      stages: [
        { duration: '20s', target: 8 },
        { duration: '60s', target: 15 },
        { duration: '20s', target: 0 },
      ],
    },
    search_fts: {
      executor: 'ramping-vus',
      exec: 'ftsScenario',
      startVUs: 2,
      stages: [
        { duration: '20s', target: 8 },
        { duration: '60s', target: 15 },
        { duration: '20s', target: 0 },
      ],
    },
    search_combined: {
      executor: 'ramping-vus',
      exec: 'combinedScenario',
      startVUs: 2,
      stages: [
        { duration: '20s', target: 8 },
        { duration: '60s', target: 15 },
        { duration: '20s', target: 0 },
      ],
    },
  },
  thresholds: {
    mixed_ingest_latency_ms: ['p(95)<300', 'p(99)<800'],
    mixed_search_latency_ms: ['p(95)<750', 'p(99)<1800'],
    mixed_server_error_rate: ['rate<0.01'],
    checks: ['rate>0.99'],
  },
};

export function ingestScenario() {
  const batch = buildLogBatch(MIN_BATCH, MAX_BATCH);
  const res = http.post(`${BASE_URL}/api/v1/logs`, JSON.stringify(batch), {
    headers: { 'Content-Type': 'application/json' },
    responseCallback: ingestExpectedStatuses,
    tags: { scenario_type: 'ingest' },
  });

  ingestLatency.add(res.timings.duration);

  const isAccepted = res.status === 202;
  const isRateLimited = res.status === 429;
  const isServerError = res.status >= 500 || res.status === 0;

  if (isAccepted) {
    ingestAccepted.add(1);
    ingestLogsAccepted.add(batch.length);
  } else if (isRateLimited) {
    ingestRateLimited.add(1);
  }

  ingestRateLimitedRate.add(isRateLimited);
  serverErrorRate.add(isServerError);

  check(res, {
    'ingest 202 or 429': (r) => r.status === 202 || r.status === 429,
  });

  sleep(0.05);
}

export function paginationScenario() {
  const pages = randomInt(3, 5);
  let cursor = '';

  for (let i = 0; i < pages; i++) {
    const qs = encodeQuery({ limit: 50, cursor });
    const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
      tags: { scenario_type: 'search_pagination' },
    });

    searchLatency.add(res.timings.duration);
    serverErrorRate.add(res.status >= 500 || res.status === 0);

    let body = null;
    try {
      body = res.json();
    } catch (_) {
      body = null;
    }

    check(res, {
      'pagination 200': (r) => r.status === 200,
    });

    if (!body || !body.has_more || !body.next_cursor) {
      break;
    }
    cursor = body.next_cursor;
  }

  sleep(0.1);
}

export function ftsScenario() {
  const qs = encodeQuery({ q: randomItem(FTS_QUERIES), limit: 50 });
  const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
    tags: { scenario_type: 'search_fts' },
  });

  searchLatency.add(res.timings.duration);
  serverErrorRate.add(res.status >= 500 || res.status === 0);

  check(res, {
    'fts 200': (r) => r.status === 200,
  });

  sleep(0.15);
}

export function combinedScenario() {
  const { from, to } = buildTimeWindow(7);
  const qs = encodeQuery({
    service: randomItem(SERVICES),
    level: randomItem(LEVELS),
    from,
    to,
    limit: 50,
  });
  const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
    tags: { scenario_type: 'search_combined' },
  });

  searchLatency.add(res.timings.duration);
  serverErrorRate.add(res.status >= 500 || res.status === 0);

  check(res, {
    'combined 200': (r) => r.status === 200,
  });

  sleep(0.15);
}
