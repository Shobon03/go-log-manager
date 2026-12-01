export const BASE_URL = (__ENV.BASE_URL || 'http://localhost:3000').replace(/\/+$/, '');

export const SERVICES = [
  'api-gateway',
  'billing',
  'auth-service',
  'order-service',
  'payment-service',
  'worker',
  'notification-service',
];

export const LEVELS = ['DEBUG', 'INFO', 'WARN', 'ERROR'];

export const FTS_QUERIES = [
  'timeout stripe',
  'connection refused',
  'deadlock',
  'cache miss',
  'stripe webhook',
  'slow query',
];

const MESSAGES = {
  DEBUG: [
    'cache miss for session key in redis cluster',
    'cache hit for user profile lookup',
    'sql query prepared and dispatched to replica',
    'jwt token parsed and claims validated',
    'http keep-alive connection reused from pool',
  ],
  INFO: [
    'request received on public endpoint',
    'order created and queued for fulfillment',
    'payment intent confirmed via stripe webhook',
    'user authentication succeeded with refresh token',
    'background job completed within sla',
    'cache miss triggered upstream fetch and warm-up',
  ],
  WARN: [
    'high latency detected connecting to stripe api',
    'retry attempt scheduled after transient upstream timeout',
    'cache miss spike observed on hot partition',
    'database connection pool utilization above 80 percent',
    'slow query threshold exceeded on orders lookup',
  ],
  ERROR: [
    'timeout connecting to stripe payment gateway',
    'connection refused while dialing postgres replica',
    'deadlock detected during concurrent inventory update',
    'failed to charge customer card: stripe timeout',
    'connection refused by auth-service grpc endpoint',
    'deadlock aborted transaction on billing ledger',
  ],
};

const METHODS = ['GET', 'POST', 'PUT', 'DELETE'];
const REGIONS = ['sa-east-1', 'us-east-1', 'eu-west-1'];

export function randomItem(arr) {
  return arr[Math.floor(Math.random() * arr.length)];
}

export function randomInt(min, max) {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

function pickWeightedLevel() {
  const r = Math.random();
  if (r < 0.20) return 'DEBUG';
  if (r < 0.75) return 'INFO';
  if (r < 0.90) return 'WARN';
  return 'ERROR';
}

export function buildLogEntry() {
  const service = randomItem(SERVICES);
  const level = pickWeightedLevel();
  const message = randomItem(MESSAGES[level]);
  const metadata = {
    region: randomItem(REGIONS),
    latency_ms: randomInt(2, 450),
    method: randomItem(METHODS),
    retries: level === 'ERROR' || level === 'WARN' ? randomInt(1, 4) : 0,
  };

  // Only valid domain.LogEntry fields (handler enables DisallowUnknownFields).
  return {
    timestamp: new Date().toISOString(),
    level,
    service,
    message,
    metadata,
  };
}

export function buildLogBatch(minSize = 50, maxSize = 200) {
  const size = randomInt(minSize, maxSize);
  const batch = new Array(size);
  for (let i = 0; i < size; i++) {
    batch[i] = buildLogEntry();
  }
  return batch;
}

export function buildTimeWindow(maxDaysBack = 7) {
  const now = Date.now();
  const spanHours = randomInt(1, 48);
  const offsetHours = randomInt(0, Math.max(0, maxDaysBack * 24 - spanHours));
  const to = new Date(now - offsetHours * 3600 * 1000);
  const from = new Date(to.getTime() - spanHours * 3600 * 1000);
  return {
    from: from.toISOString(),
    to: to.toISOString(),
  };
}

export function encodeQuery(params) {
  return Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== null && v !== '')
    .map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`)
    .join('&');
}
