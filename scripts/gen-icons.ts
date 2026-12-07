// Writes the lucide icons the app uses as SVG files under gui/icons, which
// gui/icons.go embeds: every lucide name quoted in gui/*.go, the lucide
// imports of the editor page (editor/src), the ledger's category icons and
// EXTRA. Run after using a new icon:
//
//   bun scripts/gen-icons.ts
//
// Icons are named by their lucide file name (folder-plus.svg), and the Go
// side looks them up with icon("folder-plus").
import { readdirSync, readFileSync, writeFileSync, mkdirSync, rmSync, statSync } from "node:fs";
import { join } from "node:path";

const root = new URL("..", import.meta.url).pathname;
const esm = join(root, "node_modules/lucide-react/dist/esm");
const out = join(root, "gui/icons");

// Names built at run time rather than quoted whole in gui/*.go.
const EXTRA = (process.argv.slice(2).length ? process.argv.slice(2) : []).concat([
  "notebook-pen",
  "calendar",
  "list-checks",
  "trash",
  "panel-left-close",
  "panel-left-open",
  "panel-right",
  "circle",
  "circle-check-big",
  "square",
  "square-check",
  "star",
  "pin",
  "pin-off",
  "tag",
  "minus",
  "ellipsis",
  "arrow-up-down",
  "repeat",
  "receipt",
  "users",
  "map",
  "share-2",
  "list-tree",
  "text",
  "maximize",
  "minimize-2",
  "sparkles",
  "command",
  "arrow-up",
  "arrow-down",
  "grip-vertical",
  "undo-2",
  "list-ordered",
  "type",
  "palette",
  "layout-grid",
  "bell",
  "clock",
  "image",
  "trash-2",
  "zap",
  "sun-moon",
  "table-of-contents",
  "unfold-horizontal",
  "panels-top-left",
  "app-window-mac",
  "mail",
  "gallery-vertical-end",
  "circle-arrow-up",
  "columns-2",
]);

// Export name → icon file, from the package's index.
const index = readFileSync(join(esm, "lucide-react.mjs"), "utf8");
const fileOf = new Map<string, string>();
for (const m of index.matchAll(/export \{([^}]*)\} from '\.\/icons\/([a-z0-9-]+)\.mjs'/g)) {
  for (const part of m[1]!.split(",")) {
    const name = part.trim().replace(/^default as /, "");
    if (name) fileOf.set(name, m[2]!);
  }
}

const wanted = new Set<string>(EXTRA);
function walk(dir: string) {
  for (const f of readdirSync(dir)) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) walk(p);
    else if (/\.(tsx?|mts)$/.test(f)) {
      const src = readFileSync(p, "utf8");
      for (const m of src.matchAll(/import\s*\{([^}]*)\}\s*from\s*"lucide-react"/gs)) {
        for (const part of m[1]!.split(",")) {
          const name = part
            .trim()
            .replace(/^type\s+/, "")
            .split(/\s+as\s+/)[0]!
            .trim();
          const file = fileOf.get(name);
          if (file) wanted.add(file);
        }
      }
    }
  }
}
walk(join(root, "editor/src"));
// Icon names the native UI quotes: any string literal in gui/*.go that is
// a lucide file name (a few stray words that are also icon names cost a
// small SVG each).
const files = new Set(fileOf.values());
for (const f of readdirSync(join(root, "gui"))) {
  if (!f.endsWith(".go")) continue;
  for (const m of readFileSync(join(root, "gui", f), "utf8").matchAll(/"([a-z][a-z0-9-]*)"/g)) {
    if (files.has(m[1]!)) wanted.add(m[1]!);
  }
}
// The ledger's category icons (internal/categories).
for (const m of readFileSync(join(root, "internal/categories/categories.json"), "utf8").matchAll(/"icon": "([a-z0-9-]+)"/g)) wanted.add(m[1]!);

rmSync(out, { recursive: true, force: true });
mkdirSync(out, { recursive: true });
const attrs = (o: Record<string, string | number>) =>
  Object.entries(o)
    .filter(([k]) => k !== "key")
    .map(([k, v]) => `${k}="${v}"`)
    .join(" ");
let n = 0;
for (const file of [...wanted].sort()) {
  let mod: { __iconData?: { node: [string, Record<string, string | number>][] } };
  try {
    mod = await import(join(esm, "icons", `${file}.mjs`));
  } catch {
    console.warn(`no lucide icon ${file}`);
    continue;
  }
  // Renamed icons re-export the new one: follow them.
  let node = mod.__iconData?.node;
  if (!node) {
    const to = /from '\.\/([a-z0-9-]+)\.mjs'/.exec(readFileSync(join(esm, "icons", `${file}.mjs`), "utf8"))?.[1];
    if (to) node = (await import(join(esm, "icons", `${to}.mjs`))).__iconData?.node;
  }
  if (!node) continue;
  const body = node.map(([tag, a]) => `<${tag} ${attrs(a)}/>`).join("");
  writeFileSync(
    join(out, `${file}.svg`),
    `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${body}</svg>\n`,
  );
  n++;
}
console.log(`${n} icons in gui/icons`);
