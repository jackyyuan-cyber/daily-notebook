import { expect, test } from "bun:test";
import { extractTags } from "./tags";

test("issue and PR numbers are not tags", () => {
  expect(extractTags("见 #1234 和 #41")).toEqual([]);
  expect(extractTags("#52《修复安装文档中的失效链接》")).toEqual([]);
});

test("a tag ends at CJK brackets and the enumeration comma", () => {
  expect(extractTags("#读书《三体》 #工作、#生活 #想法「草稿」")).toEqual(["读书", "工作", "想法"]);
});

test("tags may contain digits", () => {
  expect(extractTags("#2026计划 #v2 #AI")).toEqual(["2026计划", "v2", "AI"]);
});
