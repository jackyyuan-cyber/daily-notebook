import { describe, expect, test } from "bun:test";
import { renderShare, safeHref } from "./render";

const doc = (...content: unknown[]) => JSON.stringify({ type: "doc", content });
const p = (...content: unknown[]) => ({ type: "paragraph", content });
const text = (t: string, marks?: unknown[]) => ({ type: "text", text: t, marks });

const note = (content: string, extra = {}) => ({
  title: "标题",
  kind: "note" as const,
  journal_date: null,
  content,
  updated_at: Date.UTC(2026, 11, 2),
  ...extra,
});

const png = new Uint8Array([137, 80, 78, 71]);
const deps = { attachment: async (id: string) => (id === "img1" ? { mime: "image/png", data: png } : undefined) };
const SLUG = "AbCdEfGhIjKlMnOpQrStUv";

describe("renderShare", () => {
  test("escapes text and the title", async () => {
    const r = await renderShare(note(doc(p(text("<script>alert(1)</script> & \"x\""))), { title: "<b>t</b>" }), SLUG, deps);
    expect(r.html).not.toContain("<script>alert");
    expect(r.html).toContain("&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;x&quot;");
    expect(r.html).toContain("<title>&lt;b&gt;t&lt;/b&gt;</title>");
    expect(r.html).toContain(`<base href="/s/${SLUG}/">`);
    // The only script is the server's.
    expect(r.html.match(/<script/g)?.length).toBe(1);
    expect(r.html).toContain('<script src="/_/share.js">');
  });

  test("drops unsafe links", async () => {
    expect(safeHref("javascript:alert(1)")).toBeNull();
    expect(safeHref("file:///etc/passwd")).toBeNull();
    expect(safeHref("https://example.com/a?b=1")).toBe("https://example.com/a?b=1");
    const r = await renderShare(
      note(doc(p(text("bad", [{ type: "link", attrs: { href: "javascript:alert(1)" } }]), text("good", [{ type: "link", attrs: { href: "https://ok.example" } }])))),
      SLUG,
      deps,
    );
    expect(r.html).not.toContain("javascript:");
    expect(r.html).toContain('href="https://ok.example/"');
  });

  test("images, stored files and HTML blocks become files", async () => {
    const r = await renderShare(
      note(
        doc(
          { type: "image", attrs: { attachment: "img1", alt: "a", width: 10, height: 20 } },
          { type: "image", attrs: { attachment: "gone" } },
          { type: "video", attrs: { file: "abcdef123456.mp4", name: "v.mp4" } },
          { type: "video", attrs: { embed: "bilibili", embedId: "BV1xx411c7mD" } },
          { type: "pdf", attrs: { file: "0123456789ab.pdf", name: "a.pdf", size: 2048 } },
          { type: "attachment", attrs: { file: "fedcba987654.docx", name: "报告.docx", size: 10 } },
          { type: "attachment", attrs: { file: "../../etc/passwd", name: "x" } },
          { type: "htmlBlock", attrs: { code: "<b>hi</b>" } },
        ),
      ),
      SLUG,
      deps,
    );
    const names = r.files.map((f) => f.name).sort();
    expect(names).toContain("img1.png");
    expect(names).toContain("abcdef123456.mp4");
    expect(names).toContain("0123456789ab.pdf");
    expect(names).toContain("fedcba987654.docx");
    expect(names.some((n) => n.includes(".."))).toBe(false);
    const html = r.files.find((f) => f.name.endsWith(".html"))!;
    expect(new TextDecoder().decode(html.data)).toContain("<b>hi</b>");
    expect(r.files.find((f) => f.name === "img1.png")!.data).toEqual(png);
    expect(r.files.find((f) => f.name === "abcdef123456.mp4")!.media).toBe("abcdef123456.mp4");
    expect(r.html).toContain('<img src="f/img1.png"');
    expect(r.html).toContain('<video src="f/abcdef123456.mp4"');
    expect(r.html).toContain("player.bilibili.com/player.html?bvid=BV1xx411c7mD");
    expect(r.html).toContain('download="报告.docx"');
    expect(r.html).toContain('sandbox="allow-scripts allow-popups allow-forms allow-modals"');
    expect(r.warnings.length).toBe(1);
  });

  test("tasks, code and tables", async () => {
    const r = await renderShare(
      note(
        doc(
          { type: "taskList", content: [{ type: "taskItem", attrs: { checked: true }, content: [p(text("done"))] }] },
          { type: "codeBlock", attrs: { language: "js" }, content: [text("const a = '<x>';")] },
          {
            type: "table",
            content: [{ type: "tableRow", content: [{ type: "tableHeader", attrs: { colspan: 2 }, content: [p(text("h"))] }] }],
          },
        ),
      ),
      SLUG,
      deps,
    );
    expect(r.html).toContain('class="task done"');
    expect(r.html).toContain("hljs-keyword");
    expect(r.html).toContain("&lt;x&gt;");
    expect(r.html).toContain('<th colspan="2">');
  });

  test("journal days without a title use the date", async () => {
    const r = await renderShare(note(doc(p(text("x"))), { title: "", kind: "journal", journal_date: "2026-12-02" }), SLUG, deps);
    expect(r.html).toContain("<h1>2026年12月2日");
  });
  test("a link card's stored preview image goes with the page", async () => {
    const card = (attrs: Record<string, unknown>) => ({ type: "linkCard", attrs: { href: "https://site.com/post", title: "Post", ...attrs } });
    const r = await renderShare(note(doc(card({ image: "", imageAttachment: "img1" }), card({ image: "https://site.com/og.png" }))), SLUG, deps);
    expect(r.html).toContain('<img src="f/img1.png"');
    expect(r.files.map((f) => f.name)).toContain("img1.png");
    expect(r.html).toContain('<img src="https://site.com/og.png"');
  });
});
