import { build } from "esbuild";
import { copyFileSync, mkdirSync } from "node:fs";

mkdirSync("dist/assets", { recursive: true });
await build({
  entryPoints: ["src/main.ts"],
  bundle: true,
  minify: true,
  sourcemap: false,
  target: "es2022",
  outfile: "dist/assets/app.js",
});
await build({
  entryPoints: ["src/styles.css"],
  bundle: true,
  minify: true,
  outfile: "dist/assets/app.css",
});
copyFileSync("index.html", "dist/index.html");
copyFileSync("../assets/favicon.svg", "dist/favicon.svg");
copyFileSync("../assets/app-icon-512.png", "dist/app-icon-512.png");
console.log("web build ok");
