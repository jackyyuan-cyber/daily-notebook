// A minimal SQL driver. Inside the MyGo app it is the native SQLite plugin;
// in a plain browser (UI previews, `bun run dev:web`) it falls back to
// sql.js persisted in localStorage, so the same queries run everywhere.
import { isMyGo } from "mygo-runtime";

export type Param = null | number | string | boolean | Uint8Array;
export type Row = Record<string, unknown>;
export interface Stmt {
  sql: string;
  params?: Param[];
}

export interface Driver {
  readonly kind: "native" | "browser";
  execute(sql: string, params?: Param[]): Promise<void>;
  query<T = Row>(sql: string, params?: Param[]): Promise<T[]>;
  transaction(stmts: Stmt[]): Promise<void>;
}

async function openNative(): Promise<Driver> {
  const { open } = await import("@mygo-plugins/sqlite");
  const db = await open("notebook.db");
  await db.execute("PRAGMA journal_mode = WAL");
  return {
    kind: "native",
    async execute(sql, params = []) {
      await db.execute(sql, params);
    },
    async query<T>(sql: string, params: Param[] = []) {
      const { columns, rows } = await db.query(sql, params);
      return rows.map((cells) => {
        const o: Row = {};
        columns.forEach((c, i) => {
          const v = cells[i];
          o[c] = typeof v === "bigint" ? Number(v) : v;
        });
        return o as T;
      });
    },
    async transaction(stmts) {
      await db.transaction(stmts.map((s) => ({ sql: s.sql, params: s.params ?? [] })));
    },
  };
}

const STORAGE_KEY = "dn-browser-db";

async function openBrowser(): Promise<Driver> {
  const [{ default: initSqlJs }, { default: wasmUrl }] = await Promise.all([
    import("sql.js"),
    import("sql.js/dist/sql-wasm.wasm?url"),
  ]);
  const SQL = await initSqlJs({ locateFile: () => wasmUrl });
  const saved = localStorage.getItem(STORAGE_KEY);
  const db = saved ? new SQL.Database(Uint8Array.from(atob(saved), (c) => c.charCodeAt(0))) : new SQL.Database();

  let timer: number | undefined;
  const persist = () => {
    clearTimeout(timer);
    timer = window.setTimeout(() => {
      const bytes = db.export();
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) {
        bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      }
      localStorage.setItem(STORAGE_KEY, btoa(bin));
    }, 300);
  };
  const norm = (params: Param[] = []) => params.map((p) => (typeof p === "boolean" ? (p ? 1 : 0) : p));

  return {
    kind: "browser",
    async execute(sql, params) {
      db.run(sql, norm(params));
      persist();
    },
    async query<T>(sql: string, params?: Param[]) {
      const stmt = db.prepare(sql);
      stmt.bind(norm(params));
      const out: T[] = [];
      while (stmt.step()) out.push(stmt.getAsObject() as T);
      stmt.free();
      return out;
    },
    async transaction(stmts) {
      db.run("BEGIN");
      try {
        for (const s of stmts) db.run(s.sql, norm(s.params));
        db.run("COMMIT");
      } catch (e) {
        db.run("ROLLBACK");
        throw e;
      }
      persist();
    },
  };
}

let driver: Promise<Driver> | undefined;

export function getDriver(): Promise<Driver> {
  driver ??= isMyGo() ? openNative() : openBrowser();
  return driver;
}
