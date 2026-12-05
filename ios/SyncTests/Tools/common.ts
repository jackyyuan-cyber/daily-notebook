// A sql.js device and an in-memory remote, as in src/sync/engine.test.ts.
import initSqlJs from "sql.js";
import type { Driver, Param } from "../../../src/db/driver";
import { migrate } from "../../../src/db/schema";
import type { Remote } from "../../../src/sync/engine";

const SQL = await initSqlJs();

export async function device(): Promise<Driver> {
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
export class MemoryRemote implements Remote {
  id = `remote-${++remotes}`;
  objects = new Map<string, { body: string; etag: string }>();
  private n = 0;
  async pushFile() {}
  async deleteFile() {}
  async list() {
    return { id: this.id, objects: [...this.objects].map(([key, o]) => ({ key, etag: o.etag })) };
  }
  async get(key: string) {
    const o = this.objects.get(key);
    if (!o) throw new Error("not found " + key);
    return o.body;
  }
  async put(key: string, body: string) {
    const etag = `e${++this.n}`;
    this.objects.set(key, { body, etag });
    return etag;
  }
  async del(key: string) {
    this.objects.delete(key);
  }
  dump() {
    return Object.fromEntries([...this.objects].map(([k, o]) => [k, o.body]).sort());
  }
}
