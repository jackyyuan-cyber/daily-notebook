import { expect, test } from "bun:test";
import { getSchema, Node, type Editor, type JSONContent } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { EditorState, type Transaction } from "@tiptap/pm/state";
import { localizeResources, webResources, type Stored } from "./localize";

// Stand-ins with the editor's attributes (the real nodes pull in the UI store).
const block = (name: string, attrs: string[]) =>
  Node.create({
    name,
    group: "block",
    atom: true,
    addAttributes: () => Object.fromEntries(attrs.map((a) => [a, { default: null }])),
  });
const schema = getSchema([
  StarterKit,
  block("image", ["attachment", "src", "alt", "width", "height", "widthPct"]),
  block("video", ["media", "file", "src", "embed", "embedId", "name", "width", "height", "widthPct", "uploadKey"]),
  block("linkCard", ["href", "view", "title", "image", "imageAttachment", "icon"]),
]);

/** Just enough of an Editor for the localizer: a state and a dispatch. */
function fakeEditor(content: JSONContent[]) {
  const ed = {
    isDestroyed: false,
    state: EditorState.create({ schema, doc: schema.nodeFromJSON({ type: "doc", content }) }),
    view: { dispatch: (tr: Transaction) => (ed.state = ed.state.apply(tr)) },
  };
  return ed as unknown as Editor & { state: EditorState };
}

const img = (src: string | null, extra: Record<string, unknown> = {}) => ({ type: "image", attrs: { src, ...extra } });
const vid = (attrs: Record<string, unknown>) => ({ type: "video", attrs });
const nodes = (ed: Editor) => (ed.state.doc.toJSON() as JSONContent).content!;

test("finds web images and direct video links, each once, images first", () => {
  const ed = fakeEditor([
    vid({ src: "https://v.com/a.mp4" }),
    img("https://a.com/1.png"),
    {
      type: "bulletList",
      content: [{ type: "listItem", content: [{ type: "paragraph" }, img("https://a.com/1.png")] }],
    },
    img(null, { attachment: "kept" }),
    img("data:image/png;base64,AAAA"),
    vid({ embed: "bilibili", embedId: "BV1" }),
    vid({ media: "m1", file: "m1.mp4" }),
  ]);
  expect(webResources(ed.state.doc)).toEqual([
    { kind: "image", url: "https://a.com/1.png" },
    { kind: "video", url: "https://v.com/a.mp4" },
  ]);
});

test("every block using an address is pointed at its local copy; failures stay links", async () => {
  const ed = fakeEditor([
    img("https://a.com/1.png", { widthPct: 40 }),
    img("https://a.com/gone.png"),
    img("https://a.com/1.png"),
    vid({ src: "https://v.com/a.mp4" }),
  ]);
  const asked: string[] = [];
  const keep = {
    image: async (url: string): Promise<Stored> => {
      asked.push(url);
      if (url.includes("gone")) throw new Error("网站返回 404 Not Found");
      return { src: null, attachment: "att1", width: 10, height: 20 };
    },
    video: async (url: string): Promise<Stored> => {
      asked.push(url);
      return { src: null, media: "m9", file: "m9.mp4", name: "a.mp4", width: 640, height: 360 };
    },
  };
  const progress: string[] = [];
  const r = await localizeResources(ed, { onProgress: (d, t) => progress.push(`${d}/${t}`), keep });
  expect(asked.sort()).toEqual(["https://a.com/1.png", "https://a.com/gone.png", "https://v.com/a.mp4"]);
  expect(r).toEqual({ kept: 2, failed: [{ url: "https://a.com/gone.png", error: "网站返回 404 Not Found" }], busy: 0 });
  expect(progress.at(-1)).toBe("3/3");
  const out = nodes(ed);
  expect(out[0]!.attrs).toMatchObject({ src: null, attachment: "att1", width: 10, height: 20, widthPct: 40 });
  expect(out[1]!.attrs).toMatchObject({ src: "https://a.com/gone.png", attachment: null });
  expect(out[2]!.attrs!.attachment).toBe("att1");
  expect(out[3]!.attrs).toMatchObject({ src: null, media: "m9", file: "m9.mp4", width: 640 });
  expect(webResources(ed.state.doc)).toEqual([{ kind: "image", url: "https://a.com/gone.png" }]);
});

test("a block added while downloading is updated too; one removed is left alone", async () => {
  const ed = fakeEditor([img("https://a.com/1.png"), { type: "paragraph" }]);
  const r = await localizeResources(ed, {
    keep: {
      image: async () => {
        // The user edits meanwhile: the image is deleted, then pasted again lower down.
        ed.view.dispatch(ed.state.tr.delete(0, ed.state.doc.child(0).nodeSize));
        ed.view.dispatch(
          ed.state.tr.insert(ed.state.doc.content.size, schema.nodeFromJSON(img("https://a.com/1.png"))),
        );
        return { src: null, attachment: "att1" };
      },
      video: () => Promise.reject(new Error("unused")),
    },
  });
  expect(r.kept).toBe(1);
  const out = nodes(ed);
  expect(out.map((n) => n.type)).toEqual(["paragraph", "image"]);
  expect(out[1]!.attrs!.attachment).toBe("att1");
});

test("overlapping runs never download an address twice", async () => {
  const ed = fakeEditor([img("https://a.com/1.png"), img("https://a.com/2.png")]);
  const asked: string[] = [];
  let release!: () => void;
  const keep = {
    image: (url: string) => {
      asked.push(url);
      return new Promise<Stored>((res) => (release = () => res({ src: null, attachment: "a" })));
    },
    video: () => Promise.reject(new Error("unused")),
  };
  // A paste brought in 1.png; while it downloads the user runs the menu item.
  const auto = localizeResources(ed, { only: [{ kind: "image", url: "https://a.com/1.png" }], keep });
  const manual = localizeResources(ed, {
    keep: { ...keep, image: async (url) => (asked.push(url), { src: null, attachment: "b" }) },
  });
  expect((await manual).busy).toBe(1);
  release();
  expect((await auto).kept).toBe(1);
  expect(asked.sort()).toEqual(["https://a.com/1.png", "https://a.com/2.png"]);
  expect(webResources(ed.state.doc)).toEqual([]);
});

test("the swap to a local copy is not an undo step", async () => {
  const ed = fakeEditor([img("https://a.com/1.png")]);
  const metas: unknown[] = [];
  const dispatch = ed.view.dispatch;
  ed.view.dispatch = (tr: Transaction) => (metas.push(tr.getMeta("addToHistory")), dispatch(tr));
  await localizeResources(ed, {
    keep: { image: async () => ({ src: null, attachment: "a" }), video: () => Promise.reject(new Error("unused")) },
  });
  expect(metas).toEqual([false]);
});

test("a link card's preview image is kept; sharing an address with an image block downloads it once", async () => {
  const card = (image: string, extra: Record<string, unknown> = {}) => ({
    type: "linkCard",
    attrs: { href: "https://site.com/post", title: "Post", image, icon: "https://site.com/favicon.ico", ...extra },
  });
  const ed = fakeEditor([card("https://site.com/og.png"), img("https://site.com/og.png"), card("", { imageAttachment: "old" })]);
  expect(webResources(ed.state.doc)).toEqual([{ kind: "image", url: "https://site.com/og.png" }]);
  const asked: string[] = [];
  const r = await localizeResources(ed, {
    keep: {
      image: async (url) => (asked.push(url), { attachment: "att7", width: 1200, height: 630 }),
      video: () => Promise.reject(new Error("unused")),
    },
  });
  expect(r.kept).toBe(1);
  expect(asked).toEqual(["https://site.com/og.png"]);
  const out = nodes(ed);
  // The card drops the web address; its icon and link stay as they were.
  expect(out[0]!.attrs).toMatchObject({ image: "", imageAttachment: "att7", href: "https://site.com/post", icon: "https://site.com/favicon.ico" });
  expect(out[0]!.attrs).not.toHaveProperty("width");
  expect(out[1]!.attrs).toMatchObject({ src: null, attachment: "att7", width: 1200 });
  expect(out[2]!.attrs!.imageAttachment).toBe("old");
});
