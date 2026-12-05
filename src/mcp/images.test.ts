import { expect, test } from "bun:test";
import type { JSONContent } from "@tiptap/core";
import { keepImages } from "./images";

const img = (src: string, extra: Record<string, unknown> = {}): JSONContent => ({ type: "image", attrs: { src, alt: "a", ...extra } });

test("web images become stored copies, each address downloaded once", async () => {
  const asked: string[] = [];
  const blocks: JSONContent[] = [
    img("https://a.com/1.png", { widthPct: 50 }),
    { type: "bulletList", content: [{ type: "listItem", content: [{ type: "paragraph" }, img("https://a.com/1.png")] }] },
    img("http://b.com/2.jpg"),
    { type: "image", attrs: { attachment: "old", src: null, alt: "" } },
    img("data:image/png;base64,AAAA"),
  ];
  const r = await keepImages(blocks, async (url) => {
    asked.push(url);
    return { id: `att-${asked.length}`, width: 10, height: 20 };
  });
  expect(asked.sort()).toEqual(["http://b.com/2.jpg", "https://a.com/1.png"]);
  expect(r.kept).toBe(3);
  expect(r.failed).toEqual([]);
  const first = r.blocks[0]!.attrs!;
  expect(first).toMatchObject({ src: null, alt: "a", width: 10, height: 20, widthPct: 50 });
  expect(r.blocks[1]!.content![0]!.content![1]!.attrs!.attachment).toBe(first.attachment);
  expect(r.blocks[3]).toBe(blocks[3]!); // already stored: untouched
  expect(r.blocks[4]!.attrs!.src).toBe("data:image/png;base64,AAAA");
});

test("an image that cannot be downloaded stays a web image and is reported", async () => {
  const r = await keepImages([img("https://a.com/ok.png"), img("https://a.com/gone.png")], async (url) => {
    if (url.includes("gone")) throw new Error("网站返回 404 Not Found");
    return { id: "x", width: 1, height: 1 };
  });
  expect(r.kept).toBe(1);
  expect(r.failed).toEqual([{ url: "https://a.com/gone.png", error: "网站返回 404 Not Found" }]);
  expect(r.blocks[1]!.attrs!.src).toBe("https://a.com/gone.png");
});

test("no images: nothing is downloaded", async () => {
  const blocks: JSONContent[] = [{ type: "paragraph", content: [{ type: "text", text: "hi" }] }];
  const r = await keepImages(blocks, () => Promise.reject(new Error("should not be called")));
  expect(r).toEqual({ blocks, kept: 0, failed: [] });
});
