# Frontend third-party notices

The locally bundled frontend dependencies are pinned in `package-lock.json`.
Their source licenses are distributed with the package metadata in npm's cache
and installed `node_modules` tree. The direct dependencies are:

| Package | Version | License |
| --- | --- | --- |
| Tailwind CSS | 4.3.5 | MIT |
| `@tailwindcss/cli` | 4.3.5 | MIT |
| HTMX (`htmx.org`) | 2.0.11 | 0BSD |
| Alpine.js | 3.17.6 | MIT |
| `@alpinejs/focus` | 3.17.6 | MIT |
| esbuild | 0.28.2 | MIT |
| `@playwright/test` | 1.66.1 | Apache-2.0 |
| `@sparticuz/chromium` | 158.0.1 | MIT |
| `github.com/gorilla/csrf` | 1.7.3 | BSD-3-Clause |
| `github.com/gorilla/securecookie` | 1.1.2 | BSD-3-Clause |

Upstream project/license references: [Tailwind CSS](https://github.com/tailwindlabs/tailwindcss), [HTMX](https://github.com/bigskysoftware/htmx), [Alpine.js](https://github.com/alpinejs/alpine), [Alpine Focus](https://github.com/alpinejs/alpine/tree/main/packages/focus), [esbuild](https://github.com/evanw/esbuild), [Playwright](https://github.com/microsoft/playwright), [serverless Chromium](https://github.com/Sparticuz/chromium), [gorilla/csrf](https://github.com/gorilla/csrf), and [gorilla/securecookie](https://github.com/gorilla/securecookie). Verify package metadata from the exact locked releases before redistributing.

Use `npm ci` and `npm ls --all --json` with the pinned lockfile to enumerate
transitive packages and their license metadata when redistributing compiled
bundles. The generated JavaScript retains legal comments with esbuild's
`legalComments: "eof"` setting.
