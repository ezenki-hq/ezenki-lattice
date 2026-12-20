# Third-party frontend notices

The Data Dashboard frontend uses the following packages. Their complete license texts are shipped in the pinned npm package distributions in `node_modules` after `npm ci`; the source distributions are not bundled into the Go runtime assets.

| Package | Version | License |
| --- | --- | --- |
| Tailwind CSS and `@tailwindcss/cli` | 4.3.5 | MIT |
| esbuild | 0.28.2 | MIT |
| Playwright Test | 1.66.1 | Apache-2.0 |
| `@sparticuz/chromium` | 158.0.1 | MIT |

The Admin Dashboard supplies the shared HTMX and Alpine.js runtime assets. See [`dashboard/THIRD_PARTY_NOTICES.md`](../dashboard/THIRD_PARTY_NOTICES.md) for those notices.
