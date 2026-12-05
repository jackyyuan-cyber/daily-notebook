import { expect, test } from "bun:test";
import { matchTrips, mentionIn } from "./mention";

test("finds the @token at the end of the note", () => {
  expect(mentionIn("拉面 @东京")).toEqual({ query: "东京", rest: "拉面" });
  expect(mentionIn("@")).toEqual({ query: "", rest: "" });
  expect(mentionIn("@Tokyo")).toEqual({ query: "tokyo", rest: "" });
  // Not a mention: mid-word, or already followed by more text.
  expect(mentionIn("a@b.com")).toBeNull();
  expect(mentionIn("@东京 拉面")).toBeNull();
});

test("matches trip names, prefix first", () => {
  const trips = [{ name: "去东京" }, { name: "东京 · 12 月" }, { name: "装修" }];
  expect(matchTrips(trips, "东京").map((t) => t.name)).toEqual(["东京 · 12 月", "去东京"]);
  expect(matchTrips(trips, "")).toHaveLength(3);
  expect(matchTrips(trips, "大阪")).toEqual([]);
});
