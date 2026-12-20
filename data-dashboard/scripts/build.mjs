import { build } from 'esbuild';

await build({
  entryPoints: ['frontend/app.js'],
  outfile: 'static/dist/app.js',
  bundle: true,
  minify: true,
  platform: 'browser',
  target: ['es2022'],
  legalComments: 'none',
});
