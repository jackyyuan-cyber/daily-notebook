import { expect, test } from "bun:test";
import { getSchema, Node, type JSONContent } from "@tiptap/core";
import { MarkdownManager } from "@tiptap/markdown";
import StarterKit from "@tiptap/starter-kit";
import { TaskItem, TaskList } from "@tiptap/extension-list";
import { Table, TableCell, TableHeader, TableRow } from "@tiptap/extension-table";
import { imageFromToken, imageToMarkdown, liftImages } from "./markdownImages";

// The image block's schema and Markdown hooks, without its React view.
const Image = Node.create({
  name: "image",
  group: "block",
  atom: true,
  addAttributes: () => ({ attachment: { default: null }, src: { default: null }, alt: { default: "" } }),
  markdownTokenName: "image",
  parseMarkdown: (token) => imageFromToken(token),
  renderMarkdown: (node) => imageToMarkdown(node.attrs ?? {}),
});

const extensions = [StarterKit, TaskList, TaskItem.configure({ nested: true }), Table, TableRow, TableHeader, TableCell, Image];
const schema = getSchema(extensions);
const md = new MarkdownManager({ extensions });

function parse(text: string): JSONContent {
  const doc = liftImages(md.parse(text), schema);
  schema.nodeFromJSON(doc).check(); // throws like create_note did
  return doc;
}

const types = (doc: JSONContent) => doc.content?.map((n) => n.type);

test("an image alone in its paragraph becomes an image block", () => {
  const doc = parse("![封面图：Your Ambition is your Agent's Bottleneck.](https://pbs.twimg.com/media/abc.jpg)");
  expect(doc.content).toEqual([
    { type: "image", attrs: { src: "https://pbs.twimg.com/media/abc.jpg", alt: "封面图：Your Ambition is your Agent's Bottleneck." } },
  ]);
});

test("an image inside text splits the paragraph around it", () => {
  const doc = parse("前面的话 ![图](https://a.com/b.png) 后面的话\n\n下一段");
  expect(types(doc)).toEqual(["paragraph", "image", "paragraph", "paragraph"]);
  expect(doc.content![0]!.content).toEqual([{ type: "text", text: "前面的话" }]);
  expect(doc.content![2]!.content).toEqual([{ type: "text", text: "后面的话" }]);
});

test("an image on the line under a caption, and several in a row", () => {
  const doc = parse("**图 1**\n![a](https://a.com/1.png)\n![b](https://a.com/2.png)");
  expect(types(doc)).toEqual(["paragraph", "image", "image"]);
});

test("images in headings, quotes, list items and table cells stay valid", () => {
  const doc = parse(
    [
      "# 标题 ![i](https://a.com/h.png)",
      "> ![q](https://a.com/q.png)",
      "- ![l](https://a.com/l.png)",
      "- 文字 ![l2](https://a.com/l2.png)",
      "- [ ] ![t](https://a.com/t.png)",
      "",
      "| a | b |",
      "| - | - |",
      "| ![c](https://a.com/c.png) | x |",
    ].join("\n"),
  );
  expect(types(doc)).toEqual(["heading", "image", "blockquote", "bulletList", "taskList", "table"]);
  const firstItem = doc.content![3]!.content![0]!;
  expect(firstItem.content!.map((n) => n.type)).toEqual(["paragraph", "image"]);
});

test("stored images round-trip through Markdown as attachment:<id>", () => {
  const doc = {
    type: "doc",
    content: [
      { type: "image", attrs: { attachment: "a1b2c3", src: null, alt: "截图 [1]" } },
      { type: "image", attrs: { attachment: null, src: "https://a.com/x (1).png", alt: "" } },
    ],
  };
  const text = md.serialize(doc);
  expect(text).toContain("![截图 \\[1\\]](attachment:a1b2c3)");
  expect(parse(text).content).toEqual([
    { type: "image", attrs: { attachment: "a1b2c3", alt: "截图 [1]" } },
    { type: "image", attrs: { src: "https://a.com/x (1).png", alt: "" } },
  ]);
});
