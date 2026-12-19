import { build } from "esbuild";
import { mkdir, copyFile } from "node:fs/promises";

await mkdir("static/dist/brand", { recursive: true });
await mkdir("static/dist", { recursive: true });
await build({
  entryPoints: ["frontend/runtime.js"],
  outfile: "static/dist/runtime.js",
  bundle: true,
  minify: true,
  platform: "browser",
  format: "iife",
  target: ["es2020"],
  legalComments: "eof",
});
await copyFile("frontend/brand/logo.svg", "static/dist/brand/logo.svg");
await copyFile("frontend/brand/favicon.svg", "static/dist/brand/favicon.svg");
await copyFile("frontend/dashboard.js", "static/dist/dashboard.js");
