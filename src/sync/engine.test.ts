// Two devices, one remote: run with `bun test`.
import { beforeEach, describe, expect, test } from "bun:test";
import initSqlJs from "sql.js";
import type { Driver, Param, Row } from "../db/driver";
import { migrate } from "../db/schema";
import { runSync, type Remote } from "./engine";

const SQL = await initSqlJs();

async function device(): Promise<Driver> {
  const db = new SQL.Database();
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
  return d;
}

let remotes = 0;
class MemoryRemote implements Remote {
  id = `remote-${++remotes}`;
  objects = new Map<string, { body: string; etag: string }>();
  files = new Set<string>();
  log: string[] = [];
  private n = 0;
  async pushFile(file: string) {
    this.files.add(file);
    this.log.push(`file:${file}`);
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
    this.log.push(`put:${key}`);
    const etag = `e${++this.n}`;
    this.objects.set(key, { body, etag });
    return etag;
  }
  async del(key: string) {
    this.objects.delete(key);
  }
}

let remote: MemoryRemote;
let a: Driver;
let b: Driver;
const sync = (d: Driver, remoteId = "r1") => runSync(d, remote, { remoteId });

async function addNote(d: Driver, id: string, title: string, plain: string, t: number, extra: Partial<Row> = {}) {
  await d.execute(
    `INSERT INTO notes(id, kind, title, content, plain, journal_date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
    [id, (extra.kind as string) ?? "note", title, plain, plain, (extra.journal_date as string) ?? null, t, t],
  );
}

async function editNote(d: Driver, id: string, plain: string, t: number) {
  await d.execute(`UPDATE notes SET plain = ?, content = ?, updated_at = ? WHERE id = ?`, [plain, plain, t, id]);
}

const notes = (d: Driver) => d.query<Row>(`SELECT id, title, plain, deleted_at FROM notes ORDER BY title, id`);

beforeEach(async () => {
  remote = new MemoryRemote();
  a = await device();
  b = await device();
});

describe("sync", () => {
  test("copies every table to a new device", async () => {
    await addNote(a, "n1", "Hello", "world", 1000);
    await a.execute(`INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 1)`);
    await a.execute(
      `INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at) VALUES ('x1', 'expense', 1250, 'food', '2026-11-29', 1, 1)`,
    );
    await a.execute(`INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)`);
    const r1 = await sync(a);
    expect(r1.pushed).toBe(4);
    expect(remote.objects.has("notes/n1.json")).toBe(true);

    const r2 = await sync(b);
    expect(r2.pulled).toBe(4);
    expect(r2.pushed).toBe(0);
    expect(await notes(b)).toEqual([{ id: "n1", title: "Hello", plain: "world", deleted_at: null }]);
    expect((await b.query(`SELECT amount FROM transactions`))[0]).toEqual({ amount: 1250 });
  });

  test("a subscription charge recorded on two devices before they sync stays one record", async () => {
    await a.execute(
      `INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, created_at, updated_at)
       VALUES ('sub1', 'iCloud+', 2100, 'cloud', 'month', 1, '2026-11-01', '2026-11-01', 1, 1)`,
    );
    const charge = (d: Driver, date: string, t: number) =>
      d.execute(
        `INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, created_at, updated_at)
         VALUES (?, 'expense', 2100, 'cloud', 'iCloud+', ?, 'sub1', ?, ?)`,
        [`sub1-${date.replaceAll("-", "")}`, date, t, t],
      );
    await charge(a, "2026-11-01", 10);
    await sync(a);
    await sync(b);
    expect(await b.query(`SELECT name, unit, every, start_date FROM subscriptions`)).toEqual([
      { name: "iCloud+", unit: "month", every: 1, start_date: "2026-11-01" },
    ]);
    // Both devices open on Dec 1 and record that day's charge, offline.
    await charge(a, "2026-12-01", 20);
    await charge(b, "2026-12-01", 30);
    await sync(a);
    await sync(b);
    await sync(a);
    for (const d of [a, b]) {
      expect(await d.query(`SELECT id, sub_id FROM transactions WHERE deleted_at IS NULL ORDER BY date`)).toEqual([
        { id: "sub1-20261101", sub_id: "sub1" },
        { id: "sub1-20261201", sub_id: "sub1" },
      ]);
    }
  });

  test("trips, their plan, settlements and split bills reach the other device", async () => {
    await a.execute(
      `INSERT INTO trips(id, name, budget, cur, rate, members, created_at, updated_at)
       VALUES ('tr1', '东京', 2000000, 'JPY', 0.048, '[{"id":"m1","name":"小王"}]', 1, 1)`,
    );
    await a.execute(
      `INSERT INTO trip_plans(id, trip_id, title, cur, amount, created_at, updated_at) VALUES ('p1', 'tr1', '酒店', 'JPY', 6000000, 1, 1)`,
    );
    await a.execute(
      `INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at)
       VALUES ('s1', 'tr1', 'me', 'm1', 500, '2026-12-27', 1, 1)`,
    );
    await a.execute(
      `INSERT INTO transactions(id, type, amount, category, date, trip_id, plan_id, cur, orig_amount, payer, split, created_at, updated_at)
       VALUES ('x2', 'expense', 144000, 'housing', '2026-12-20', 'tr1', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', 1, 1)`,
    );
    expect((await sync(a)).pushed).toBe(4);
    expect((await sync(b)).pulled).toBe(4);
    expect(await b.query(`SELECT name, rate, members FROM trips`)).toEqual([
      { name: "东京", rate: 0.048, members: '[{"id":"m1","name":"小王"}]' },
    ]);
    expect(await b.query(`SELECT amount, trip_id, plan_id, cur, orig_amount, payer FROM transactions`)).toEqual([
      { amount: 144000, trip_id: "tr1", plan_id: "p1", cur: "JPY", orig_amount: 6000000, payer: "m1" },
    ]);
    expect(await b.query(`SELECT COUNT(*) AS n FROM trip_plans`)).toEqual([{ n: 1 }]);
    expect(await b.query(`SELECT COUNT(*) AS n FROM trip_settlements`)).toEqual([{ n: 1 }]);
  });

  test("folder nesting reaches the other device", async () => {
    await a.execute(`INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)`);
    await a.execute(`INSERT INTO folders(id, name, parent_id, created_at, updated_at) VALUES ('f2', 'Plans', 'f1', 1, 1)`);
    await sync(a);
    await sync(b);
    expect(await b.query(`SELECT id, parent_id FROM folders ORDER BY id`)).toEqual([
      { id: "f1", parent_id: null },
      { id: "f2", parent_id: "f1" },
    ]);
  });

  test("is idempotent", async () => {
    await addNote(a, "n1", "Hello", "world", 1000);
    await sync(a);
    await sync(b);
    const again = await sync(a);
    expect(again).toMatchObject({ pulled: 0, pushed: 0, deleted: 0, conflicts: 0 });
    expect(await sync(b)).toMatchObject({ pulled: 0, pushed: 0, deleted: 0, conflicts: 0 });
  });

  test("an edit on one device reaches the other", async () => {
    await addNote(a, "n1", "Hello", "v1", 1000);
    await sync(a);
    await sync(b);
    await editNote(b, "n1", "v2", 2000);
    await sync(b);
    const r = await sync(a);
    expect(r.pulled).toBe(1);
    expect(r.conflicts).toBe(0);
    expect(r.changed).toContain("n1");
    expect((await notes(a))[0]!.plain).toBe("v2");
  });

  test("a conflict keeps the newer version and a copy of the older", async () => {
    await addNote(a, "n1", "Plan", "base", 1000);
    await sync(a);
    await sync(b);
    await editNote(a, "n1", "from A", 2000);
    await editNote(b, "n1", "from B", 3000);
    await sync(a);
    const r = await sync(b); // B is newer: B wins, A's text becomes a copy on B
    expect(r.conflicts).toBe(1);
    await sync(a);
    for (const d of [a, b]) {
      const all = await notes(d);
      expect(all.map((n) => n.plain).sort()).toEqual(["from A", "from B"]);
      expect(all.find((n) => n.id === "n1")!.plain).toBe("from B");
      expect(all.find((n) => n.id !== "n1")!.title).toBe("Plan（冲突副本）");
    }
  });

  test("an older remote loses but is kept as a copy", async () => {
    await addNote(a, "n1", "Plan", "base", 1000);
    await sync(a);
    await sync(b);
    await editNote(b, "n1", "from B (newer)", 3000);
    await editNote(a, "n1", "from A (older)", 2000);
    await sync(a);
    await sync(b);
    await sync(a);
    for (const d of [a, b]) {
      const all = await notes(d);
      expect(all.find((n) => n.id === "n1")!.plain).toBe("from B (newer)");
      expect(all.some((n) => n.plain === "from A (older)")).toBe(true);
    }
  });

  test("trash and purge propagate", async () => {
    await addNote(a, "n1", "Gone", "bye", 1000);
    await sync(a);
    await sync(b);
    await a.execute(`UPDATE notes SET deleted_at = 2000, updated_at = 2000 WHERE id = 'n1'`);
    await sync(a);
    await sync(b);
    expect((await notes(b))[0]!.deleted_at).toBe(2000);

    // Permanently delete on B, as repo.purgeNote does.
    await b.execute(`INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n1')`);
    await b.execute(`DELETE FROM notes WHERE id = 'n1'`);
    await sync(b);
    expect(remote.objects.has("notes/n1.json")).toBe(false);
    const r = await sync(a);
    expect(r.deleted).toBe(1);
    expect(await notes(a)).toEqual([]);
  });

  test("the same day's journal written on two devices merges", async () => {
    await addNote(a, "j-2026-11-29", "", "A's day", 1000, { kind: "journal", journal_date: "2026-11-29" });
    await addNote(b, "j-2026-11-29", "", "B's day", 2000, { kind: "journal", journal_date: "2026-11-29" });
    await sync(a);
    await sync(b);
    await sync(a);
    for (const d of [a, b]) {
      const rows = await d.query<Row>(`SELECT id, kind, plain, title FROM notes ORDER BY kind`);
      expect(rows).toHaveLength(2);
      expect(rows.find((r) => r.kind === "journal")!.plain).toBe("B's day");
      expect(rows.find((r) => r.kind === "note")).toMatchObject({
        plain: "A's day",
        title: "2026-11-29 的日记（冲突副本）",
      });
    }
  });

  test("images sync byte for byte, and their deletion too", async () => {
    const bytes = Uint8Array.from({ length: 70000 }, (_, i) => (i * 31) % 256);
    await a.execute(
      `INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, ?, 1, 1)`,
      [bytes, bytes.length],
    );
    await addNote(a, "n1", "With image", "caption", 1000);
    await a.execute(`UPDATE notes SET content = ? WHERE id = 'n1'`, [
      JSON.stringify({ type: "doc", content: [{ type: "image", attrs: { attachment: "img1" } }] }),
    ]);
    await sync(a);
    expect(remote.objects.has("attachments/img1.json")).toBe(true);
    // The object is JSON with base64, not raw bytes.
    expect(typeof JSON.parse(remote.objects.get("attachments/img1.json")!.body).data).toBe("string");

    await sync(b);
    const [got] = await b.query<{ data: Uint8Array; width: number }>(
      `SELECT data, width FROM attachments WHERE id = 'img1'`,
    );
    expect(got!.width).toBe(640);
    expect(got!.data).toBeInstanceOf(Uint8Array);
    expect(Array.from(got!.data)).toEqual(Array.from(bytes));
    expect(await sync(b)).toMatchObject({ pulled: 0, pushed: 0 }); // blobs compare equal

    // Retired on A (as gcAttachments does): bytes dropped, tombstone synced.
    await a.execute(`UPDATE attachments SET deleted_at = 5, updated_at = 5, data = X'' WHERE id = 'img1'`);
    await sync(a);
    await sync(b);
    const [gone] = await b.query<{ deleted_at: number; data: Uint8Array }>(
      `SELECT deleted_at, data FROM attachments WHERE id = 'img1'`,
    );
    expect(gone!.deleted_at).toBe(5);
    expect(gone!.data.byteLength).toBe(0);
  });

  test("a video file uploads before its row, once, and leaves with its tombstone", async () => {
    await a.execute(
      `INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1234, 1, 1)`,
    );
    await sync(a);
    expect(remote.files.has("v1.mp4")).toBe(true);
    expect(remote.log.indexOf("file:v1.mp4")).toBeLessThan(remote.log.indexOf("put:media/v1.json"));

    await sync(b);
    expect(await b.query(`SELECT file, size FROM media WHERE id = 'v1'`)).toEqual([{ file: "v1.mp4", size: 1234 }]);

    // Renaming the row re-uploads the row, not the file.
    remote.log = [];
    await a.execute(`UPDATE media SET name = 'renamed.mp4', updated_at = 2 WHERE id = 'v1'`);
    await sync(a);
    expect(remote.log).toEqual(["put:media/v1.json"]);

    await a.execute(`UPDATE media SET deleted_at = 3, updated_at = 3 WHERE id = 'v1'`);
    await sync(a);
    expect(remote.files.has("v1.mp4")).toBe(false);
  });

  test("switching to another remote re-uploads instead of deleting", async () => {
    await addNote(a, "n1", "Keep", "me", 1000);
    await sync(a, "bucket-1");
    remote = new MemoryRemote(); // a brand new, empty bucket
    const r = await sync(a, "bucket-2");
    expect(r.deleted).toBe(0);
    expect(r.pushed).toBe(1);
    expect(await notes(a)).toHaveLength(1);
  });

  test("a wiped and re-created remote does not wipe the device", async () => {
    await addNote(a, "n1", "Keep", "me", 1000);
    await sync(a);
    remote = new MemoryRemote(); // same settings, new sync.json id
    const r = await sync(a);
    expect(r.deleted).toBe(0);
    expect(r.pushed).toBe(1);
  });

  test("an edit on a device whose clock is behind still goes up", async () => {
    // A's clock runs an hour ahead, so B's next edit is stamped earlier than
    // the row it edits.
    const ahead = 3_600_000 + 1000;
    await addNote(a, "n1", "Plan", "from A", ahead);
    await sync(a);
    await sync(b);
    await editNote(b, "n1", "from B, later", 2000);
    expect(await b.query(`SELECT updated_at FROM notes WHERE id = 'n1'`)).toEqual([{ updated_at: ahead + 1 }]);
    expect((await sync(b)).pushed).toBe(1);
    await sync(a);
    expect((await notes(a)).map((n) => n.plain)).toEqual(["from B, later"]);
  });

  test("rows the sync writes keep their time", async () => {
    await addNote(a, "n1", "Plan", "v1", 5000);
    await sync(a);
    await sync(b);
    await editNote(a, "n1", "v2", 6000);
    await sync(a);
    await sync(b);
    // Replaced by the sync, not edited: no bump, so nothing to upload.
    expect(await b.query(`SELECT updated_at FROM notes WHERE id = 'n1'`)).toEqual([{ updated_at: 6000 }]);
    expect((await sync(b)).pushed).toBe(0);
  });

  test("fields of a newer version travel back untouched", async () => {
    // A newer version wrote a field, and a list, this one does not know.
    remote.objects.set("todos/t1.json", {
      body: `{"id":"t1","title":"Buy milk","note":"","done":0,"due_date":null,"priority":0,"completed_at":null,"sort":0,"created_at":1,"updated_at":1,"deleted_at":null,"remind_at":1700000000000,"tags":["a",{"b":1}]}`,
      etag: "x1",
    });
    await sync(b);
    await b.execute(`UPDATE todos SET title = 'Buy oat milk', updated_at = 2 WHERE id = 't1'`);
    expect((await sync(b)).pushed).toBe(1);
    const text = remote.objects.get("todos/t1.json")!.body;
    expect(text).toContain(`"title":"Buy oat milk"`);
    expect(text.endsWith(`,"remind_at":1700000000000,"tags":["a",{"b":1}]}`)).toBe(true);
  });

  test("a carried field this version knows goes into its column", async () => {
    await b.execute(`INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 7)`);
    await b.execute(`INSERT INTO sync_extra(tbl, id, fields) VALUES ('todos', 't1', '{"note":"oat","zz":1}')`);
    await sync(b);
    expect(await b.query(`SELECT note, updated_at FROM todos`)).toEqual([{ note: "oat", updated_at: 7 }]);
    expect(await b.query(`SELECT fields FROM sync_extra`)).toEqual([{ fields: `{"zz":1}` }]);
  });
});
