#!/usr/bin/env bun
// Builds the app as it will be released and runs it with its own data (the
// "preview" test profile), to check a packaged build before `bun run release`:
//
//   bun run package:try               # empty data
//   bun run package:try --with-data   # a snapshot of the release data
//
// Nothing is uploaded, and the real notebook is not opened. Extra arguments
// go to `mygo build`, as -platform darwin/universal.
import { join } from "node:path";

const root = join(import.meta.dir, "..");
const args = process.argv.slice(2);
const withData = args.includes("--with-data");
const buildArgs = args.filter((a) => a !== "--with-data");

function run(cmd: string[]) {
  const p = Bun.spawnSync(cmd, { cwd: root, stdio: ["inherit", "inherit", "inherit"] });
  if (p.exitCode !== 0) {
    console.error(`\n✗ ${cmd.join(" ")} 失败`);
    process.exit(1);
  }
}

run(["bunx", "mygo", "build", "-skip-dmg", ...buildArgs]);
if (withData) run(["bun", "scripts/copy-data.ts", "preview"]);

const platform = buildArgs.includes("-platform") ? buildArgs[buildArgs.indexOf("-platform") + 1]!.replace("/", "-") : `darwin-${process.arch === "arm64" ? "arm64" : "amd64"}`;
const exe = join(root, "build", platform, "Daily Notebook.app", "Contents", "MacOS", "Daily Notebook");
console.log(`\n运行打包版（测试数据「Daily Notebook preview」，标题栏显示「测试 · preview」）。退出应用即结束。\n`);
const app = Bun.spawn([exe], { cwd: root, env: { ...process.env, DN_PROFILE: "preview" }, stdio: ["ignore", "inherit", "inherit"] });
await app.exited;
