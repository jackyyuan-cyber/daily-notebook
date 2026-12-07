// Runs the TypeScript sync engine (src/sync/engine.ts) through a scenario
// and records what it did: every sync's counts, the remote objects byte for
// byte, and both devices' tables. crosscheck_test.go replays the same steps
// with the Go engine and must produce the same.
//
// The TypeScript engine is no longer in the tree. To regenerate, bring it
// back for the run (git checkout d4ef123 -- src; bun add -d sql.js), then from
// the repository root:
//   bun internal/syncer/testdata/crosscheck.ts > internal/syncer/testdata/crosscheck.json
import initSqlJs from "sql.js";
import { createHash } from "node:crypto";
import type { Driver, Param } from "../../../src/db/driver";
import { migrate } from "../../../src/db/schema";
import { runSync, TABLES, type Remote } from "../../../src/sync/engine";

const SQL = await initSqlJs();

// A fixed clock, and ids that the Go side can make too: newId's random
// bytes are all the count of ids made so far.
let clock = 0;
Date.now = () => clock;
let ids = 0;
crypto.getRandomValues = (<T extends ArrayBufferView | null>(a: T): T => {
  ids++;
  (a as unknown as Uint8Array).fill(ids % 256);
  return a;
}) as typeof crypto.getRandomValues;

type Value = null | number | string | { $blob: string };
type Step =
  | { op: "clock"; t: number }
  | { op: "exec"; dev: string; sql: string; params?: Value[] }
  | { op: "put"; key: string; body: string }
  | { op: "newRemote"; id: string }
  | { op: "sync"; dev: string; remoteId: string; expect?: unknown }
  | { op: "check"; expect?: unknown };

const b64 = (bytes: Uint8Array) => Buffer.from(bytes).toString("base64");
const unb64 = (s: string) => new Uint8Array(Buffer.from(s, "base64"));
const etagOf = (body: string) => "e" + createHash("sha256").update(body).digest("hex").slice(0, 12);

class MemoryRemote implements Remote {
  objects = new Map<string, { body: string; etag: string }>();
  files = new Set<string>();
  constructor(public id: string) {}
  async pushFile(file: string) {
    this.files.add(file);
  }
  async deleteFile(file: string) {
    this.files.delete(file);
  }
  async list() {
    return { id: this.id, objects: [...this.objects].map(([key, o]) => ({ key, etag: o.etag })) };
  }
  async get(key: string) {
    const o = this.objects.get(key);
    if (!o) throw new Error("not found " + key);
    return o.body;
  }
  async put(key: string, body: string) {
    const etag = etagOf(body);
    this.objects.set(key, { body, etag });
    return etag;
  }
  async del(key: string) {
    this.objects.delete(key);
  }
}

async function device(): Promise<{ d: Driver; db: InstanceType<typeof SQL.Database> }> {
  const db = new SQL.Database();
  const d: Driver = {
    kind: "browser",
    async execute(sql, params) {
      db.run(sql, params as never);
    },
    async query<T>(sql: string, params?: Param[]) {
      const st = db.prepare(sql);
      st.bind(params as never);
      const out: T[] = [];
      while (st.step()) out.push(st.getAsObject() as T);
      st.free();
      return out;
    },
    async transaction(stmts) {
      db.run("BEGIN");
      for (const s of stmts) db.run(s.sql, s.params as never);
      db.run("COMMIT");
    },
  };
  await migrate(d);
  return { d, db };
}

function dump(d: Driver) {
  const rows = async (sql: string) =>
    (await d.query<Record<string, unknown>>(sql)).map((r) => {
      const o: Record<string, unknown> = {};
      for (const [k, v] of Object.entries(r)) o[k] = v instanceof Uint8Array ? { $blob: b64(v) } : v;
      return o;
    });
  return (async () => {
    const out: Record<string, unknown> = {};
    for (const t of Object.keys(TABLES)) out[t] = await rows(`SELECT * FROM ${t} ORDER BY id`);
    out.sync_state = await rows(`SELECT tbl, id, etag, base FROM sync_state ORDER BY tbl, id`);
    out.sync_extra = await rows(`SELECT tbl, id, fields FROM sync_extra ORDER BY tbl, id`);
    out.sync_purged = await rows(`SELECT tbl, id FROM sync_purged ORDER BY tbl, id`);
    out.meta = await rows(`SELECT key, value FROM meta WHERE key IN ('sync_remote', 'last_sync_at') ORDER BY key`);
    return JSON.stringify(out);
  })();
}

// ---------- The scenario ----------

const allBytes = Uint8Array.from({ length: 256 }, (_, i) => i);
const tricky = `Hello <b>&amp;</b> "q" \\ 中文 😀    \u0001\u001f\u007f\t\n\r\b\f /`;
const doc = JSON.stringify({
  type: "doc",
  content: [
    { type: "paragraph", content: [{ type: "text", text: tricky }] },
    { type: "image", attrs: { attachment: "img1" } },
  ],
});

const steps: Step[] = [
  { op: "clock", t: 1000 },
  { op: "exec", dev: "a", sql: `INSERT INTO folders(id, name, sort, created_at, updated_at) VALUES ('f1', 'Work <&>', 1.5, 1, 1)` },
  { op: "exec", dev: "a", sql: `INSERT INTO folders(id, name, parent_id, created_at, updated_at) VALUES ('f2', '计划', 'f1', 1, 2)` },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO notes(id, kind, title, content, plain, tags, open_tasks, folder_id, pinned, thumb, image_count, created_at, updated_at)
          VALUES ('n1', 'note', ?, ?, ?, '["a","标签"]', '["do it"]', 'f2', 1, 'att:img1', 1, 900, 1000)`,
    params: [tricky, doc, tricky],
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO notes(id, kind, title, content, plain, journal_date, created_at, updated_at) VALUES ('j-2026-11-29', 'journal', '', 'day', 'day', '2026-11-29', 1, 1)`,
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO todos(id, title, note, done, due_date, priority, completed_at, sort, created_at, updated_at)
          VALUES ('t1', 'Buy milk 🥛', 'oat\nor soy', 1, '2026-12-01', 2, 1234567890123, 0.30000000000000004, 1, 3)`,
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split, created_at, updated_at)
          VALUES ('x1', 'expense', -1250, 'food', 'café "noodles"', '2026-11-29', 'tr1', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', 1, 1)`,
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at)
          VALUES ('tr1', '东京', '2026-12-20', '2026-12-27', ?, 'JPY', ?, '[{"id":"m1","name":"小王"}]', '', 0, 1, 1)`,
    params: [2000000, 0.048],
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO trips(id, name, budget, cur, rate, created_at, updated_at) VALUES ('tr2', 'tiny', ?, 'USD', ?, 1, 1)`,
    params: [1e21, 1e-7],
  },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO trips(id, name, budget, cur, rate, created_at, updated_at) VALUES ('tr3', 'big', ?, 'EUR', ?, 1, 1)`,
    params: [123456789012345680000, 7.25],
  },
  { op: "exec", dev: "a", sql: `INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at) VALUES ('p1', 'tr1', '酒店', 'housing', 'JPY', 6000000, 2, 1, 1)` },
  { op: "exec", dev: "a", sql: `INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at) VALUES ('s1', 'tr1', 'me', 'm1', 500, '2026-12-27', 1, 1)` },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, end_date, note, cur, rate, created_at, updated_at)
          VALUES ('sub1', 'iCloud+', 2100, 'cloud', 'month', 1, '2026-11-01', '2026-11-01', NULL, '', 'USD', 7.1, 1, 1)`,
  },
  { op: "exec", dev: "a", sql: `INSERT INTO shares(id, slug, public, auto, published_at, created_at, updated_at) VALUES ('n1', 'AbC_-123456789012345', 1, 1, 1000, 1, 1)` },
  {
    op: "exec",
    dev: "a",
    sql: `INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, 256, 1, 1)`,
    params: [{ $blob: b64(allBytes) }],
  },
  { op: "exec", dev: "a", sql: `INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img2', 'image/gif', X'', 0, 0, 0, 1, 1)` },
  { op: "exec", dev: "a", sql: `INSERT INTO media(id, name, mime, file, size, width, height, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1234, 1920, 1080, 1, 1)` },
  // Written by a newer version: fields this one does not know, keys that
  // JavaScript orders first, a repeated key, numbers in odd spellings.
  {
    op: "put",
    key: "todos/t9.json",
    body: `{"id":"t9","title":"From the future","note":"","done":0,"due_date":null,"priority":0,"completed_at":null,"sort":0,"created_at":1,"updated_at":500,"deleted_at":null,"zeta":{"b":1,"a":[1.0,1E3,-0,1e400,0.1,1.5e-7,"\\u00e9\\u2028</script>\\ud83d\\ude00"],"10":true,"2":false,"b":2},"Alpha":"x","10":"ten","2":"two","éclair":1,"😀":2,"01":"not an index"}`,
  },
  // A note from a version without some columns, with one this one lacks.
  {
    op: "put",
    key: "notes/n9.json",
    body: `{"id":"n9","kind":"note","title":"Remote","content":"r","plain":"r","created_at":5,"updated_at":5,"color":"red"}`,
  },
  // Image bytes without base64 padding.
  {
    op: "put",
    key: "attachments/img9.json",
    body: `{"id":"img9","mime":"image/png","data":"AQI","width":1,"height":1,"size":2,"created_at":1,"updated_at":1,"deleted_at":null}`,
  },
  // Not rows: ignored.
  { op: "put", key: "notes/bad.id.json", body: `{}` },
  { op: "put", key: "other/x.json", body: `{}` },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  { op: "clock", t: 2000 },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // B edits the newer version's todo: its fields travel back.
  { op: "exec", dev: "b", sql: `UPDATE todos SET title = 'From the future, edited', updated_at = 600 WHERE id = 't9'` },
  // A clock behind: the trigger moves updated_at past the old one.
  { op: "exec", dev: "b", sql: `UPDATE folders SET name = 'Work', updated_at = 0 WHERE id = 'f1'` },
  // Both edit n1; B's edit is newer.
  { op: "exec", dev: "a", sql: `UPDATE notes SET plain = 'from A', content = 'from A', updated_at = 3000 WHERE id = 'n1'` },
  { op: "exec", dev: "b", sql: `UPDATE notes SET plain = 'from B', content = 'from B', updated_at = 4000 WHERE id = 'n1'` },
  { op: "clock", t: 4500 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "clock", t: 4600 },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },
  { op: "clock", t: 4700 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // Local wins: the remote text is kept as a copy.
  { op: "exec", dev: "a", sql: `UPDATE notes SET plain = 'A again', content = 'A again', updated_at = 8000 WHERE id = 'n1'` },
  { op: "exec", dev: "b", sql: `UPDATE notes SET plain = 'B again', content = 'B again', updated_at = 9000 WHERE id = 'n1'` },
  { op: "clock", t: 9100 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "clock", t: 9200 },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // A journal day written on both: the older becomes a note.
  { op: "exec", dev: "a", sql: `UPDATE notes SET plain = 'A day', content = 'A day', updated_at = 9300 WHERE id = 'j-2026-11-29'` },
  { op: "exec", dev: "b", sql: `UPDATE notes SET plain = 'B day', content = 'B day', updated_at = 9400 WHERE id = 'j-2026-11-29'` },
  { op: "clock", t: 9500 },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "clock", t: 9600 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // Trash, purge, tombstones.
  { op: "clock", t: 10000 },
  { op: "exec", dev: "a", sql: `UPDATE notes SET deleted_at = 10000, updated_at = 10000 WHERE id = 'n1'` },
  { op: "exec", dev: "a", sql: `UPDATE media SET deleted_at = 10000, updated_at = 10000 WHERE id = 'v1'` },
  { op: "exec", dev: "a", sql: `UPDATE attachments SET deleted_at = 10000, updated_at = 10000, data = X'' WHERE id = 'img1'` },
  { op: "exec", dev: "b", sql: `INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n9')` },
  { op: "exec", dev: "b", sql: `DELETE FROM notes WHERE id = 'n9'` },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // A field kept by an older version that this one knows goes into its column.
  {
    op: "exec",
    dev: "b",
    sql: `INSERT INTO sync_extra(tbl, id, fields) VALUES ('todos', 't1', '{"10":1,"note":"adopted","zz":{"y":[1,2],"x":null}}')
          ON CONFLICT(tbl, id) DO UPDATE SET fields = excluded.fields`,
  },
  { op: "exec", dev: "b", sql: `UPDATE todos SET title = 'Buy milk!', updated_at = 11000 WHERE id = 't1'` },
  { op: "clock", t: 11000 },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // Purged on B, edited on A: the edit wins and cancels the purge.
  { op: "exec", dev: "b", sql: `INSERT INTO sync_purged(tbl, id) VALUES ('todos', 't9')` },
  { op: "exec", dev: "b", sql: `DELETE FROM todos WHERE id = 't9'` },
  { op: "exec", dev: "a", sql: `UPDATE todos SET done = 1, updated_at = 12000 WHERE id = 't9'` },
  { op: "clock", t: 12000 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },

  // A wiped and re-created remote; then another remote id on B.
  { op: "newRemote", id: "remote-wiped" },
  { op: "clock", t: 13000 },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "sync", dev: "b", remoteId: "cos:bucket:ap-shanghai:data/" },
  { op: "sync", dev: "a", remoteId: "cos:bucket:ap-shanghai:" },
  { op: "check" },
];

// ---------- Run ----------

let remote = new MemoryRemote("remote-1");
const devices: Record<string, Driver> = { a: (await device()).d, b: (await device()).d };
const param = (v: Value): Param => (v && typeof v === "object" ? unb64(v.$blob) : v) as Param;

for (const s of steps) {
  switch (s.op) {
    case "clock":
      clock = s.t;
      break;
    case "exec":
      await devices[s.dev]!.execute(s.sql, (s.params ?? []).map(param));
      break;
    case "put":
      await remote.put(s.key, s.body);
      break;
    case "newRemote":
      remote = new MemoryRemote(s.id);
      break;
    case "sync": {
      const r = await runSync(devices[s.dev]!, remote, { remoteId: s.remoteId });
      s.expect = { pulled: r.pulled, pushed: r.pushed, deleted: r.deleted, conflicts: r.conflicts, changed: [...r.changed].sort() };
      break;
    }
    case "check":
      s.expect = {
        remote: [...remote.objects].map(([key, o]) => [key, o.etag, o.body]).sort((x, y) => (x[0]! < y[0]! ? -1 : 1)),
        files: [...remote.files].sort(),
        a: await dump(devices.a!),
        b: await dump(devices.b!),
      };
      break;
  }
}

process.stdout.write(JSON.stringify({ ids, steps }, null, 1) + "\n");
