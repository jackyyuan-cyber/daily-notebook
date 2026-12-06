// Writes the iOS app's copy of the subscription brands from the Mac app's
// table (src/features/ledger/brands.tsx): the Swift table, one template image
// per logo, and one image in its own colours per mark of brandMarks.ts. Run
// after that table changes:
//
//   bun ios/tools/brands.ts
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { BRANDS, KINDS } from "../../src/features/ledger/brands";

const app = join(import.meta.dir, "../DailyNotebook");
const assets = join(app, "Assets.xcassets/Brands");

/** lucide glyphs as SF Symbols. */
const SYMBOLS: Record<string, string> = { Dumbbell: "dumbbell.fill", Headphones: "headphones" };

const hex = (c: string) => {
  const h = c.slice(1);
  return "0x" + (h.length === 3 ? [...h].map((x) => x + x).join("") : h).toLowerCase();
};
const str = (s: string) => JSON.stringify(s);
const info = { author: "xcode", version: 1 };

rmSync(assets, { recursive: true, force: true });
mkdirSync(assets, { recursive: true });
writeFileSync(join(assets, "Contents.json"), JSON.stringify({ info, properties: { "provides-namespace": true } }, null, 2) + "\n");

/** One vector image of the catalog; a template one takes the colour it is drawn in. */
function image(name: string, svg: string, template: boolean) {
  const dir = join(assets, `${name}.imageset`);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, `${name}.svg`), svg + "\n");
  writeFileSync(
    join(dir, "Contents.json"),
    JSON.stringify(
      {
        images: [{ filename: `${name}.svg`, idiom: "universal" }],
        info,
        properties: { "preserves-vector-representation": true, "template-rendering-intent": template ? "template" : "original" },
      },
      null,
      2,
    ) + "\n",
  );
}

const lines: string[] = [];
const logos = new Set<string>();
for (const b of BRANDS) {
  const args = [str(b.name), `[${b.match.map(str).join(", ")}]`, `kind: .${b.kind}`];
  if (b.pick) args.push("pick: true");
  args.push(`bg: ${hex(b.bg)}`);
  if (b.fg) args.push(`fg: ${hex(b.fg)}`);
  if (b.logo) {
    args.push(`logo: ${str(b.logo.slug)}`);
    if (b.full) args.push(`full: .${b.full}`, `back: ${hex(b.back ?? "#fff")}`);
    logos.add(b.logo.slug);
    image(
      b.logo.slug,
      `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="${b.logo.path}"/></svg>`,
      true,
    );
  } else if (b.art) {
    // Drawn in the tile's own foreground, so that a mark with colours of its
    // own and a plain one are the same kind of image.
    const { slug, width, height, body } = b.art;
    const k = 24 / Math.max(width, height);
    args.push(`art: ${str("art-" + slug)}`);
    logos.add("art-" + slug);
    image(
      "art-" + slug,
      `<svg xmlns="http://www.w3.org/2000/svg" width="${+(width * k).toFixed(2)}" height="${+(height * k).toFixed(2)}" viewBox="0 0 ${width} ${height}">${body.replaceAll("currentColor", b.fg ?? "#fff")}</svg>`,
      false,
    );
  } else if (b.icon) {
    const given = (b.icon as { displayName?: string; name?: string }).displayName ?? b.icon.name;
    const symbol = SYMBOLS[given];
    if (!symbol) throw new Error(`no SF Symbol for ${given} (${b.name})`);
    args.push(`symbol: ${str(symbol)}`);
  }
  args.push(`category: ${str(b.category)}`);
  if (b.cur) args.push(`cur: ${str(b.cur)}`);
  lines.push(`        Brand(${args.join(", ")}),`);
}

writeFileSync(
  join(app, "Data/BrandTable.swift"),
  `// Written by ios/tools/brands.ts from src/features/ledger/brands.tsx; edit
// that table and run the tool again. Logos are simple-icons paths (CC0) as
// template images in Assets/Brands; the art-… images are the marks of
// src/features/ledger/brandMarks.ts, which says where each comes from. The
// marks belong to their owners.
extension Brand {
    /// The shelves the apps are picked from, in order.
    enum Kind: String, CaseIterable, Identifiable {
        case ${KINDS.map((k) => k.key).join(", ")}

        var id: String { rawValue }

        var label: String {
            switch self {
${KINDS.map((k) => `            case .${k.key}: ${str(k.label)}`).join("\n")}
            }
        }
    }

    static let all: [Brand] = [
${lines.join("\n")}
    ]
}
`,
);
console.log(`${BRANDS.length} brands, ${logos.size} logos`);
