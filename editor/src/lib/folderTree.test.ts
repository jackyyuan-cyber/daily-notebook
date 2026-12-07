import { describe, expect, test } from "bun:test";
import { buildTree, canMoveFolder, pathLabel, subtreeIds, type FolderRow } from "./folderTree";

const row = (id: string, parent_id: string | null = null): FolderRow => ({ id, name: id.toUpperCase(), parent_id, count: 0 });

describe("buildTree", () => {
  test("nests children under parents, parents first", () => {
    const t = buildTree([row("c", "b"), row("a"), row("b", "a"), row("d")]);
    expect(t.roots.map((n) => n.id)).toEqual(["a", "d"]);
    expect(t.flat.map((n) => `${n.id}:${n.depth}`)).toEqual(["a:0", "b:1", "c:2", "d:0"]);
    expect(pathLabel(t.byId.get("c")!)).toBe("A / B / C");
  });

  test("a folder whose parent is gone becomes top level", () => {
    const t = buildTree([row("a", "deleted"), row("b", "b")]);
    expect(t.roots.map((n) => n.id)).toEqual(["a", "b"]);
    expect(t.byId.get("a")!.parent).toBeNull();
  });

  test("a cycle is cut at its smallest id, whatever the row order", () => {
    // Two devices moved x into y and y into x; z hangs below the cycle.
    for (const rows of [
      [row("y", "x"), row("x", "y"), row("z", "y")],
      [row("z", "y"), row("x", "y"), row("y", "x")],
    ]) {
      const t = buildTree(rows);
      expect(t.roots.map((n) => n.id)).toEqual(["x"]);
      expect(t.flat.map((n) => n.id)).toEqual(["x", "y", "z"]);
    }
  });

  test("longer cycles are cut too", () => {
    const t = buildTree([row("c", "b"), row("b", "a"), row("a", "c")]);
    expect(t.flat.map((n) => `${n.id}:${n.depth}`)).toEqual(["a:0", "b:1", "c:2"]);
  });
});

describe("canMoveFolder", () => {
  const t = buildTree([row("a"), row("b", "a"), row("c", "b"), row("d")]);
  test("refuses moving into itself or below itself", () => {
    expect(canMoveFolder(t, "a", "a")).toBe(false);
    expect(canMoveFolder(t, "a", "c")).toBe(false);
  });
  test("refuses a no-op move", () => {
    expect(canMoveFolder(t, "b", "a")).toBe(false);
    expect(canMoveFolder(t, "a", null)).toBe(false);
  });
  test("allows other moves", () => {
    expect(canMoveFolder(t, "c", null)).toBe(true);
    expect(canMoveFolder(t, "d", "c")).toBe(true);
    expect(canMoveFolder(t, "b", "d")).toBe(true);
  });
});

describe("subtreeIds", () => {
  const t = buildTree([row("a"), row("b", "a"), row("c", "b"), row("e", "a"), row("d")]);
  test("includes the folder and every descendant", () => {
    expect(subtreeIds(t, "a").sort()).toEqual(["a", "b", "c", "e"]);
    expect(subtreeIds(t, "b")).toEqual(["b", "c"]);
    expect(subtreeIds(t, "d")).toEqual(["d"]);
  });
  test("is empty for an unknown folder", () => {
    expect(subtreeIds(t, "zz")).toEqual([]);
  });
});
