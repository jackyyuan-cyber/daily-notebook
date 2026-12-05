#!/usr/bin/env bun
// Publishes a new version: builds the app, signs the update and uploads it to
// the releases/ folder of the sync bucket, which installed copies check
// (update.go).
//
//   bun run release            # this Mac's architecture
//   bun run release -platform darwin/universal
//   bun run release:keygen     # once: create the signing key pair
//
// Publishes to releases/ of the sync bucket (this Mac's sync settings, see
// mygo.config.ts). Reads .env (Bun loads it): DN_RELEASE_SECRET_ID and
// DN_RELEASE_SECRET_KEY, a COS key that may write releases/; optionally
// DN_RELEASE_BUCKET / DN_RELEASE_REGION and DN_UPDATE_PRIVATE_KEY. See
// .env.example.
import { existsSync, readFileSync, copyFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { S3Client } from "bun";

const root = join(import.meta.dir, "..");
const defaultKeyDir = join(homedir(), "Library", "Application Support", "mygo", "update-keys");
const pubFile = join(root, "mygo-update.pub");

function fail(msg: string): never {
  console.error(`\n✗ ${msg}\n`);
  process.exit(1);
}

function run(cmd: string[], env: Record<string, string | undefined> = process.env) {
  const clean = Object.fromEntries(Object.entries(env).filter(([, v]) => v !== undefined)) as Record<string, string>;
  const p = Bun.spawnSync(cmd, { cwd: root, env: clean, stdio: ["inherit", "inherit", "inherit"] });
  if (p.exitCode !== 0) fail(`${cmd.join(" ")} 失败（退出码 ${p.exitCode}）`);
}

const args = process.argv.slice(2);

if (args[0] === "keygen") {
  // The secret stays in ~/Library/Application Support/mygo/update-keys; only
  // the public key goes into the project.
  if (existsSync(join(defaultKeyDir, "mygo-update.key"))) {
    console.log(`已有签名密钥：${defaultKeyDir}，不会覆盖。`);
  } else {
    run(["bunx", "mygo", "keygen"]);
  }
  copyFileSync(join(defaultKeyDir, "mygo-update.pub"), pubFile);
  console.log(`\n已把公钥写入 mygo-update.pub（可以提交）。`);
  console.log(`请把私钥 ${join(defaultKeyDir, "mygo-update.key")} 备份到密码管理器：丢了它，已安装的应用就再也收不到更新。`);
  process.exit(0);
}

// ---- checks before building ----

// Only what passes the checks is published (bun run check).
console.log("运行检查（类型检查、测试）…");
run(["bun", "run", "check"]);

const need = (name: string) => process.env[name]?.trim() || fail(`缺少环境变量 ${name}（写在 .env 里，参考 .env.example）`);
const secretId = need("DN_RELEASE_SECRET_ID");
const secretKey = need("DN_RELEASE_SECRET_KEY");

if (!existsSync(pubFile)) fail("没有 mygo-update.pub。先运行 bun run release:keygen 创建签名密钥");
let privateKey = process.env.DN_UPDATE_PRIVATE_KEY;
if (!process.env.MYGO_UPDATER_PRIVATE_KEY) {
  privateKey ||= join(defaultKeyDir, "mygo-update.key");
  if (!existsSync(privateKey)) fail(`找不到签名私钥 ${privateKey}（或设置 DN_UPDATE_PRIVATE_KEY / MYGO_UPDATER_PRIVATE_KEY）`);
}

type Config = { version: string; updates?: { url: string; s3: { bucket: string; region: string; prefix: string } } };
const config = (await import(join(root, "mygo.config.ts"))).default as Config;
const version = config.version;
if (!config.updates) {
  fail("mygo.config.ts 没有生成 updates 配置：本机还没有连接同步存储桶（或设置 DN_RELEASE_BUCKET / DN_RELEASE_REGION）");
}
const { bucket, region, prefix } = config.updates.s3;
console.log(`发布到 COS：${bucket}（${region}）/ ${prefix}/，存储桶保持私有`);

const changelog = existsSync(join(root, "CHANGELOG.md")) ? readFileSync(join(root, "CHANGELOG.md"), "utf8") : "";
const escaped = version.replace(/\./g, "\\.");
if (!new RegExp(`^## \\[?${escaped}\\]?(\\s|$)`, "m").test(changelog)) {
  fail(`CHANGELOG.md 里没有「## ${version}」这一节：它就是用户看到的更新说明`);
}

const platformArg = args.indexOf("-platform");
const platform = platformArg >= 0 ? args[platformArg + 1]! : `darwin/${process.arch === "arm64" ? "arm64" : "amd64"}`;
const manifestKey = `${prefix}/update-${platform.replace("/", "-")}.json`;

// Signed reads, as the bucket is private (installed apps sign with the sync key).
const cos = new S3Client({
  accessKeyId: secretId,
  secretAccessKey: secretKey,
  bucket,
  region,
  endpoint: `https://${bucket}.cos.${region}.myqcloud.com`,
  virtualHostedStyle: true,
});

async function published(): Promise<{ version: string; url: string } | null> {
  try {
    return (await cos.file(manifestKey).json()) as { version: string; url: string };
  } catch (e) {
    const code = (e as { code?: string }).code;
    if (code === "NoSuchKey" || /not ?found|404/i.test(String(e))) return null;
    if (code === "AccessDenied" || /403|denied/i.test(String(e))) {
      fail(`没有读取 ${manifestKey} 的权限：DN_RELEASE_SECRET_ID 对应的子用户需要 ${prefix}/ 目录的 GetObject 和 PutObject 权限`);
    }
    fail(`读取 ${manifestKey} 失败：${e instanceof Error ? e.message : String(e)}`);
  }
}

const before = await published();
if (before) {
  if (compare(version, before.version) <= 0) {
    fail(`已发布的是 ${before.version}，要发布的 ${version} 不比它新。先在 mygo.config.ts 里改 version`);
  }
  console.log(`已发布 ${before.version} → 即将发布 ${version}`);
} else {
  console.log(`首次发布 ${version}`);
}

// ---- build, sign and upload ----

run(["bunx", "mygo", "build", "-upload", ...args], {
  ...process.env,
  // mygo uploads through COS's S3-compatible API.
  AWS_ACCESS_KEY_ID: secretId,
  AWS_SECRET_ACCESS_KEY: secretKey,
  AWS_SESSION_TOKEN: undefined,
  DN_UPDATE_PRIVATE_KEY: privateKey,
});

// ---- check what installed apps will see ----

const live = await published();
if (!live) fail(`上传完成，但读不到 ${manifestKey}`);
if (live.version !== version) fail(`线上清单仍是 ${live.version}`);
const archiveKey = `${prefix}/${live.url.split("/").pop()}`;
if (!(await cos.file(archiveKey).exists())) fail(`更新包 ${archiveKey} 不在存储桶里`);
console.log(`\n✓ ${version} 已发布到 ${bucket}/${manifestKey}`);
console.log("  已开启同步（连同一个存储桶）的 Mac 会在启动后或 6 小时内发现它，也可以在「设置 → 版本与更新」里手动检查。");

/** Compares versions as semver does, enough for x.y.z and x.y.z-pre.n. */
function compare(a: string, b: string): number {
  const split = (v: string) => {
    const [core, pre] = v.split("-", 2) as [string, string | undefined];
    return { nums: core.split(".").map(Number), pre };
  };
  const x = split(a);
  const y = split(b);
  for (let i = 0; i < 3; i++) {
    const d = (x.nums[i] ?? 0) - (y.nums[i] ?? 0);
    if (d) return Math.sign(d);
  }
  if (x.pre === y.pre) return 0;
  if (!x.pre) return 1;
  if (!y.pre) return -1;
  return x.pre < y.pre ? -1 : 1;
}
