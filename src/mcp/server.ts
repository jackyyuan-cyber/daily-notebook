// The Model Context Protocol server: AI models and agents (Claude, Cursor…)
// query and change the notebook through the tools in tools.ts.
//
// It runs in the app's page, next to the screens, so writes go through the
// same code and the lists, open editors and sync notice them at once. Go
// (mcp.go) carries the messages: the client starts `<app> mcp`, which
// relays its stdin and stdout to a socket the running app listens on, and
// the app hands each line here (window.__dnMcp). Every message is one line
// of JSON-RPC 2.0, as on MCP's stdio transport; the server keeps no state
// between them, so a relay that reconnects after the app restarts just goes
// on.
import { FLUSH_EVENT, useSync } from "../sync/service";
import { useUI } from "../store/ui";
import { toast } from "../components/Toast";
import { TOOLS, ToolError, type Effects } from "./tools";

/** Newest first; a client asking for another gets the newest. */
const PROTOCOLS = ["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"];

const INSTRUCTIONS = `Daily Notebook 是一个本地优先的个人笔记应用，包含：笔记（多层文件夹、#标签、置顶、回收站）、日记（一天一篇）、待办、记账（收支流水、两级分类、月度统计）和事项预算（旅行等：计划、AA 分摊、结算）。

约定：
- 金额用十进制数字，单位为元（事项里的外币按其币种）；日期为 YYYY-MM-DD，月份为 YYYY-MM，均为本地时间。不确定今天是哪天时先调用 get_overview。
- 笔记和日记的正文读写都用 Markdown；#标签 写在正文里即可。替换正文前先读取原文，追加内容用 append_markdown 或 write_journal。
- 记账的分类可以填 key 或中文名（如「午餐」「餐饮」「工资」），不确定时用 list_categories。事项里的支出用 save_trip_expense。
- 删除笔记只是移到回收站，可以恢复；其他删除在应用里可见。
- 你做的修改会立即出现在用户的应用里，并随同步上传。`;

type Id = string | number | null;
interface Request {
  jsonrpc?: string;
  id?: Id;
  method?: string;
  params?: Record<string, unknown>;
}

const reply = (id: Id, result: unknown) => ({ jsonrpc: "2.0", id, result });
const fail = (id: Id, code: number, message: string) => ({ jsonrpc: "2.0", id, error: { code, message } });

/** Handles one line from the client; returns the line to send back, "" for none. */
export async function handleLine(line: string): Promise<string> {
  let msg: unknown;
  try {
    msg = JSON.parse(line);
  } catch {
    return JSON.stringify(fail(null, -32700, "Parse error"));
  }
  if (Array.isArray(msg)) {
    const out = (await Promise.all(msg.map((m) => handle(m as Request)))).filter((r) => r !== null);
    return out.length ? JSON.stringify(out) : "";
  }
  const out = await handle(msg as Request);
  return out === null ? "" : JSON.stringify(out);
}

async function handle(req: Request): Promise<object | null> {
  if (!req || typeof req !== "object" || typeof req.method !== "string") {
    // A response to something we asked (we never do), or garbage.
    return req && "id" in req && !("result" in req || "error" in req) ? fail(req.id ?? null, -32600, "Invalid Request") : null;
  }
  const isNotification = !("id" in req);
  const id = req.id ?? null;
  try {
    const result = await dispatch(req.method, req.params ?? {});
    return isNotification ? null : reply(id, result);
  } catch (e) {
    if (isNotification) return null;
    if (e instanceof RpcError) return fail(id, e.code, e.message);
    return fail(id, -32603, e instanceof Error ? e.message : String(e));
  }
}

class RpcError extends Error {
  constructor(
    readonly code: number,
    message: string,
  ) {
    super(message);
  }
}

async function dispatch(method: string, params: Record<string, unknown>): Promise<unknown> {
  switch (method) {
    case "initialize": {
      const asked = typeof params.protocolVersion === "string" ? params.protocolVersion : "";
      return {
        protocolVersion: PROTOCOLS.includes(asked) ? asked : PROTOCOLS[0],
        capabilities: { tools: { listChanged: false } },
        serverInfo: { name: "daily-notebook", title: "Daily Notebook", version: "1.0.0" },
        instructions: INSTRUCTIONS,
      };
    }
    case "ping":
      return {};
    case "notifications/initialized":
    case "notifications/cancelled":
    case "notifications/roots/list_changed":
      return {};
    case "tools/list":
      return {
        tools: TOOLS.map(({ name, title, description, inputSchema, annotations }) => ({
          name,
          title,
          description,
          inputSchema,
          annotations: { title, ...annotations },
        })),
      };
    case "tools/call":
      return callTool(String(params.name ?? ""), (params.arguments as Record<string, unknown>) ?? {});
    default:
      throw new RpcError(-32601, `Method not found: ${method}`);
  }
}

/** Writes run one at a time, so two agents never interleave inside one change. */
let writing: Promise<unknown> = Promise.resolve();

async function callTool(name: string, args: Record<string, unknown>) {
  const tool = TOOLS.find((t) => t.name === name);
  if (!tool) throw new RpcError(-32602, `Unknown tool: ${name}`);
  if (typeof args !== "object" || args === null || Array.isArray(args)) throw new RpcError(-32602, "arguments must be an object");
  const run = async () => {
    const fx: Effects = { notes: new Set(), said: [] };
    if (!tool.annotations.readOnlyHint) await flushEditors();
    try {
      const result = await tool.run(args, fx);
      return { content: [{ type: "text", text: JSON.stringify(result, null, 2) }] };
    } catch (e) {
      if (e instanceof ToolError) return { content: [{ type: "text", text: e.message }], isError: true };
      return { content: [{ type: "text", text: `出错了：${e instanceof Error ? e.message : String(e)}` }], isError: true };
    } finally {
      if (fx.notes.size || fx.said.length) announce(fx);
    }
  };
  if (tool.annotations.readOnlyHint) return run();
  const next = writing.then(run, run);
  writing = next.catch(() => undefined);
  return next;
}

/**
 * Has open editors save what was just typed, so a change written now is not
 * overwritten by their next save (they reload once it is in; see announce).
 */
async function flushEditors() {
  window.dispatchEvent(new Event(FLUSH_EVENT));
  await new Promise((r) => setTimeout(r, 60));
}

/** Refreshes the screens, reloads open editors, starts a sync, says what changed. */
function announce(fx: Effects) {
  if (fx.notes.size) {
    const versions = { ...useSync.getState().versions };
    for (const id of fx.notes) versions[id] = (versions[id] ?? 0) + 1;
    useSync.setState({ versions });
  }
  useUI.getState().bump(); // lists refresh, and the bump schedules a sync
  if (fx.said.length) toast(`AI 助手${fx.said[fx.said.length - 1]}`);
}
