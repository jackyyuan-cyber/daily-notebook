// Writes ../tools.json: ../tools_scenario.json run through the TypeScript MCP
// server (src/mcp/server.ts handleLine) on an in-memory database, as
// src/mcp/subscriptions.test.ts sets it up. Each step's request line, the
// reply line and the toast it raised.
//   cd internal/mcptools/testdata/gen && bun tools.ts
import { mock } from "bun:test";
import initSqlJs from "sql.js";

const SQL = await initSqlJs();
const db = new SQL.Database();
const norm = (p: unknown[] = []) => p.map((v) => (typeof v === "boolean" ? (v ? 1 : 0) : v));
const driver = {
  kind: "browser",
  async execute(sql: string, params?: unknown[]) {
    db.run(sql, norm(params) as never);
  },
  async query<T>(sql: string, params?: unknown[]) {
    const st = db.prepare(sql);
    st.bind(norm(params) as never);
    const out: T[] = [];
    while (st.step()) out.push(st.getAsObject() as T);
    st.free();
    return out;
  },
  async transaction(stmts: { sql: string; params?: unknown[] }[]) {
    db.run("BEGIN");
    for (const s of stmts) db.run(s.sql, norm(s.params) as never);
    db.run("COMMIT");
  },
};

const toasts: string[] = [];
mock.module("../../../../src/db/driver", () => ({ getDriver: async () => driver }));
mock.module("../../../../src/sync/service", () => ({
  FLUSH_EVENT: "dn-flush",
  useSync: { getState: () => ({ versions: {} }), setState() {} },
}));
mock.module("../../../../src/components/Toast", () => ({ toast: (m: string) => toasts.push(m) }));
const { newId } = await import("../../../../src/lib/id");
// The page downloads through Go; here a fixed answer per address.
const realImages = await import("../../../../src/lib/images");
mock.module("../../../../src/lib/images", () => ({
  ...realImages,
  storeWebImage: async (url: string) => {
    if (url.includes("gone")) throw new Error("网站返回 404 Not Found");
    return { id: newId(), width: 10, height: 20 };
  },
}));
// markdown.ts makes its editor from an HTML string, which needs a DOM: use
// the same editor made from JSON (ref.ts), before window exists.
const realMd = await import("../../../../src/mcp/markdown");
const ref = await import("./ref");
mock.module("../../../../src/mcp/markdown", () => ({
  ...realMd,
  markdownToBlocks: ref.markdownToBlocks,
  docToMarkdown: ref.docToMarkdown,
  changeOfDoc: ref.changeOfDoc,
}));
// flushEditors dispatches an event on the window.
(globalThis as any).window = { dispatchEvent() {} };

const { handleLine } = await import("../../../../src/mcp/server");
const steps = (await Bun.file(new URL("../tools_scenario.json", import.meta.url)).json()) as any[];

const vars: Record<string, string> = {};
const fill = (v: any): any => {
  if (typeof v === "string" && v.startsWith("$")) return vars[v.slice(1)];
  if (Array.isArray(v)) return v.map(fill);
  if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x)]));
  return v;
};

let id = 100;
const out = [];
for (const s of steps) {
  const line = s.raw ?? JSON.stringify({ jsonrpc: "2.0", id: ++id, method: "tools/call", params: { name: s.tool, arguments: fill(s.args) } });
  toasts.length = 0;
  let reply: string;
  try {
    reply = await handleLine(line);
  } catch (e) {
    reply = `<threw ${e instanceof Error ? e.message : e}>`;
  }
  if (s.capture) {
    if (!reply.includes('"result"') || reply.includes('"isError"')) throw new Error(`capture failed: ${line}\n${reply}`);
    const text = JSON.parse(JSON.parse(reply).result.content[0].text);
    for (const [k, path] of Object.entries(s.capture)) vars[k] = (path as string).split(".").reduce((o: any, p) => o?.[p], text);
  }
  out.push({ line, reply, toast: toasts.length ? toasts[toasts.length - 1] : null });
}
const today = (await import("../../../../src/lib/date")).today();
await Bun.write(new URL("../tools.json", import.meta.url), JSON.stringify({ today, steps: out }, null, 1) + "\n");
console.log(`wrote ${out.length} steps`);
