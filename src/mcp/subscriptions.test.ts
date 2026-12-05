// The subscription tools against an in-memory database, as an agent calls them.
import { beforeEach, expect, mock, test } from "bun:test";
import initSqlJs from "sql.js";
import type { Driver, Param } from "../db/driver";
import { addDays, today } from "../lib/date";
import { chargesBetween } from "../lib/subscription";

const SQL = await initSqlJs();
let current: Driver;

function memory(): Driver {
  const db = new SQL.Database();
  const norm = (p: Param[] = []) => p.map((v) => (typeof v === "boolean" ? (v ? 1 : 0) : v));
  return {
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
}

// The editor and image code imported along the way reach the UI store, which
// needs a browser; the tools themselves never use it.
mock.module("../store/ui", () => ({ useUI: Object.assign(() => undefined, { getState: () => ({}), subscribe: () => () => {} }) }));

// One database for the module (repo migrates it once); emptied before each test.
current = memory();
mock.module("../db/driver", () => ({ getDriver: async () => current }));
const { TOOLS } = await import("./tools");

async function call(name: string, args: Record<string, unknown>) {
  const tool = TOOLS.find((t) => t.name === name)!;
  const fx = { notes: new Set<string>(), said: [] as string[] };
  const out = (await tool.run(args, fx)) as Record<string, any>;
  return { out, said: fx.said };
}

const charges = () =>
  current.query<{ date: string; amount: number; cur: string | null; orig_amount: number | null; deleted_at: number | null }>(
    `SELECT date, amount, cur, orig_amount, deleted_at FROM transactions WHERE sub_id IS NOT NULL ORDER BY date`,
  );

beforeEach(async () => {
  await current.execute(`DELETE FROM transactions`).catch(() => {});
  await current.execute(`DELETE FROM subscriptions`).catch(() => {});
});

const t = today();
const monthsAgo = (n: number) => {
  const d = new Date();
  d.setDate(1);
  d.setMonth(d.getMonth() - n);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-01`;
};

test("a new one starting today records today's charge", async () => {
  const { out, said } = await call("save_subscription", { name: "iCloud+", amount: 21, category: "云存储" });
  expect(out.amount).toBe(21);
  expect(out.cycle).toBe("每月");
  expect(out.category).toBe("cloud");
  expect(out.recorded_charges).toEqual([{ id: expect.any(String), date: t, amount: 21 }]);
  expect(out.next_charge > t).toBe(true);
  expect(said[0]).toBe("新建了订阅「iCloud+」（¥21.00/月）");
});

test("a past start records nothing before today unless asked to backfill", async () => {
  const start = monthsAgo(3);
  const due = chargesBetween(start, { unit: "month", every: 1 }, start, t);
  await call("save_subscription", { name: "A", amount: 10, start_date: start });
  expect((await charges()).map((c) => c.date)).toEqual(due.filter((d) => d >= t));

  await current.execute(`DELETE FROM transactions`);
  const { out } = await call("save_subscription", { name: "B", amount: 10, start_date: start, backfill: true });
  expect(out.recorded_charges.map((c: { date: string }) => c.date)).toEqual(due);
});

test("a foreign-currency one is recorded in CNY at its rate", async () => {
  const { out, said } = await call("save_subscription", { name: "Claude", amount: 20, currency: "usd", rate: 7.2 });
  expect(out).toMatchObject({ amount: 144, original_amount: 20, currency: "USD", rate: 7.2, per_month: 144 });
  expect(await charges()).toEqual([{ date: t, amount: 14400, cur: "USD", orig_amount: 2000, deleted_at: null }]);
  expect(said[0]).toBe("新建了订阅「Claude」（$20.00/月）");

  await expect(call("save_subscription", { name: "X", amount: 5, currency: "USD" })).rejects.toThrow("rate");
});

test("partial updates keep the other fields", async () => {
  const { out: a } = await call("save_subscription", { name: "Netflix", amount: 30, unit: "month", every: 3, note: "家庭" });
  const { out: b, said } = await call("save_subscription", { id: a.id, amount: 35 });
  expect(b).toMatchObject({ name: "Netflix", amount: 35, cycle: "每季度", note: "家庭" });
  expect(said).toEqual(["修改了订阅「Netflix」"]);
});

test("stopping in the past drops the charges since, and resuming picks up from today", async () => {
  const start = monthsAgo(3);
  const { out: a } = await call("save_subscription", { name: "Spotify", amount: 15, start_date: start, backfill: true });
  const stop = monthsAgo(1);
  const { out: b, said } = await call("save_subscription", { id: a.id, stopped_on: stop });
  expect(b.stopped_on).toBe(stop);
  expect(b.next_charge).toBeNull();
  expect(b.removed_charges.length).toBeGreaterThan(0);
  expect(b.removed_charges.every((c: { date: string }) => c.date >= stop)).toBe(true);
  expect(said[0]).toBe(`停用了订阅「Spotify」（${stop} 起）`);
  expect((await charges()).filter((c) => !c.deleted_at).every((c) => c.date < stop)).toBe(true);

  const { out: c, said: said2 } = await call("save_subscription", { id: a.id, stopped_on: null });
  expect(c.stopped_on).toBeNull();
  expect(said2[0]).toBe("恢复了订阅「Spotify」");
  // Nothing from the stopped months comes back.
  expect(c.recorded_charges.every((x: { date: string }) => x.date >= t)).toBe(true);
});

test("rejects what makes no sense", async () => {
  await expect(call("save_subscription", { amount: 5 })).rejects.toThrow("name");
  await expect(call("save_subscription", { name: "X" })).rejects.toThrow("amount");
  await expect(call("save_subscription", { name: "X", amount: 5, unit: "day" })).rejects.toThrow("unit");
  await expect(call("save_subscription", { name: "X", amount: 5, every: 0 })).rejects.toThrow("every");
  await expect(call("save_subscription", { id: "nope", name: "X" })).rejects.toThrow("list_subscriptions");
  const { out } = await call("save_subscription", { name: "X", amount: 5, start_date: addDays(t, 10) });
  await expect(call("save_subscription", { id: out.id, backfill: true })).rejects.toThrow("backfill");
  await expect(call("save_subscription", { id: out.id, stopped_on: addDays(t, 1) })).rejects.toThrow("start_date");
});

test("delete takes its charges along; list totals in CNY", async () => {
  await call("save_subscription", { name: "Apple Music", amount: 11 });
  const { out: y } = await call("save_subscription", { name: "Claude", amount: 240, currency: "USD", rate: 7, unit: "year" });
  const { out: list } = await call("list_subscriptions", {});
  expect(list.monthly_total).toBe(11 + 140);
  expect(list.yearly_total).toBe(132 + 1680);

  const { out, said } = await call("delete_subscription", { id: y.id });
  expect(out).toEqual({ id: y.id, deleted: true, charges_deleted: 1 });
  expect(said[0]).toBe("删除了订阅「Claude」及其 1 笔扣款");
  const { out: after } = await call("list_subscriptions", {});
  expect(after.subscriptions.map((s: { name: string }) => s.name)).toEqual(["Apple Music"]);
});
