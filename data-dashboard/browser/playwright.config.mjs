import { defineConfig } from '@playwright/test';
import chromiumBundle, { inflate } from '@sparticuz/chromium';
import { fileURLToPath } from 'node:url';

const executablePath = await chromiumBundle.executablePath();
const packagePath = new URL('../node_modules/@sparticuz/chromium/bin/al2023.tar.br', import.meta.url);
await inflate(fileURLToPath(packagePath));
process.env.LD_LIBRARY_PATH = ['/tmp/al2023/lib', process.env.LD_LIBRARY_PATH].filter(Boolean).join(':');

export default defineConfig({
  testDir: '.',
  testMatch: 'data-dashboard.spec.mjs',
  fullyParallel: false,
  workers: 1,
  timeout: 90_000,
  expect: { timeout: 10_000 },
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:8765',
    browserName: 'chromium',
    launchOptions: { executablePath, args: chromiumBundle.args.filter(arg => !arg.startsWith('--disable-web-security') && !arg.startsWith('--allow-running-insecure-content')) },
    trace: 'retain-on-failure',
  },
  webServer: {
    command: 'set -e; cd ..; /usr/local/go/bin/go build -o /tmp/lattice-data-dashboard-browser ./examples/server; mkdir -p /tmp/lattice-data-dashboard-browser-main; rm -f /tmp/lattice-data-dashboard-browser-main/lattice-data-dashboard-example.db; cd /tmp/lattice-data-dashboard-browser-main; env LATTICE_ADMIN_EMAIL=root@example.test LATTICE_ADMIN_PASSWORD="correct horse battery staple" LATTICE_JWT_SECRET=0123456789abcdef0123456789abcdef LATTICE_CSRF_KEY=abcdef0123456789abcdef0123456789 LATTICE_DATA_DASHBOARD_KEY=0123456789abcdef0123456789abcdef LATTICE_ACCESS_TOKEN_LIFETIME=30m /tmp/lattice-data-dashboard-browser -listen 127.0.0.1:8765 -dev-http',
    url: 'http://127.0.0.1:8765/healthz',
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    stdout: 'pipe',
    stderr: 'pipe',
  },
});
