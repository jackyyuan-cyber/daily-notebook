// Writes ../markdown.json: for each Markdown input, what src/mcp/markdown.ts
// makes of it under bun (blocks, the saved change, the Markdown back), and
// for each document, its Markdown.
//   cd internal/mcptools/testdata/gen && bun markdown.ts
import { markdownToBlocks, docToMarkdown, changeOfDoc } from "./ref";

const inputs: string[] = [
  "",
  "   ",
  "hello",
  "# Hi\n\nSome **bold** and *it* text #tag\n\n- [ ] task\n- [x] done\n\n1. a\n2. b",
  "## Two\n### Three\n#### Four",
  "Setext\n===\n\nSub\n---",
  "a  \nb\\\nc",
  "line one\nline two",
  "**bold** __bold__ *it* _it_ ~~strike~~ `code` ==mark== <u>under</u>",
  "***both*** **bold *nested* bold** *it **b** it*",
  "**`a`**",
  "`` a ` b ``",
  "[link](https://example.com) [t](https://e.com \"Title\") <https://auto.link> www.example.com",
  "**[bold link](https://x.y)** and [**inner**](https://x.y)",
  "> quote\n> more\n>\n> second",
  ">",
  "> - a\n> - b",
  "- a\n- b\n  - c\n  - d\n- e",
  "* star\n+ plus",
  "1. one\n2. two\n   1. nested\n3. three",
  "3. three\n4. four",
  "1. ",
  "- [ ] open\n  - [x] nested done\n- [ ] another #work",
  "- [ ] task\n\n  continued para",
  "- plain\n- [ ] task\n- plain again",
  "```js\nconst a = 1;\n```",
  "```\nno lang\n```",
  "    indented code",
  "~~~\ntilde\n~~~",
  "```html\n<div>x</div>\n```",
  "---\n\n***\n\n___",
  "| a | b |\n|---|:-:|\n| 1 | 2 |\n| 3 |",
  "| left | right |\n|:--|--:|\n| x | y |",
  "| 中文 | b |\n|---|---|\n| 一二三 | `c|d` |",
  "![alt](https://a.com/b.png)",
  "![alt [x]](https://a.com/b c.png)",
  "text ![inline](https://a.com/i.png) more",
  "![a](attachment:abc123)",
  "![](https://x.com/1.png)\n![](https://x.com/2.png)",
  "&nbsp;",
  "a\n\n&nbsp;\n\n&nbsp;\n\nb",
  " ",
  "escape \\* \\_ \\# \\[x\\]",
  "&amp; &lt; &gt; &copy; &#65; &#x42;",
  "<b>x</b> y",
  "<div>\nblock html\n</div>",
  "a <br> b",
  "#tag #123 #中文标签 #a.b (#x) #y，",
  "foo*bar*baz and foo_bar_baz",
  "trailing spaces   ",
  "  leading spaces",
  "tab\there",
  "emoji 😀 and **粗体**",
  "1) paren list\n2) two",
  "a. alpha\nb. beta",
  "i. roman\nii. two",
  "- [ ] a\n- [x] b\n\n1. c",
  "Term\n\n\n\nafter blank lines",
  "**bold\nacross** lines",
  "~single~ tilde",
  "a == b == c",
  "<u>u **b**</u>",
  "*a **b** c*",
  "x ![img](https://i.com/a.png) y\n\nz",
  "[ref]\n\n[ref]: https://ref.example",
  "Auto https://bare.example/path?q=1 link",
  "!not image [link](https://l.com)",
  "> ```\n> code in quote\n> ```",
  "- a\n\n- b",
  "1. a\n\n   para in item\n2. b",
  "- [x] done item with `code` and **bold**",
  "| h |\n|---|\n| a<br>b |",
  "\\\\ backslash",
  "*",
  "**",
  "- ",
  "#",
  "#nospace heading?",
];

// Documents as the app saves them, for docToMarkdown and changeOfDoc.
const docs: any[] = [
  { type: "doc", content: [] },
  { type: "doc", content: [{ type: "paragraph" }] },
  { type: "doc", content: [{ type: "paragraph" }, { type: "paragraph" }, { type: "paragraph" }] },
  {
    type: "doc",
    content: [
      { type: "paragraph", content: [{ type: "text", text: "a*b_c [d] `e` ~f~ \\ <g> & h" }] },
      { type: "paragraph", content: [{ type: "text", text: "    indented", marks: [{ type: "bold" }] }] },
      { type: "paragraph", content: [{ type: "text", text: "  bold ", marks: [{ type: "bold" }] }, { type: "text", text: "plain" }] },
      {
        type: "paragraph",
        content: [
          { type: "text", text: "ab", marks: [{ type: "bold" }] },
          { type: "text", text: "cd", marks: [{ type: "bold" }, { type: "italic" }] },
          { type: "text", text: "ef", marks: [{ type: "italic" }] },
        ],
      },
      {
        type: "paragraph",
        content: [
          { type: "text", text: "x", marks: [{ type: "link", attrs: { href: "https://a.b", title: "T" } }, { type: "bold" }] },
          { type: "text", text: "y", marks: [{ type: "link", attrs: { href: "https://a.b", title: "T" } }] },
        ],
      },
      { type: "paragraph", content: [{ type: "text", text: "a`b", marks: [{ type: "code" }] }, { type: "text", text: " and " }, { type: "text", text: "`x`", marks: [{ type: "code" }] }] },
      { type: "paragraph", content: [{ type: "text", text: "say!" }, { type: "text", text: "link", marks: [{ type: "link", attrs: { href: "https://l" } }] }] },
      {
        type: "paragraph",
        content: [
          { type: "text", text: "b1", marks: [{ type: "bold" }] },
          { type: "hardBreak", marks: [{ type: "bold" }] },
          { type: "text", text: "b2", marks: [{ type: "bold" }] },
        ],
      },
      { type: "paragraph", content: [{ type: "text", text: "hi", marks: [{ type: "underline" }, { type: "highlight" }, { type: "strike" }] }] },
    ],
  },
  {
    type: "doc",
    content: [
      { type: "image", attrs: { src: "https://a.com/x (1).png", alt: "a [b]" } },
      { type: "image", attrs: { src: null, attachment: "att1", alt: "" } },
      { type: "video", attrs: { embed: "youtube", embedId: "abc d", name: "My video" } },
      { type: "video", attrs: { embed: "bilibili", embedId: "av123" } },
      { type: "video", attrs: { embed: "bilibili", embedId: "BV1xx" } },
      { type: "video", attrs: { file: "f.mp4", name: "clip" } },
      { type: "htmlBlock", attrs: { code: "<b>x</b>" } },
      { type: "pdf", attrs: { file: "p.pdf", name: "Doc.pdf", text: "pdf text" } },
      { type: "attachment", attrs: { file: "a.zip", name: "a.zip" } },
      { type: "linkCard", attrs: { href: "https://x.com", title: "X [site]", description: "desc" } },
      { type: "linkCard", attrs: { href: "https://y.com" } },
      { type: "sheet", attrs: { name: "Budget", data: { sheets: [{ name: "S1", rows: [["a", "b|c"], ["1", "line\nbreak"], ["2", ""]] }] } } },
      { type: "sheet", attrs: { name: "Empty", data: { sheets: [] } } },
    ],
  },
  {
    type: "doc",
    content: [
      {
        type: "table",
        content: [
          { type: "tableRow", content: [{ type: "tableCell", content: [{ type: "paragraph", content: [{ type: "text", text: "no header" }] }] }, { type: "tableCell", content: [{ type: "paragraph", content: [{ type: "text", text: "a|b" }] }, { type: "paragraph", content: [{ type: "text", text: "second" }] }] }] },
          { type: "tableRow", content: [{ type: "tableCell", attrs: { align: "center" }, content: [{ type: "paragraph" }] }, { type: "tableCell", content: [{ type: "paragraph", content: [{ type: "text", text: "x" }, { type: "hardBreak" }, { type: "text", text: "y" }] }] }] },
        ],
      },
    ],
  },
  {
    type: "doc",
    content: [
      {
        type: "bulletList",
        content: [
          { type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "one" }] }, { type: "bulletList", content: [{ type: "listItem", content: [{ type: "paragraph" }, { type: "paragraph", content: [{ type: "text", text: "after empty" }] }] }] }] },
        ],
      },
      {
        type: "orderedList",
        attrs: { start: 9 },
        content: [
          { type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "nine" }] }, { type: "paragraph", content: [{ type: "text", text: "more" }] }] },
          { type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "ten" }] }, { type: "orderedList", content: [{ type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "inner" }] }] }] }] },
        ],
      },
      {
        type: "taskList",
        content: [
          { type: "taskItem", attrs: { checked: true }, content: [{ type: "paragraph", content: [{ type: "text", text: "done" }, { type: "hardBreak" }, { type: "text", text: "two lines" }] }] },
          { type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph", content: [{ type: "text", text: "open #tag" }] }, { type: "taskList", content: [{ type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph", content: [{ type: "text", text: "sub" }] }] }] }] },
        ],
      },
      { type: "blockquote", content: [{ type: "paragraph", content: [{ type: "text", text: "q1" }] }, { type: "paragraph" }, { type: "codeBlock", attrs: { language: "go" }, content: [{ type: "text", text: "x := `a*b`\n\ny" }] }] },
      { type: "codeBlock" },
      { type: "heading", attrs: { level: 2 }, content: [{ type: "text", text: "Head *x*" }] },
      { type: "horizontalRule" },
    ],
  },
];

const err = (e: unknown) => (e instanceof Error ? e.message : String(e));

const md = inputs.map((input) => {
  try {
    const blocks = markdownToBlocks(input);
    const doc = { type: "doc", content: blocks };
    let change: any, markdown: any;
    try {
      change = changeOfDoc(doc);
      markdown = docToMarkdown(doc);
    } catch (e) {
      change = { error: err(e) };
    }
    return { input, blocks, change, markdown };
  } catch (e) {
    return { input, error: err(e) };
  }
});

const doc = docs.map((d) => {
  let change: any;
  try {
    change = changeOfDoc(d);
  } catch (e) {
    change = { error: err(e) };
  }
  let markdown: any;
  try {
    markdown = docToMarkdown(d);
  } catch (e) {
    markdown = { error: err(e) };
  }
  return { doc: d, change, markdown };
});

await Bun.write(new URL("../markdown.json", import.meta.url), JSON.stringify({ markdown: md, docs: doc }, null, 1) + "\n");
console.log(`wrote ${md.length} markdown cases, ${doc.length} documents`);
