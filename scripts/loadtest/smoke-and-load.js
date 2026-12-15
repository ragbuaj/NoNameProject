// k6 Smoke & Load Test Script for NoNameProject API
//
// Usage:
//   # Smoke test (default 5 VUs for 30s)
//   k6 run -e BASE_URL=https://staging.example.com -e ACCESS_TOKEN=<jwt> -e MODE=smoke scripts/loadtest/smoke-and-load.js
//
//   # Full load test (ramp to 50 VUs)
//   k6 run -e BASE_URL=https://staging.example.com -e ACCESS_TOKEN=<jwt> scripts/loadtest/smoke-and-load.js

import http from 'k6/http';
import { check, group, sleep } from 'k6';

const BASE_URL = (__ENV.BASE_URL || 'http://localhost:8080').replace(/\/+$/, '');
const ACCESS_TOKEN = __ENV.ACCESS_TOKEN || '';
const MODE = (__ENV.MODE || 'load').toLowerCase();

const smokeScenario = {
  smoke: {
    executor: 'constant-vus',
    vus: 5,
    duration: '30s',
  },
};

const loadScenario = {
  load: {
    executor: 'ramping-vus',
    startVUs: 5,
    stages: [
      { duration: '30s', target: 25 },
      { duration: '1m', target: 50 },
      { duration: '30s', target: 50 },
      { duration: '30s', target: 0 },
    ],
    gracefulRampDown: '10s',
  },
};

export const options = {
  scenarios: MODE === 'smoke' ? smokeScenario : loadScenario,
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<300'],
    'http_req_duration{endpoint:readyz}': ['p(95)<100'],
    'http_req_duration{endpoint:assets}': ['p(95)<300'],
    'http_req_duration{endpoint:work_orders}': ['p(95)<300'],
    'http_req_duration{endpoint:stock_items}': ['p(95)<300'],
  },
};

function authHeaders() {
  const headers = {
    Accept: 'application/json',
  };
  if (ACCESS_TOKEN) {
    headers.Authorization = `Bearer ${ACCESS_TOKEN}`;
  }
  return headers;
}

export default function () {
  const headers = authHeaders();

  group('health', () => {
    const res = http.get(`${BASE_URL}/readyz`, {
      tags: { endpoint: 'readyz' },
    });
    check(res, {
      'readyz status 200': (r) => r.status === 200,
    });
  });

  group('assets', () => {
    const res = http.get(`${BASE_URL}/api/v1/assets?limit=25`, {
      headers,
      tags: { endpoint: 'assets' },
    });
    check(res, {
      'assets status 200': (r) => r.status === 200,
      'assets body non-empty': (r) => r.body && r.body.length > 0,
    });
  });

  group('work_orders', () => {
    const res = http.get(`${BASE_URL}/api/v1/work-orders?limit=25`, {
      headers,
      tags: { endpoint: 'work_orders' },
    });
    check(res, {
      'work-orders status 200': (r) => r.status === 200,
      'work-orders body non-empty': (r) => r.body && r.body.length > 0,
    });
  });

  group('stock_items', () => {
    const res = http.get(`${BASE_URL}/api/v1/stock/items?limit=25`, {
      headers,
      tags: { endpoint: 'stock_items' },
    });
    check(res, {
      'stock-items status 200': (r) => r.status === 200,
      'stock-items body non-empty': (r) => r.body && r.body.length > 0,
    });
  });

  sleep(0.5);
}
