// Writes internal/richdoc/testdata/docs.json: the documents of docs.in.json
// as the editor itself writes them (its schema's attributes filled in,
// ProseMirror's order), which the Go package must read and write back the
// same. Then checks testdata/edits.json, what the Go package writes after
// edits (go test ./internal/richdoc -update): each document there must be
// one the editor reads, and writes back byte for byte.
// Run from editor/: bun ../scripts/gen-richdoc-fixtures.ts
import { getSchema } from "@tiptap/core";
import { contentExtensions } from "../editor/src/components/editor/content";

const dir = new URL("../internal/richdoc/testdata/", import.meta.url);
const schema = getSchema(contentExtensions());
const cases = (await Bun.file(new URL("docs.in.json", dir)).json()) as { name: string; native: boolean[]; doc: unknown }[];
const out = cases.map((c) => {
  const node = schema.nodeFromJSON(c.doc);
  node.check();
  return { name: c.name, native: c.native, doc: JSON.stringify(node.toJSON()) };
});
await Bun.write(new URL("docs.json", dir), JSON.stringify(out, null, 2) + "\n");
console.log(`wrote ${out.length} documents`);

const edits = (await Bun.file(new URL("edits.json", dir)).json()) as { name: string; doc: string }[];
let bad = 0;
for (const e of edits) {
  try {
    const node = schema.nodeFromJSON(JSON.parse(e.doc));
    node.check();
    const again = JSON.stringify(node.toJSON());
    if (again !== e.doc) {
      bad++;
      console.error(`${e.name}: the editor writes it otherwise:\n  go     ${e.doc}\n  editor ${again}`);
    }
  } catch (err) {
    bad++;
    console.error(`${e.name}: not a document of the editor's: ${err}`);
  }
}
console.log(`checked ${edits.length} edited documents, ${bad} wrong`);
if (bad) process.exit(1);
