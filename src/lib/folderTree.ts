// Builds the folder tree from flat rows. Pure, so it can be tested alone.
//
// Rows come from any device, so the parent links can be broken: a parent may
// be deleted or never have synced, and two devices moving A into B and B into
// A at the same time leave a cycle. Both are repaired here, on read, the same
// way on every device: an orphan becomes top level, and each cycle is cut at
// its member with the smallest id.

export interface FolderRow {
  id: string;
  name: string;
  parent_id: string | null;
  count: number;
}

export interface FolderNode extends FolderRow {
  /** The effective parent after repair (may differ from parent_id). */
  parent: string | null;
  depth: number;
  /** Names from the top-level folder down to this one. */
  path: string[];
  children: FolderNode[];
}

export interface FolderTree {
  roots: FolderNode[];
  /** Every folder in display order: each parent before its children. */
  flat: FolderNode[];
  byId: Map<string, FolderNode>;
}

export const EMPTY_TREE: FolderTree = { roots: [], flat: [], byId: new Map() };

/** Parent ids after dropping orphans and cutting cycles. */
function effectiveParents(rows: FolderRow[]): Map<string, string | null> {
  const parent = new Map<string, string | null>();
  for (const r of rows) parent.set(r.id, r.parent_id);
  for (const r of rows) {
    const p = parent.get(r.id);
    if (p != null && (p === r.id || !parent.has(p))) parent.set(r.id, null);
  }
  for (const r of rows) {
    // Walk up; meeting a folder already on this walk means a cycle.
    const walk: string[] = [];
    const seen = new Set<string>();
    let cur: string | null = r.id;
    while (cur != null && !seen.has(cur)) {
      seen.add(cur);
      walk.push(cur);
      cur = parent.get(cur) ?? null;
    }
    if (cur != null) {
      const cycle = walk.slice(walk.indexOf(cur));
      const cut = cycle.reduce((a, b) => (b < a ? b : a));
      parent.set(cut, null);
    }
  }
  return parent;
}

/** Rows must already be in sibling display order. */
export function buildTree(rows: FolderRow[]): FolderTree {
  const parent = effectiveParents(rows);
  const byId = new Map<string, FolderNode>();
  for (const r of rows) byId.set(r.id, { ...r, parent: parent.get(r.id) ?? null, depth: 0, path: [], children: [] });
  const roots: FolderNode[] = [];
  for (const n of byId.values()) (n.parent ? byId.get(n.parent)!.children : roots).push(n);
  const flat: FolderNode[] = [];
  const visit = (n: FolderNode, depth: number, path: string[]) => {
    n.depth = depth;
    n.path = [...path, n.name];
    flat.push(n);
    for (const c of n.children) visit(c, depth + 1, n.path);
  };
  for (const r of roots) visit(r, 0, []);
  return { roots, flat, byId };
}

/** True when `id` is `ancestor` or sits anywhere below it. */
export function isWithin(tree: FolderTree, id: string, ancestor: string): boolean {
  for (let n = tree.byId.get(id); n; n = n.parent ? tree.byId.get(n.parent) : undefined) {
    if (n.id === ancestor) return true;
  }
  return false;
}

/** `id` and every folder below it, parents before children. */
export function subtreeIds(tree: FolderTree, id: string): string[] {
  const out: string[] = [];
  const visit = (n: FolderNode) => {
    out.push(n.id);
    n.children.forEach(visit);
  };
  const n = tree.byId.get(id);
  if (n) visit(n);
  return out;
}

/** Whether a folder may move under `target` (null for top level). */
export function canMoveFolder(tree: FolderTree, id: string, target: string | null): boolean {
  const n = tree.byId.get(id);
  if (!n || n.parent === target) return false;
  return target === null || (tree.byId.has(target) && !isWithin(tree, target, id));
}

export const pathLabel = (n: FolderNode) => n.path.join(" / ");
