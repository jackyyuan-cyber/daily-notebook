import { describe, expect, test } from "bun:test";
import { captured } from "./captured";

describe("captured", () => {
  const at = new Date(2026, 11, 1, 9, 5);

  test("leads with the time", () => {
    const { nodes, plain } = captured("  想到一个点子  ", at);
    expect(nodes).toEqual([{ type: "paragraph", content: [{ type: "text", text: "09:05 想到一个点子" }] }]);
    expect(plain).toBe("09:05 想到一个点子");
  });

  test("keeps line breaks as paragraphs", () => {
    const { nodes, plain } = captured("第一行\n\n第三行 #读书", at);
    expect(nodes).toEqual([
      { type: "paragraph", content: [{ type: "text", text: "09:05 第一行" }] },
      { type: "paragraph" },
      { type: "paragraph", content: [{ type: "text", text: "第三行 #读书" }] },
    ]);
    expect(plain).toBe("09:05 第一行\n第三行 #读书");
  });
});
