import { expect, test } from "bun:test";
import { BRANDS, brandOf, PICKS, suggestBrands } from "./brands";
import { category } from "./categories";

test("names find their app; the most specific one wins", () => {
  const of = (n: string) => brandOf(n)?.name;
  expect(of("Netflix 高级版")).toBe("Netflix");
  expect(of("YouTube Music 家庭")).toBe("YouTube Music");
  expect(of("youtube premium")).toBe("YouTube Premium");
  expect(of("QQ音乐 豪华绿钻")).toBe("QQ 音乐");
  expect(of("QQ 超级会员")).toBe("QQ 会员");
  expect(of("阿里云盘")).toBe("阿里云盘");
  expect(of("阿里云 ECS")).toBe("阿里云");
  expect(of("ChatGPT Plus")).toBe("ChatGPT");
  expect(of("Claude Max")).toBe("Claude");
  expect(of("房租")).toBeUndefined();
});

test("every app has a real category, a tile, and a unique name", () => {
  for (const b of BRANDS) {
    expect(category(b.category).label).not.toBe(b.category);
    expect(!!(b.logo || b.drawn || b.icon || b.mark)).toBe(true);
    expect(brandOf(b.name)?.name).toBe(b.name);
  }
  expect(new Set(BRANDS.map((b) => b.name)).size).toBe(BRANDS.length);
  expect(PICKS.length).toBeGreaterThan(10);
});

test("suggestions while typing", () => {
  expect(suggestBrands("apple").map((b) => b.name)).toEqual(["Apple Music", "Apple TV+", "Apple Arcade", "Apple One"]);
  expect(suggestBrands("网盘").map((b) => b.name)).toEqual(["百度网盘", "夸克网盘"]);
  expect(suggestBrands("Netflix")).toEqual([]);
});
