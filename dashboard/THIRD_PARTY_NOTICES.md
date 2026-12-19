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

Use `npm ci` and `npm ls --all --json` with the pinned lockfile to enumerate
transitive packages and their license metadata when redistributing compiled
bundles. The generated JavaScript retains legal comments with esbuild's
`legalComments: "eof"` setting.
