import { Columns2, Maximize2, PanelLeft, Search } from "lucide-react";
import { useUI } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { EMPTY_TREE, pathLabel } from "../lib/folderTree";
import { monthLabel } from "../lib/date";
import { envLabel, useEnv } from "../lib/env";

const SECTION_LABEL = { journal: "日记", notes: "笔记", todos: "待办", ledger: "记账", trash: "回收站" };
const TODO_LABEL = { today: "今天", upcoming: "计划", all: "全部", done: "已完成", notes: "笔记中" };

/** Where you are: the module, then its folder, filter or month. */
export function useCrumbs(): string[] {
  const ui = useUI();
  const folders = useAsync(repo.listFolders, [], EMPTY_TREE);
  const crumbs: string[] = [SECTION_LABEL[ui.section]];
  if (ui.section === "notes") {
    const f = ui.folderId ? folders.byId.get(ui.folderId) : undefined;
    crumbs.push(ui.tag ? `#${ui.tag}` : f ? pathLabel(f) : "全部笔记");
  }
  if (ui.section === "todos") crumbs.push(TODO_LABEL[ui.todoFilter]);
  if (ui.section === "ledger") crumbs.push(monthLabel(ui.ledgerMonth));
  return crumbs;
}

/**
 * The 36px window strip: clears the traffic lights, says where you are, and
 * holds the command bar. Empty stretches drag the window.
 */
export function TitleBar() {
  const ui = useUI();
  const doc = ui.section === "notes" || ui.section === "journal";
  const env = useEnv((s) => s.env);
  const label = envLabel(env);
  const crumbs = useCrumbs();

  return (
    <header className="titlebar">
      <button className="icon-btn sm" title="显示/隐藏列表  ⌘\" onClick={ui.togglePanel}>
        <PanelLeft size={15} />
      </button>
      <div className="crumbs">
        {crumbs.map((c, i) => (
          <span key={i} className={i === crumbs.length - 1 ? "last" : ""}>
            {c}
          </span>
        ))}
      </div>
      {label && (
        <span className={"env-chip " + env!.kind} title={`数据目录：${env!.dataDir}`}>
          {label}
        </span>
      )}
      <div className="spacer" />
      <button className="cmd-trigger" onClick={() => ui.setSearchOpen(true)}>
        <Search size={13} />
        <span>搜索或输入 &gt; 执行命令</span>
        <kbd>⌘K</kbd>
      </button>
      <div className="spacer" />
      {doc && (
        <>
          <button
            className={"icon-btn sm" + (ui.split ? " on" : "")}
            title="分屏  ⌥⌘\（列表里 ⌥ 点击在右侧打开）"
            onClick={() => (ui.split ? ui.openSplit(null) : ui.setSearchOpen(true, "", "split"))}
          >
            <Columns2 size={15} />
          </button>
          <button className="icon-btn sm" title="专注模式  ⌘." onClick={() => ui.setFocus(true)}>
            <Maximize2 size={14} />
          </button>
        </>
      )}
    </header>
  );
}
