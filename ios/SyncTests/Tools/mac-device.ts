// A "Mac" for trying sync against a folder that stands in for the bucket: the
// Mac app's own engine (src/sync/engine.ts) over a sql.js database kept in a
// file between runs. Plaintext locations only (encryption is the Go side).
//   bun mac-device.ts <bucketDir> <prefix> <dbFile> sync | todo <title> | trash <title> | note <title> <text> | spend <cents> <note> | list
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import initSqlJs from "sql.js";
import type { Driver, Param } from "../../../src/db/driver";
import { migrate } from "../../../src/db/schema";
import { runSync, type Remote } from "../../../src/sync/engine";
import { newId } from "../../../src/lib/id";

const [bucket, prefix, dbFile, cmd, ...args] = process.argv.slice(2) as string[];
const SQL = await initSqlJs();
const db = existsSync(dbFile!) ? new SQL.Database(readFileSync(dbFile!)) : new SQL.Database();
const norm = (p: Param[] = []) => p.map((v) => (typeof v === "boolean" ? (v ? 1 : 0) : v));
const d: Driver = {
  kind: "browser",
  async execute(sql, params) {
    db.run(sql, norm(params));
  },
  async query<T>(sql: string, params?: Param[]) {
    const st = db.prepare(sql);
    st.bind(norm(params));
    const out: T[] = [];
    while (st.step()) out.push(st.getAsObject() as T);
    st.free();
    return out;
  },
  async transaction(stmts) {
    db.run("BEGIN");
    for (const s of stmts) db.run(s.sql, norm(s.params));
    db.run("COMMIT");
  },
};
await migrate(d);

const root = resolve(bucket!, prefix!);
const md5 = (b: Uint8Array | string) => new Bun.CryptoHasher("md5").update(b).digest("hex");
function walk(dir: string, out: string[] = []): string[] {
  if (!existsSync(dir)) return out;
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (!name.startsWith(".")) out.push(p);
  }
  return out;
}
const remote: Remote = {
  async list() {
    const meta = JSON.parse(readFileSync(join(root, "sync.json"), "utf8"));
    if (meta.encryption !== "none") throw new Error("this stand-in Mac only reads plaintext locations");
    const data = join(root, "data") + "/";
    return { id: meta.id, objects: walk(data).map((p) => ({ key: p.slice(data.length), etag: md5(readFileSync(p)) })) };
  },
  async get(key) {
    return readFileSync(join(root, "data", key), "utf8");
  },
  async put(key, body) {
    const p = join(root, "data", key);
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, body);
    return md5(body);
  },
  async del(key) {
    rmSync(join(root, "data", key), { force: true });
  },
};

const t = Date.now();
const today = new Date(t - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 10);
switch (cmd) {
  case "sync": {
    const r = await runSync(d, remote, { remoteId: `dir:${root}` });
    console.log(`mac sync: pulled ${r.pulled}, pushed ${r.pushed}, deleted ${r.deleted}, conflicts ${r.conflicts}`);
    break;
  }
  case "todo":
    await d.execute(`INSERT INTO todos(id, title, due_date, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, [newId(), args[0]!, today, t, t, t]);
    break;
  case "trash":
    await d.execute(`UPDATE todos SET deleted_at = ?, updated_at = ? WHERE title = ?`, [t, t, args[0]!]);
    break;
  case "note": {
    const doc = { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: args[1]! }] }] };
    await d.execute(`INSERT INTO notes(id, kind, title, content, plain, created_at, updated_at) VALUES (?, 'note', ?, ?, ?, ?, ?)`, [newId(), args[0]!, JSON.stringify(doc), args[1]!, t, t]);
    break;
  }
  case "spend":
    await d.execute(`INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, 'expense', ?, 'food', ?, ?, ?, ?)`, [newId(), Number(args[0]), args[1]!, today, t, t]);
    break;
  case "list":
    for (const tbl of ["notes", "todos", "transactions", "folders", "attachments"]) {
      const [c] = await d.query<{ n: number; live: number }>(`SELECT COUNT(*) AS n, SUM(deleted_at IS NULL) AS live FROM ${tbl}`);
      console.log(`${tbl}: ${c!.n} rows, ${c!.live ?? 0} live`);
    }
    for (const r of await d.query<{ title: string; done: number; deleted_at: number | null }>(`SELECT title, done, deleted_at FROM todos ORDER BY updated_at DESC LIMIT 8`))
      console.log(`  todo ${r.done ? "[x]" : "[ ]"} ${r.title}${r.deleted_at ? " (deleted)" : ""}`);
    break;
  default:
    throw new Error("unknown command " + cmd);
}
writeFileSync(dbFile!, db.export());
