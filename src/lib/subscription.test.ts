import { describe, expect, test } from "bun:test";
import { chargeDate, chargeId, chargesBetween, dueCharges, monthlyCost, nextCharge, since, yearlyCost, type Schedule } from "./subscription";

const monthly = { unit: "month", every: 1 } as const;

describe("chargeDate", () => {
  test("month ends clamp, then come back", () => {
    expect([0, 1, 2, 3].map((k) => chargeDate("2026-01-31", monthly, k))).toEqual([
      "2026-01-31",
      "2026-02-28",
      "2026-03-31",
      "2026-04-30",
    ]);
  });
  test("quarters cross the year", () => {
    expect(chargeDate("2026-11-15", { unit: "month", every: 3 }, 1)).toBe("2027-02-15");
  });
  test("leap day yearly", () => {
    expect(chargeDate("2028-02-29", { unit: "year", every: 1 }, 1)).toBe("2029-02-28");
    expect(chargeDate("2028-02-29", { unit: "year", every: 1 }, 4)).toBe("2032-02-29");
  });
  test("weeks", () => {
    expect(chargeDate("2026-12-28", { unit: "week", every: 2 }, 1)).toBe("2027-01-11");
  });
});

test("chargesBetween and nextCharge", () => {
  expect(chargesBetween("2026-09-10", monthly, "2026-10-01", "2026-12-10")).toEqual(["2026-10-10", "2026-11-10", "2026-12-10"]);
  expect(nextCharge("2026-09-10", monthly, "2026-12-02")).toBe("2026-12-10");
  expect(nextCharge("2026-09-10", monthly, "2026-12-10")).toBe("2026-12-10");
  expect(nextCharge("2027-01-01", monthly, "2026-12-02")).toBe("2027-01-01");
});

describe("dueCharges", () => {
  const s: Schedule = { ...monthly, start_date: "2026-09-10", track_from: "2026-09-01", end_date: null };
  test("everything since the start", () => {
    expect(dueCharges(s, null, "2026-12-02")).toEqual(["2026-09-10", "2026-10-10", "2026-11-10"]);
  });
  test("only after the last recorded one", () => {
    expect(dueCharges(s, "2026-10-10", "2026-12-02")).toEqual(["2026-11-10"]);
    expect(dueCharges(s, "2026-11-10", "2026-12-02")).toEqual([]);
  });
  test("not before tracking started", () => {
    expect(dueCharges({ ...s, track_from: "2026-11-01" }, null, "2026-12-02")).toEqual(["2026-11-10"]);
  });
  test("not on or after the stop day", () => {
    expect(dueCharges({ ...s, end_date: "2026-11-10" }, null, "2026-12-02")).toEqual(["2026-09-10", "2026-10-10"]);
  });
  test("today's charge is due today", () => {
    expect(dueCharges(s, "2026-11-10", "2026-12-10")).toEqual(["2026-12-10"]);
  });
});

test("costs", () => {
  expect(monthlyCost(1200, { unit: "year", every: 1 })).toBe(100);
  expect(monthlyCost(3000, { unit: "month", every: 3 })).toBe(1000);
  expect(yearlyCost(1000, { unit: "week", every: 1 })).toBe(52000);
  expect(yearlyCost(2500, monthly)).toBe(30000);
});

test("since", () => {
  expect(since("2024-10-05", "2026-12-02")).toBe("2 年 1 个月");
  expect(since("2026-11-20", "2026-12-02")).toBe("12 天");
  expect(since("2025-12-02", "2026-12-02")).toBe("1 年");
});

test("chargeId is a valid sync key", () => {
  expect(chargeId("mabc123", "2026-12-02")).toMatch(/^[A-Za-z0-9_-]+$/);
});
