import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// When an editor unmounts, TipTap swaps every node view for its renderHTML
// output while the editor is still on the page. An HTML block renders its
// whole code as text there; laid out, a large block froze the switch for
// ~300 ms. The stylesheet must keep that fallback out of layout.
test("the HTML block's plain rendering is never laid out in the editor", () => {
  const css = readFileSync(join(import.meta.dir, "../../styles/editor.css"), "utf8");
  expect(css).toMatch(/\.ProseMirror div\[data-html-block\]\s*\{\s*display:\s*none;/);
  const src = readFileSync(join(import.meta.dir, "html.tsx"), "utf8");
  expect(src).toContain('["div", { "data-html-block": "" }');
});
