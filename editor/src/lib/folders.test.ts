import { describe, expect, test } from "bun:test";
import { expandEntries, folderEntries, type Dropped, type FsDirEntry, type FsEntry, type FsFileEntry } from "./folders";

// A fake tree: strings are files, objects are folders.
type Tree = { [name: string]: Tree | string };

function file(name: string): FsFileEntry {
  return { isFile: true, isDirectory: false, name, file: (ok) => ok(new File(["x"], name)) };
}

function dir(name: string, tree: Tree, batch = 2): FsDirEntry {
  const children = Object.entries(tree).map(([n, v]) => (typeof v === "string" ? file(n) : dir(n, v, batch)));
  return {
    isFile: false,
    isDirectory: true,
    name,
    // Hands entries back a few at a time, like readEntries does.
    createReader: () => {
      let at = 0;
      return {
        readEntries: (ok) => {
          const next = children.slice(at, at + batch);
          at += batch;
          queueMicrotask(() => ok(next));
        },
      };
    },
  };
}

// "name" for a file dropped on its own, "~name" for one from inside a folder.
const show = (items: Dropped[]) =>
  items.map((i) => (i instanceof File ? i.name : "heading" in i ? `# ${i.heading}` : `~${i.fromFolder.name}`));

describe("expandEntries", () => {
  test("files before subfolders, natural order, one heading per folder with files", async () => {
    const root = dir("设计稿", {
      "b.png": "",
      icons: { "icon10.svg": "", "icon2.svg": "" },
      "a.pdf": "",
      empty: { deeper: { "x.txt": "" } },
    });
    const r = await expandEntries([root]);
    expect(show(r.items)).toEqual([
      "# 设计稿",
      "~a.pdf",
      "~b.png",
      "# 设计稿 / empty / deeper",
      "~x.txt",
      "# 设计稿 / icons",
      "~icon2.svg",
      "~icon10.svg",
    ]);
    expect(r.skipped).toBe(0);
    expect(r.folders).toEqual(["设计稿"]);
  });

  test("skips hidden files, .git and __MACOSX", async () => {
    const root = dir("p", { ".DS_Store": "", ".git": { HEAD: "" }, __MACOSX: { "a.png": "" }, "k.md": "" });
    expect(show((await expandEntries([root])).items)).toEqual(["# p", "~k.md"]);
  });

  test("keeps drop order for a mix of files and folders", async () => {
    const r = await expandEntries([file("z.txt"), dir("d", { "a.txt": "" }), file("a.txt")]);
    expect(show(r.items)).toEqual(["z.txt", "# d", "~a.txt", "a.txt"]);
  });

  test("stops at the file limit and counts the rest", async () => {
    const root = dir("d", { "1": "", "2": "", "3": "", sub: { "4": "", "5": "" } });
    const r = await expandEntries([root, file("6")], { files: 2, depth: 8 });
    expect(show(r.items)).toEqual(["# d", "~1", "~2"]);
    expect(r.skipped).toBe(4);
  });

  test("does not go deeper than the depth limit", async () => {
    const root = dir("a", { "1": "", b: { "2": "", c: { "3": "", d: { "4": "" } } } });
    const r = await expandEntries([root], { files: 100, depth: 1 });
    expect(show(r.items)).toEqual(["# a", "~1", "# a / b", "~2"]);
    expect(r.skipped).toBe(2);
  });

  test("an empty folder gives nothing", async () => {
    const r = await expandEntries([dir("e", { ".DS_Store": "" })]);
    expect(r.items).toEqual([]);
    expect(r.folders).toEqual(["e"]);
  });
});

describe("folderEntries", () => {
  const dt = (entries: (FsEntry | null)[]) =>
    ({
      items: entries.map((e) => ({ kind: "file", webkitGetAsEntry: () => e })),
    }) as unknown as DataTransfer;

  test("null when nothing dropped is a folder", () => {
    expect(folderEntries(dt([file("a.png")]))).toBeNull();
    expect(folderEntries(null)).toBeNull();
  });

  test("all entries when any is a folder", () => {
    const entries = folderEntries(dt([file("a.png"), dir("d", {}), null]));
    expect(entries?.map((e) => e.name)).toEqual(["a.png", "d"]);
  });
});
