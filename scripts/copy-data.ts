#!/usr/bin/env bun
// Copies a snapshot of the release app's notebook (notebook.db and media/)
// into the dev app or a test profile, so you can try changes on real data
// without touching it:
//
//   bun run dev:copy-data              # into Daily Notebook Dev
//   bun scripts/copy-data.ts preview   # into the "preview" test profile
//
// The sync settings, the quick capture shortcut and Keychain items are not
// copied: the copy does not sync until you connect it, to a location of its
// own. Whatever the target had is moved to a backup-<time>/ folder first.
import { cpSync, existsSync, mkdirSync, readdirSync, renameSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const support = join(homedir(), "Library", "Application Support");
const release = join(support, "Daily Notebook");
const target = process.argv[2] ?? "dev";
const dir = target === "dev" ? join(support, "Daily Notebook Dev") : join(support, `Daily Notebook ${target}`);
const appName = target === "dev" ? "Daily Notebook Dev" : `Daily Notebook ${target}`;

function fail(msg: string): never {
  console.error(`\n✗ ${msg}\n`);
  process.exit(1);
}

if (!/^[\w-]+$/.test(target)) fail(`目标「${target}」只能是 dev 或一个测试 profile 名`);
if (!existsSync(join(release, "notebook.db"))) fail(`没有找到正式版的数据：${release}/notebook.db`);

// The target's database must not be open while it is replaced.
if (target === "dev" && Bun.spawnSync(["pgrep", "-f", "Daily Notebook Dev.app/Contents/MacOS"]).exitCode === 0) {
  fail("开发版正在运行，先退出它（⌘Q）再复制");
}

mkdirSync(dir, { recursive: true });
const moved = readdirSync(dir).filter((n) => n.startsWith("notebook.db") || n === "media");
if (moved.length) {
  const backup = join(dir, `backup-${new Date().toISOString().replace(/[:.]/g, "-")}`);
  mkdirSync(backup);
  for (const n of moved) renameSync(join(dir, n), join(backup, n));
  console.log(`原有数据已移到 ${backup}`);
}

// sqlite3's online backup: a consistent copy even while the release app writes.
const backup = Bun.spawnSync(["sqlite3", join(release, "notebook.db"), `.backup '${join(dir, "notebook.db").replace(/'/g, "''")}'`], {
  stdio: ["ignore", "inherit", "inherit"],
});
if (backup.exitCode !== 0) fail("复制数据库失败");
if (existsSync(join(release, "media"))) cpSync(join(release, "media"), join(dir, "media"), { recursive: true });

console.log(`✓ 已把正式版数据的快照复制到「${appName}」：${dir}`);
console.log("  同步设置和密钥没有复制，这份数据不会同步，除非你在里面连接一个单独的路径前缀。");
