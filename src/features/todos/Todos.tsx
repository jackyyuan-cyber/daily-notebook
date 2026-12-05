import { useEffect, useRef, useState } from "react";
import { CalendarClock, Check, CircleCheck, Flag, FileText, Inbox, Plus, Sun, Trash2, X } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useAsync, useLoaded } from "../../lib/useAsync";
import { addDays, friendlyDate, relativeTime, today } from "../../lib/date";
import { AutoTextarea, ColHeader, Empty, isTyping, useListKeys, useMenu, useSaver } from "../../components/common";
import { toast, undoToast } from "../../components/Toast";
import { DateInput } from "../../components/DateInput";
import { exitRow, neighborRowId, wait } from "../../lib/motion";

/** Deletes a todo with its row collapsing out, offering undo. */
export async function deleteTodoWithUndo(id: string) {
  const next = neighborRowId(id);
  await exitRow(id);
  await repo.deleteTodo(id);
  const ui = useUI.getState();
  if (ui.todoId === id) ui.openTodo(next);
  ui.bump();
  undoToast("已删除待办", async () => {
    await repo.restoreTodo(id);
    useUI.getState().bump();
  });
}

const FILTERS: { key: repo.TodoFilter | "notes"; label: string; icon: typeof Sun; hint?: string }[] = [
  { key: "today", label: "今天", icon: Sun },
  { key: "upcoming", label: "计划", icon: CalendarClock },
  { key: "all", label: "全部", icon: Inbox },
  { key: "done", label: "已完成", icon: CircleCheck },
  {
    key: "notes",
    label: "笔记中",
    icon: FileText,
    hint: "笔记和日记里未完成的勾选项，输入 [ ] 或 /待办 创建",
  },
];

const PRIORITIES = [
  { value: 0, label: "无" },
  { value: 1, label: "低", color: "var(--blue)" },
  { value: 2, label: "中", color: "var(--amber)" },
  { value: 3, label: "高", color: "var(--red)" },
];

export const FOCUS_QUICK_ADD = "dn:focus-quick-add";

/** 今天 / 明天 / 后天 / 下周 / 周一…周日 and !高 / !中 / !低 (or !1–3) in a quick-add line. */
export function parseQuickTodo(input: string, base = today()): { title: string; due: string | null; priority: number } {
  let title = input;
  let due: string | null = null;
  let priority = 0;
  const rel: Record<string, number> = { 今天: 0, 明天: 1, 后天: 2, 下周: 7 };
  const week = "一二三四五六日";
  title = title.replace(/(^|\s)(今天|明天|后天|下周|(?:下)?(?:周|星期)[一二三四五六日天])(?=\s|$)/, (_, pre: string, w: string) => {
    if (w in rel) due = addDays(base, rel[w]!);
    else {
      const next = w.startsWith("下");
      const target = (week.indexOf(w.slice(-1) === "天" ? "日" : w.slice(-1)) + 1) % 7; // Sun = 0
      const cur = new Date(base + "T00:00:00").getDay();
      let diff = (target - cur + 7) % 7 || 7;
      if (next && diff < 7) diff += 7;
      due = addDays(base, diff);
    }
    return pre;
  });
  title = title.replace(/(^|\s)[!！](高|中|低|[123])(?=\s|$)/, (_, pre: string, p: string) => {
    priority = { 低: 1, 中: 2, 高: 3 }[p as "低"] ?? Number(p);
    return pre;
  });
  return { title: title.replace(/\s+/g, " ").trim(), due, priority };
}

/** The left panel: which todos to show. */
export function TodoFilters() {
  const { todoFilter, setTodoFilter } = useUI();
  const counts = useAsync(repo.todoCounts, [], { today: 0, upcoming: 0, all: 0, done: 0 });
  return (
    <section className="col list-col todo-filters">
      <ColHeader>
        <span className="col-title">待办</span>
      </ColHeader>
      <div className="scroll list-pad">
        {FILTERS.map((f) => (
          <button
            key={f.key}
            className={"nav-item" + (todoFilter === f.key ? " active" : "")}
            title={f.hint}
            onClick={() => setTodoFilter(f.key)}
          >
            <f.icon size={15} />
            <span className="nav-label">{f.label}</span>
            {f.key !== "notes" && <span className="count">{counts[f.key] || ""}</span>}
          </button>
        ))}
      </div>
    </section>
  );
}

/** The todos as a table, driven from the keyboard. */
export function TodoTable() {
  const { todoFilter, todoId, openTodo, bump } = useUI();
  const todos = useAsync(
    () => (todoFilter === "notes" ? Promise.resolve([]) : repo.listTodos(todoFilter)),
    [todoFilter],
    [] as repo.Todo[],
  );
  const tasks = useAsync(() => (todoFilter === "notes" ? repo.listOpenTasks() : Promise.resolve([])), [todoFilter], []);
  const [draft, setDraft] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const menu = useMenu();
  const t = today();
  const parsed = parseQuickTodo(draft);

  useEffect(() => {
    const focus = () => inputRef.current?.focus();
    window.addEventListener(FOCUS_QUICK_ADD, focus);
    return () => window.removeEventListener(FOCUS_QUICK_ADD, focus);
  }, []);

  const add = async () => {
    if (!parsed.title) return;
    const fallback = todoFilter === "today" ? t : todoFilter === "upcoming" ? addDays(t, 1) : null;
    const id = await repo.createTodo(parsed.title, parsed.due ?? fallback);
    if (parsed.priority) await repo.updateTodo(id, { priority: parsed.priority });
    setDraft("");
    bump();
  };

  // Rows being checked off: shown done at once, removed after a beat so
  // the check registers before the row leaves this filter.
  const [flipping, setFlipping] = useState<Set<string>>(new Set());
  const isDone = (todo: repo.Todo) => !!todo.done !== flipping.has(todo.id);

  const toggle = async (todo: repo.Todo) => {
    if (flipping.has(todo.id)) return;
    const done = !todo.done;
    const next = neighborRowId(todo.id);
    setFlipping((f) => new Set(f).add(todo.id));
    await wait(450);
    await exitRow(todo.id);
    await repo.setTodoDone(todo.id, done);
    // The cursor moves on to the next row, so X X X clears a list.
    if (useUI.getState().todoId === todo.id) openTodo(next);
    bump();
    setFlipping((f) => {
      const n = new Set(f);
      n.delete(todo.id);
      return n;
    });
    if (done) {
      undoToast(`已完成「${todo.title || "无标题"}」`, async () => {
        await repo.setTodoDone(todo.id, false);
        useUI.getState().bump();
      });
    } else {
      toast("已移回未完成");
    }
  };

  const setDue = (todo: repo.Todo, due: string | null) => {
    void repo.updateTodo(todo.id, { due_date: due }).then(bump);
    toast(due ? `截止：${friendlyDate(due)}` : "已清除截止日期");
  };

  const dueMenu = (todo: repo.Todo, el: HTMLElement) =>
    menu.openBelow(el, [
      { label: "今天", hint: "1", onClick: () => setDue(todo, t) },
      { label: "明天", hint: "2", onClick: () => setDue(todo, addDays(t, 1)) },
      { label: "后天", hint: "3", onClick: () => setDue(todo, addDays(t, 2)) },
      { label: "下周", hint: "4", onClick: () => setDue(todo, addDays(t, 7)) },
      { separator: true },
      { label: "无日期", hint: "5", onClick: () => setDue(todo, null) },
    ]);

  useListKeys(
    todos.map((x) => x.id),
    todoId,
    openTodo,
  );

  // j / k / x / e / d / p / n / ⌫ when nothing is being typed in.
  const keys = useRef({ todos, todoId, toggle, dueMenu });
  keys.current = { todos, todoId, toggle, dueMenu };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTyping(e.target) || document.querySelector(".overlay, .menu")) return;
      const { todos, todoId, toggle, dueMenu } = keys.current;
      const i = todos.findIndex((x) => x.id === todoId);
      const cur = todos[i];
      const k = e.key.toLowerCase();
      const go = (id: string | undefined) => {
        if (!id) return;
        openTodo(id);
        requestAnimationFrame(() =>
          document.querySelector(`[data-row-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: "nearest" }),
        );
      };
      if (k === "j") go(todos[Math.min(i + 1, todos.length - 1)]?.id);
      else if (k === "k") go(todos[Math.max(i - 1, 0)]?.id);
      else if (k === "n") inputRef.current?.focus();
      else if (!cur) return;
      else if (k === "x") void toggle(cur);
      else if (k === "e") document.querySelector<HTMLTextAreaElement>(".todo-drawer .doc-title")?.focus();
      else if (k === "d") {
        const el = document.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(cur.id)}"] .td-due`);
        if (el) dueMenu(cur, el);
      } else if (k === "p") void repo.updateTodo(cur.id, { priority: (cur.priority + 1) % 4 }).then(bump);
      else if (e.key === "Backspace" || e.key === "Delete") void deleteTodoWithUndo(cur.id);
      else if (e.key === "Escape") openTodo(null);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [openTodo, bump]);

  // Digits pick from an open due-date menu.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const m = document.querySelector(".menu");
      if (!m || !/^[1-5]$/.test(e.key)) return;
      const items = m.querySelectorAll<HTMLButtonElement>(".menu-item");
      items[Number(e.key) - 1]?.click();
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const label = FILTERS.find((f) => f.key === todoFilter)!.label;

  return (
    <main className="col main-col todo-main">
      <ColHeader>
        <span className="col-title">{label}</span>
        {/* The other filters show their count in the filter list already. */}
        {todoFilter === "notes" && <span className="col-count">{tasks.length}</span>}
      </ColHeader>
      {todoFilter !== "notes" && todoFilter !== "done" && (
        <div className="quick-add">
          <Plus size={16} />
          <input
            ref={inputRef}
            placeholder="新建待办"
            title="可写「明天」「周五」「下周」设截止，「!高」「!中」「!低」设优先级  N"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Enter") void add();
              if (e.key === "Escape") e.currentTarget.blur();
            }}
          />
          {draft.trim() && (parsed.due || parsed.priority > 0) && (
            <span className="qa-parsed">
              {parsed.due && (
                <span>
                  <CalendarClock size={11} /> {friendlyDate(parsed.due)}
                </span>
              )}
              {parsed.priority > 0 && (
                <span style={{ color: PRIORITIES[parsed.priority]!.color }}>
                  <Flag size={11} /> {PRIORITIES[parsed.priority]!.label}
                </span>
              )}
            </span>
          )}
        </div>
      )}
      {todoFilter !== "notes" && (
        <div className="td-head">
          <span />
          <span>标题</span>
          <span>{todoFilter === "done" ? "完成于" : "截止"}</span>
          <span>优先级</span>
          <span className="td-created">创建</span>
        </div>
      )}
      <div className="scroll todo-table" key={todoFilter}>
        {todoFilter !== "notes" &&
          todos.map((todo) => {
            const done = isDone(todo);
            const overdue = !done && todo.due_date && todo.due_date < t;
            const pr = PRIORITIES[todo.priority];
            return (
              <div
                key={todo.id}
                data-row-id={todo.id}
                className={"td-row" + (todo.id === todoId ? " active" : "") + (done ? " done" : "")}
                onClick={() => openTodo(todo.id)}
              >
                <button
                  className={"check" + (done ? " on" : "") + (flipping.has(todo.id) ? " pop" : "")}
                  onClick={(e) => {
                    e.stopPropagation();
                    void toggle(todo);
                  }}
                  title={done ? "标记为未完成  X" : "完成  X"}
                >
                  {done && <Check size={11} strokeWidth={3} />}
                </button>
                <span className="td-title">
                  <span className="t">{todo.title || "无标题"}</span>
                  {todo.note && <span className="td-note">{todo.note.split("\n")[0]}</span>}
                </span>
                <button
                  className={"td-due" + (overdue ? " overdue" : "")}
                  title="设截止日期  D"
                  onClick={(e) => {
                    e.stopPropagation();
                    if (!todo.done) dueMenu(todo, e.currentTarget);
                  }}
                >
                  {todo.done && todo.completed_at ? (
                    relativeTime(todo.completed_at)
                  ) : todo.due_date ? (
                    friendlyDate(todo.due_date)
                  ) : (
                    <span className="td-none">–</span>
                  )}
                </button>
                <button
                  className="td-pr"
                  style={{ color: pr?.color }}
                  title="切换优先级  P"
                  onClick={(e) => {
                    e.stopPropagation();
                    void repo.updateTodo(todo.id, { priority: (todo.priority + 1) % 4 }).then(bump);
                  }}
                >
                  {todo.priority > 0 ? (
                    <>
                      <Flag size={11} /> {pr?.label}
                    </>
                  ) : (
                    <span className="td-none">–</span>
                  )}
                </button>
                <span className="td-created">{relativeTime(todo.created_at)}</span>
              </div>
            );
          })}
        {todoFilter === "notes" && <NoteTasks tasks={tasks} />}
        {todoFilter !== "notes" && !todos.length && (
          <Empty
            title={todoFilter === "done" ? "没有已完成的待办" : todoFilter === "today" ? "今天没有待办" : "没有待办"}
          />
        )}
      </div>
      {menu.node}
    </main>
  );
}

function NoteTasks({ tasks }: { tasks: repo.OpenTask[] }) {
  const ui = useUI();
  if (!tasks.length) {
    return (
      <Empty title="笔记里没有未完成的待办" />
    );
  }
  const groups = new Map<string, repo.OpenTask[]>();
  for (const t of tasks) groups.set(t.noteId, [...(groups.get(t.noteId) ?? []), t]);
  return (
    <div className="note-tasks">
      {[...groups].map(([noteId, items]) => {
        const first = items[0]!;
        const label = first.journalDate ? `日记 · ${friendlyDate(first.journalDate)}` : first.noteTitle || "无标题";
        const open = () => {
          if (first.journalDate) ui.openJournal(first.journalDate);
          else {
            ui.showNotes({});
            ui.openNote(noteId);
          }
        };
        return (
          <div key={noteId}>
            <button className="list-section-label link" onClick={open}>
              <FileText size={12} /> {label}
            </button>
            {items.map((t, i) => (
              <button key={i} className="list-row todo-row" onClick={open}>
                <span className="check" />
                <div className="row-title">{t.text}</div>
              </button>
            ))}
          </div>
        );
      })}
    </div>
  );
}

/** The selected todo's details, in a drawer on the right. */
export function TodoDetail() {
  const todoId = useUI((s) => s.todoId);
  if (!todoId) return null;
  return <TodoDrawer id={todoId} />;
}

/**
 * The drawer itself stays mounted while switching todos, so it slides in only
 * when opened; the shown todo stays up until the next one has loaded.
 */
function TodoDrawer({ id }: { id: string }) {
  const loaded = useLoaded(id, async () => ({ id, todo: (await repo.getTodo(id)) ?? null }));
  return (
    <aside className="col todo-drawer">
      {loaded &&
        (loaded.value.todo ? (
          <TodoDoc key={loaded.key} id={loaded.value.id} initial={loaded.value.todo} />
        ) : (
          <Empty title="待办不存在" />
        ))}
    </aside>
  );
}

function TodoDoc({ id, initial }: { id: string; initial: repo.Todo }) {
  const { bump, openTodo } = useUI();
  const [todo, setTodo] = useState<repo.Todo>(initial);
  // Set once the user ticks the box here, so opening a done todo doesn't pop it.
  const [popped, setPopped] = useState(false);
  const t = today();

  // Follow done/undone from the list or an undo, keeping fields being edited.
  const rev = useUI((s) => s.rev);
  useEffect(() => {
    void repo.getTodo(id).then((v) => {
      if (v) setTodo((cur) => (cur ? { ...cur, done: v.done, completed_at: v.completed_at } : cur));
    });
  }, [id, rev]);

  const saver = useSaver<Partial<repo.Todo>>(async (patch) => {
    await repo.updateTodo(id, patch);
    bump();
  });


  // Field edits merge into one pending patch so quick typing saves once.
  const patch = (p: Partial<repo.Todo>, immediate = false) => {
    const next = { ...todo, ...p };
    setTodo(next);
    saver.schedule({ title: next.title, note: next.note, due_date: next.due_date, priority: next.priority });
    if (immediate) saver.flush();
  };

  const dueChips = [
    { label: "今天", value: t },
    { label: "明天", value: addDays(t, 1) },
    { label: "下周", value: addDays(t, 7) },
    { label: "无日期", value: null },
  ];

  return (
    <>
      <ColHeader>
        <span className="col-subtitle">创建于 {relativeTime(todo.created_at)}</span>
        <div className="spacer" />
        <button
          className="icon-btn sm"
          title="删除  ⌫"
          onClick={() => {
            saver.flush();
            void deleteTodoWithUndo(id);
          }}
        >
          <Trash2 size={14} />
        </button>
        <button className="icon-btn sm" title="关闭  esc" onClick={() => openTodo(null)}>
          <X size={14} />
        </button>
      </ColHeader>
      <div className="scroll">
        <div className="todo-form">
          <div className={"todo-head" + (todo.done ? " done" : "")}>
            <button
              className={"check lg" + (todo.done ? " on" : "") + (popped ? " pop" : "")}
              title={todo.done ? "标记为未完成  X" : "完成  X"}
              onClick={async () => {
                setPopped(true);
                await repo.setTodoDone(id, !todo.done);
                setTodo({ ...todo, done: todo.done ? 0 : 1 });
                bump();
              }}
            >
              {!!todo.done && <Check size={14} strokeWidth={3} />}
            </button>
            <AutoTextarea
              className="doc-title"
              placeholder="要做什么？"
              value={todo.title}
              autoFocus={!todo.title}
              onChange={(e) => patch({ title: e.target.value.replace(/\n/g, "") })}
              onKeyDown={(e) => {
                // ↵ or esc hands the keyboard back to the table.
                if ((e.key === "Enter" && !e.nativeEvent.isComposing) || e.key === "Escape") {
                  e.preventDefault();
                  e.currentTarget.blur();
                }
              }}
            />
          </div>

          <div className="form-grid">
            <label className="label">截止日期</label>
            <div className="chips">
              {dueChips.map((c) => (
                <button
                  key={c.label}
                  className={"chip-btn" + (todo.due_date === c.value ? " on" : "")}
                  onClick={() => patch({ due_date: c.value }, true)}
                >
                  {c.label}
                </button>
              ))}
              <DateInput
                style={{ width: 160, height: 28 }}
                value={todo.due_date ?? ""}
                onChange={(v) => patch({ due_date: v || null }, true)}
                clearable
                placeholder="其他日期"
              />
            </div>

            <label className="label">优先级</label>
            <div className="chips">
              {PRIORITIES.map((p) => (
                <button
                  key={p.value}
                  className={"chip-btn" + (todo.priority === p.value ? " on" : "")}
                  onClick={() => patch({ priority: p.value }, true)}
                >
                  {p.value > 0 && <Flag size={12} style={{ color: p.color }} />}
                  {p.label}
                </button>
              ))}
            </div>

            <label className="label">备注</label>
            <textarea
              className="field"
              placeholder="补充说明"
              value={todo.note}
              onChange={(e) => patch({ note: e.target.value })}
              onKeyDown={(e) => e.key === "Escape" && e.currentTarget.blur()}
            />
          </div>
        </div>
      </div>
    </>
  );
}
