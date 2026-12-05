import { Fragment, useEffect, useRef, useState } from "react";
import { BookOpen, ChevronRight, Folder, FolderPlus, FolderUp, Pencil, Plus, SquarePen, Trash2 } from "lucide-react";
import { useUI } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { useMenu } from "./common";
import { NOTE_DRAG_TYPE, moveNoteWithToast, newNote } from "../features/notes/Notes";
import { EMPTY_TREE, canMoveFolder, pathLabel, subtreeIds, type FolderNode } from "../lib/folderTree";
import { toast } from "./Toast";

/** MIME type a dragged folder carries. */
const FOLDER_DRAG_TYPE = "application/x-dn-folder";
const COLLAPSED_KEY = "dn-folders-collapsed";
const INDENT = 14;

/** Which folders are folded shut, remembered on this device only. */
function useCollapsed() {
  const [set, setSet] = useState<Set<string>>(() => {
    try {
      return new Set(JSON.parse(localStorage.getItem(COLLAPSED_KEY) ?? "[]") as string[]);
    } catch {
      return new Set();
    }
  });
  const update = (fn: (s: Set<string>) => void) =>
    setSet((prev) => {
      const next = new Set(prev);
      fn(next);
      localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
      return next;
    });
  return {
    has: (id: string) => set.has(id),
    toggle: (id: string) => update((s) => void (s.has(id) ? s.delete(id) : s.add(id))),
    expand: (...ids: (string | null | undefined)[]) =>
      ids.some((id) => id && set.has(id)) && update((s) => ids.forEach((id) => id && s.delete(id))),
  };
}

/** The notes panel's folder tree and tags: filters for the list below it.
 *  `tags={false}` leaves the tags out (the mac sidebar lists them itself). */
export function FolderNav({ tags: showTags = true }: { tags?: boolean } = {}) {
  const ui = useUI();
  const tree = useAsync(repo.listFolders, [], EMPTY_TREE);
  const tags = useAsync(repo.listTags, [], []);
  /** Where a new folder is being named: its parent, or null for top level. */
  const [adding, setAdding] = useState<{ parent: string | null } | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  const menu = useMenu();
  const collapsed = useCollapsed();
  const [over, setOver] = useState<string | null>(null);
  const dragFolder = useRef<string | null>(null);
  const openTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  // Active folder inside a folded one: unfold the way to it.
  const active = ui.section === "notes" && ui.folderId ? tree.byId.get(ui.folderId) : undefined;
  useEffect(() => {
    const up: string[] = [];
    for (let n = active; n?.parent; n = tree.byId.get(n.parent)) up.push(n.parent);
    collapsed.expand(...up);
  }, [active?.id, tree]);

  const moveFolder = async (id: string, parent: string | null) => {
    if (!(await repo.moveFolder(id, parent))) return;
    collapsed.expand(parent);
    ui.bump();
    const target = parent ? tree.byId.get(parent) : undefined;
    toast(target ? `已移到「${pathLabel(target)}」` : "已移到顶层");
  };

  // Notes dragged from the list drop onto folders, 笔记 (no folder) or 回收站;
  // folders drop onto other folders, or the 文件夹 header for top level.
  // `folderParent` is the parent a dropped folder gets; undefined refuses folders.
  const dropTarget = (key: string, onNote?: (noteId: string) => void, folderParent?: string | null) => ({
    onDragOver: (e: React.DragEvent) => {
      const types = e.dataTransfer.types;
      const dragged = dragFolder.current;
      const ok =
        (onNote && types.includes(NOTE_DRAG_TYPE)) ||
        (folderParent !== undefined &&
          types.includes(FOLDER_DRAG_TYPE) &&
          !!dragged &&
          canMoveFolder(tree, dragged, folderParent));
      if (!ok) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      if (over !== key) {
        setOver(key);
        // Hovering a folded folder unfolds it, so a drop can reach inside.
        clearTimeout(openTimer.current);
        if (folderParent && collapsed.has(folderParent)) {
          openTimer.current = setTimeout(() => collapsed.expand(folderParent), 600);
        }
      }
    },
    onDragLeave: () => {
      clearTimeout(openTimer.current);
      setOver((o) => (o === key ? null : o));
    },
    onDrop: (e: React.DragEvent) => {
      clearTimeout(openTimer.current);
      setOver(null);
      const note = e.dataTransfer.getData(NOTE_DRAG_TYPE);
      const folder = e.dataTransfer.getData(FOLDER_DRAG_TYPE);
      if (note && onNote) onNote(note);
      else if (folder && folderParent !== undefined) {
        e.preventDefault();
        void moveFolder(folder, folderParent);
      }
    },
  });
  const dropClass = (key: string) => (over === key ? " drop" : "");

  const submitFolder = async (name: string, id?: string) => {
    const n = name.trim();
    if (n) {
      if (id) await repo.renameFolder(id, n);
      else ui.showNotes({ folderId: await repo.createFolder(n, adding?.parent ?? null) });
      ui.bump();
    }
    setAdding(null);
    setRenaming(null);
  };

  const addFolder = (parent: string | null) => {
    collapsed.expand(parent);
    setAdding({ parent });
  };

  // With no nesting anywhere, leave out the caret column entirely.
  const nested = tree.flat.some((n) => n.children.length);
  const pad = (depth: number) => 8 + depth * INDENT - (nested ? 4 : 0);

  const deleteFolder = async (f: FolderNode) => {
    const ids = subtreeIds(tree, f.id);
    const notes = ids.reduce((sum, id) => sum + (tree.byId.get(id)?.count ?? 0), 0);
    const parts = [
      ids.length > 1 ? `${ids.length - 1} 个子文件夹` : "",
      notes ? `${notes} 篇笔记（移到回收站）` : "",
    ].filter(Boolean);
    const what = parts.length ? `，连同其中的${parts.join("和")}` : "";
    if (!confirm(`删除文件夹「${f.name}」${what}？`)) return;
    await repo.deleteFolder(f.id);
    if (ui.folderId && ids.includes(ui.folderId)) ui.showNotes({ folderId: f.parent });
    ui.bump();
  };

  const folderNode = (f: FolderNode): React.ReactNode => {
    const open = !collapsed.has(f.id);
    return (
      <Fragment key={f.id}>
        {renaming === f.id ? (
          <FolderInput indent={pad(f.depth)} initial={f.name} onSubmit={(n) => submitFolder(n, f.id)} />
        ) : (
          <button
            className={"nav-item" + (ui.section === "notes" && ui.folderId === f.id ? " active" : "") + dropClass(f.id)}
            style={{ paddingLeft: pad(f.depth) }}
            title={f.depth ? pathLabel(f) : undefined}
            onClick={() => ui.showNotes({ folderId: f.id })}
            onDoubleClick={() => setRenaming(f.id)}
            draggable
            onDragStart={(e) => {
              e.dataTransfer.setData(FOLDER_DRAG_TYPE, f.id);
              e.dataTransfer.effectAllowed = "move";
              dragFolder.current = f.id;
            }}
            onDragEnd={() => {
              dragFolder.current = null;
              setOver(null);
            }}
            {...dropTarget(f.id, (id) => moveNoteWithToast(id, f), f.id)}
            onContextMenu={(e) =>
              menu.open(e, [
                { label: "新建笔记", icon: SquarePen, onClick: () => newNote(f.id) },
                { label: "新建子文件夹", icon: FolderPlus, onClick: () => addFolder(f.id) },
                { label: "重命名", icon: Pencil, onClick: () => setRenaming(f.id) },
                ...(f.parent ? [{ label: "移到顶层", icon: FolderUp, onClick: () => moveFolder(f.id, null) }] : []),
                { separator: true },
                { label: "删除文件夹", icon: Trash2, danger: true, onClick: () => deleteFolder(f) },
              ])
            }
          >
            {nested &&
              (f.children.length ? (
                <span
                  className={"nav-caret" + (open ? " open" : "")}
                  title={open ? "折叠" : "展开"}
                  onClick={(e) => {
                    e.stopPropagation();
                    collapsed.toggle(f.id);
                  }}
                  onDoubleClick={(e) => e.stopPropagation()}
                >
                  <ChevronRight size={12} />
                </span>
              ) : (
                <span className="nav-caret" />
              ))}
            <Folder size={16} />
            <span className="nav-label">{f.name}</span>
            <span
              className="nav-add"
              role="button"
              title={`在「${f.name}」新建笔记`}
              onClick={(e) => {
                e.stopPropagation();
                void newNote(f.id);
              }}
              onDoubleClick={(e) => e.stopPropagation()}
            >
              <Plus size={14} />
            </span>
          </button>
        )}
        {open && f.children.map(folderNode)}
        {adding?.parent === f.id && (
          <FolderInput indent={pad(f.depth + 1)} initial="" onSubmit={(n) => submitFolder(n)} />
        )}
      </Fragment>
    );
  };

  const allActive = ui.section === "notes" && !ui.folderId && !ui.tag;
  return (
    <div className="folder-nav">
      <button
        className={"nav-item" + (allActive ? " active" : "") + dropClass("all")}
        onClick={() => ui.showNotes({})}
        {...dropTarget("all", (id) => moveNoteWithToast(id, null))}
      >
        <BookOpen size={16} />
        <span className="nav-label">全部笔记</span>
      </button>
      <div className={"nav-group-header" + dropClass("folders-root")} {...dropTarget("folders-root", undefined, null)}>
        文件夹
        <button className="icon-btn sm" title="新建文件夹" onClick={() => addFolder(null)}>
          <FolderPlus size={13} />
        </button>
      </div>
      {tree.roots.map(folderNode)}
      {adding?.parent === null && <FolderInput indent={pad(0)} initial="" onSubmit={(n) => submitFolder(n)} />}
      {!tree.flat.length && !adding && (
        <button className="nav-item" style={{ color: "var(--text-3)" }} onClick={() => addFolder(null)}>
          <FolderPlus size={16} />
          <span className="nav-label">新建文件夹</span>
        </button>
      )}
      {showTags && !!tags.length && (
        <div className="tag-chips">
          {tags.map((t) => (
            <button
              key={t.tag}
              className={"tag-chip" + (ui.section === "notes" && ui.tag === t.tag ? " on" : "")}
              title={`#${t.tag}`}
              onClick={() => ui.showNotes(ui.tag === t.tag ? {} : { tag: t.tag })}
            >
              #{t.tag}
            </button>
          ))}
        </div>
      )}
      {menu.node}
    </div>
  );
}

function FolderInput({
  initial,
  indent = 8,
  onSubmit,
}: {
  initial: string;
  indent?: number;
  onSubmit: (name: string) => void;
}) {
  const [v, setV] = useState(initial);
  const done = useRef(false);
  const submit = (name: string) => {
    if (done.current) return;
    done.current = true;
    onSubmit(name);
  };
  return (
    <input
      className="nav-input"
      style={{ marginLeft: Math.max(0, indent - 8), width: `calc(100% - ${Math.max(0, indent - 8)}px)` }}
      autoFocus
      placeholder="文件夹名称"
      value={v}
      onChange={(e) => setV(e.target.value)}
      onBlur={() => submit(v)}
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === "Enter") submit(v);
        if (e.key === "Escape") submit("");
      }}
    />
  );
}
