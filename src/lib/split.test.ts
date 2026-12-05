import { describe, expect, test } from "bun:test";
import { allocate, balances, cnySharesOf, formatCur, ME, settleUp, sharesOf, splitError, toCny } from "./split";

describe("allocate", () => {
  test("sums exactly and spreads the remainder", () => {
    expect(allocate(100, [1, 1, 1])).toEqual([34, 33, 33]);
    expect(allocate(300000, [1, 1, 1])).toEqual([100000, 100000, 100000]);
    expect(allocate(1000, [1, 3])).toEqual([250, 750]);
    expect(allocate(7, [0, 0])).toEqual([7, 0]);
  });
});

describe("shares", () => {
  test("equal split among the picked members", () => {
    const s = sharesOf(300000, { mode: "equal", ids: [ME, "a", "b"] });
    expect([...s.values()]).toEqual([100000, 100000, 100000]);
  });

  test("custom split must add up", () => {
    expect(splitError(1000, { mode: "amount", amounts: { me: 400, a: 600 } })).toBeNull();
    expect(splitError(1000, { mode: "amount", amounts: { me: 400 } })).toBe("分摊合计少于总额");
    expect(splitError(1000, { mode: "equal", ids: [] })).toBe("至少选一个人分摊");
  });

  test("foreign currency shares convert and still sum to the CNY total", () => {
    // 10,000 円 at 0.0479 = ¥479.00, three ways.
    const s = cnySharesOf(1000000, "JPY", 0.0479, { mode: "equal", ids: [ME, "a", "b"] });
    const parts = [...s.values()];
    expect(parts.reduce((a, b) => a + b, 0)).toBe(toCny(1000000, "JPY", 0.0479));
    expect(parts).toEqual([15967, 15967, 15966]);
  });
});

describe("settling up", () => {
  test("friend paid the hotel, I paid dinner", () => {
    const list = balances(
      [ME, "a", "b"],
      [
        { amount: 300000, cur: null, payer: "a", split: { mode: "equal", ids: [ME, "a", "b"] } },
        { amount: 60000, cur: null, payer: ME, split: { mode: "equal", ids: [ME, "a", "b"] } },
      ],
      [],
      1,
    );
    const by = Object.fromEntries(list.map((b) => [b.id, b.net]));
    expect(by).toEqual({ me: -60000, a: 180000, b: -120000 });
    expect(settleUp(list)).toEqual([
      { from_id: "b", to_id: "a", amount: 120000 },
      { from_id: ME, to_id: "a", amount: 60000 },
    ]);
  });

  test("recorded settlements clear the balance", () => {
    const list = balances(
      [ME, "a"],
      [{ amount: 1000, cur: null, payer: "a", split: { mode: "equal", ids: [ME, "a"] } }],
      [{ from_id: ME, to_id: "a", amount: 500 }],
      1,
    );
    expect(list.every((b) => b.net === 0)).toBe(true);
    expect(settleUp(list)).toEqual([]);
  });
});

test("formatCur", () => {
  expect(formatCur(150000, "JPY")).toBe("1,500 円");
  expect(formatCur(1250, "USD")).toBe("$12.50");
  expect(formatCur(7250, "")).toBe("¥72.50");
});
