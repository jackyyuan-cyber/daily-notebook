// Regenerates the golden fixtures from the TypeScript renderer:
//
//   TZ=UTC bun internal/sharerender/testdata/gen.ts
//
// (run from the repo root). Reads cases.json and hrefs.json next to this
// file and writes golden/<case>.json and golden/hrefs.json. The Go tests
// render the same input and compare. TZ=UTC because the footer's time is
// in the local zone; the Go test renders with time.UTC.
import { renderShare, safeHref } from "../../../src/share/render";

if (new Date(0).getTimezoneOffset() !== 0) throw new Error("run with TZ=UTC");

const dir = import.meta.dir;
const spec = JSON.parse(await Bun.file(`${dir}/cases.json`).text()) as {
  attachments: Record<string, { mime: string; data: string }>;
  cases: { name: string; slug?: string; note: Record<string, unknown> & { doc?: unknown; text?: string } }[];
};

const b64 = (u: Uint8Array) => Buffer.from(u).toString("base64");
const deps = {
  attachment: async (id: string) => {
    const a = spec.attachments[id];
    return a ? { mime: a.mime, data: new Uint8Array(Buffer.from(a.data, "base64")) } : undefined;
  },
};

for (const c of spec.cases) {
  const { doc, text, ...rest } = c.note;
  const note = {
    title: "",
    kind: "note",
    journal_date: null,
    updated_at: 0,
    ...rest,
    content: text ?? (doc === undefined ? "" : JSON.stringify(doc)),
  } as Parameters<typeof renderShare>[0];
  const slug = c.slug ?? "AbCdEfGhIjKlMnOpQrStUv";
  const r = await renderShare(note, slug, deps);
  const out = {
    note,
    slug,
    attachments: spec.attachments,
    html: r.html,
    files: r.files.map((f) => (f.media ? { name: f.name, media: f.media } : { name: f.name, data: b64(f.data!) })),
    warnings: r.warnings,
  };
  await Bun.write(`${dir}/golden/${c.name}.json`, JSON.stringify(out, null, 1) + "\n");
}

const hrefs = JSON.parse(await Bun.file(`${dir}/hrefs.json`).text()) as string[];
await Bun.write(`${dir}/golden/hrefs.json`, JSON.stringify(hrefs.map((h) => [h, safeHref(h)]), null, 1) + "\n");
console.log(`${spec.cases.length} cases, ${hrefs.length} hrefs`);
