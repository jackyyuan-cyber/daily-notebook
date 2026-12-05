import { describe, expect, test } from "bun:test";
import { CATEGORIES, category, fullLabel, groupOf, inCategory, keysNamed, ofType, searchCategories, unsorted } from "./categories";

const all = [...CATEGORIES.expense, ...CATEGORIES.income].flatMap((g) => [g, ...g.subs]);

describe("categories", () => {
  test("keys are unique across groups, subs and types", () => {
    const keys = all.map((c) => c.key);
    expect(new Set(keys).size).toBe(keys.length);
  });

  test("keys saved before the split still resolve to the same place", () => {
    for (const [key, label] of [
      ["food", "餐饮"],
      ["transport", "交通"],
      ["shopping", "购物"],
      ["housing", "居住"],
      ["fun", "娱乐"],
      ["health", "医疗"],
      ["learning", "学习"],
      ["phone", "通讯"],
      ["gift", "人情"],
      ["other", "其他"],
      ["invest", "理财"],
      ["side", "副业"],
      ["other-in", "其他"],
    ] as const)
      expect(category(key).label).toBe(label);
    expect(fullLabel("snack")).toBe("餐饮 · 零食");
    expect(fullLabel("salary")).toBe("工作 · 工资");
    expect(groupOf("bonus").key).toBe("work");
    expect(ofType("bonus", "income")).toBe(true);
  });

  test("filters: a group covers its subs, = means only the group itself", () => {
    expect(inCategory("lunch", "food")).toBe(true);
    expect(inCategory("food", "food")).toBe(true);
    expect(inCategory("taxi", "food")).toBe(false);
    expect(inCategory("lunch", "lunch")).toBe(true);
    expect(inCategory("lunch", unsorted("food"))).toBe(false);
    expect(inCategory("food", unsorted("food"))).toBe(true);
    expect(fullLabel(unsorted("food"))).toBe("餐饮 · 未细分");
  });

  test("search: groups by default, a matched group brings its subs", () => {
    expect(searchCategories("expense", "").map((c) => c.key)).toEqual(CATEGORIES.expense.map((c) => c.key));
    const cy = searchCategories("expense", "cy").map((c) => c.key);
    expect(cy.slice(0, 3)).toEqual(["food", "breakfast", "lunch"]);
    expect(searchCategories("expense", "wc").map((c) => c.key)).toEqual(["lunch", "dinner"]);
    expect(searchCategories("expense", "打车").map((c) => c.key)).toEqual(["taxi"]);
    expect(searchCategories("income", "gz").map((c) => c.key)[0]).toBe("work");
  });

  test("keysNamed: by name, a group name covers its subs, keys and pinyin don't match", () => {
    expect(keysNamed("午餐")).toEqual(["lunch"]);
    const food = keysNamed("餐饮");
    expect(food).toContain("food");
    expect(food).toContain("snack");
    expect(food).not.toContain("taxi");
    expect(keysNamed("ktv")).toEqual(["bar"]);
    expect(keysNamed("lunch")).toEqual([]);
    expect(keysNamed("wc")).toEqual([]);
    expect(keysNamed(" ")).toEqual([]);
  });

  test("unknown keys fall back without throwing", () => {
    expect(category("nope").label).toBe("nope");
    expect(groupOf("nope").key).toBe("other");
  });
});
