import http from 'k6/http';
import { check, group, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';
import {
  BASE_URL,
  FTS_QUERIES,
  LEVELS,
  SERVICES,
  buildTimeWindow,
  encodeQuery,
  randomInt,
  randomItem,
} from './lib/data.js';

const paginationLatency = new Trend('search_pagination_ms', true);
const ftsLatency = new Trend('search_fts_ms', true);
const combinedLatency = new Trend('search_combined_ms', true);
const serverErrorRate = new Rate('search_server_error_rate');
const pagesFetched = new Counter('search_pages_fetched_total');

export const options = {
  stages: [
    { duration: '15s', target: 10 },
    { duration: '45s', target: 30 },
    { duration: '30s', target: 50 },
    { duration: '15s', target: 0 },
  ],
  thresholds: {
    http_req_duration: ['p(95)<500', 'p(99)<1200'],
    search_pagination_ms: ['p(95)<250', 'p(99)<600'],
    search_fts_ms: ['p(95)<600', 'p(99)<1500'],
    search_combined_ms: ['p(95)<500', 'p(99)<1200'],
    search_server_error_rate: ['rate<0.01'],
    checks: ['rate>0.99'],
  },
};

function runCursorPagination() {
  group('cursor_pagination', () => {
    const pages = randomInt(3, 5);
    let cursor = '';

    for (let page = 0; page < pages; page++) {
      const qs = encodeQuery({ limit: 50, cursor });
      const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
        tags: { endpoint: 'search', query_type: 'pagination' },
      });

      paginationLatency.add(res.timings.duration);
      serverErrorRate.add(res.status >= 500 || res.status === 0);
      pagesFetched.add(1);

      let body = null;
      try {
        body = res.json();
      } catch (_) {
        body = null;
      }

      check(res, {
        'pagination status is 200': (r) => r.status === 200,
        'pagination has logs array': () => body !== null && Array.isArray(body.logs),
      });

      if (!body || !body.has_more || !body.next_cursor) {
        break;
      }
      cursor = body.next_cursor;
    }
  });
}

function runFullTextSearch() {
  group('full_text_search', () => {
    const q = randomItem(FTS_QUERIES);
    const qs = encodeQuery({ q, limit: 50 });
    const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
      tags: { endpoint: 'search', query_type: 'fts' },
    });

    ftsLatency.add(res.timings.duration);
    serverErrorRate.add(res.status >= 500 || res.status === 0);

    check(res, {
      'fts status is 200': (r) => r.status === 200,
      'fts returns valid json': (r) => {
        try {
          return Array.isArray(r.json('logs'));
        } catch (_) {
          return false;
        }
      },
    });
  });
}

function runCombinedFilters() {
  group('combined_filters', () => {
    const { from, to } = buildTimeWindow(7);
    const qs = encodeQuery({
      service: randomItem(SERVICES),
      level: randomItem(LEVELS),
      from,
      to,
      limit: 50,
    });

    const res = http.get(`${BASE_URL}/api/v1/logs?${qs}`, {
      tags: { endpoint: 'search', query_type: 'combined' },
    });

    combinedLatency.add(res.timings.duration);
    serverErrorRate.add(res.status >= 500 || res.status === 0);

    check(res, {
      'combined status is 200': (r) => r.status === 200,
      'combined returns valid json': (r) => {
        try {
          return Array.isArray(r.json('logs'));
        } catch (_) {
          return false;
        }
      },
    });
  });
}

export default function () {
  const roll = Math.random();
  if (roll < 0.35) {
    runCursorPagination();
  } else if (roll < 0.70) {
    runFullTextSearch();
  } else {
    runCombinedFilters();
  }

  sleep(0.1);
}
