// Builds the plugin into dist/: the folder frontends.json names as "dir".
// A frontend is static files only; any build tool that produces them works.
import * as esbuild from "esbuild";
import { cpSync, mkdirSync } from "node:fs";

const watch = process.argv.includes("--watch");
mkdirSync("dist", { recursive: true });
cpSync("index.html", "dist/index.html");
cpSync("src/styles.css", "dist/styles.css");
const options = {
  entryPoints: { main: "src/main.ts" },
  bundle: true, format: "esm", target: "es2022", outdir: "dist",
  minify: !watch, sourcemap: true, logLevel: "info",
};
if (watch) await (await esbuild.context(options)).watch();
else await esbuild.build(options);
