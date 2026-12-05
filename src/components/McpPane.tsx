// Settings → AI 接入: lets AI models and agents use the notebook over MCP
// (mcp.go, src/mcp), with what to paste into each client to connect.
import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { isMyGo } from "mygo-runtime";
import { MCP, type MCPStatus } from "../mygo";
import { copyText } from "../lib/clipboard";
import { SettingRow, Switch } from "./common";

/** A shell word, quoted when it needs to be (paths have spaces). */
const sh = (s: string) => (/^[\w@%+=:,./-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);

export interface Client {
  id: string;
  label: string;
  /** Where the text goes. */
  how: string;
  text: string;
  /** For a client set up in a form instead: where the form is, and what goes in each field. */
  form?: { how: string; fields: [label: string, value: string][] };
  hint: string;
}

/** What each AI client needs to connect, for the binary and profile this app runs as. */
export function clients(s: MCPStatus): Client[] {
  const env = Object.entries(s.env ?? {});
  const run = [sh(s.command), ...s.args.map(sh)];
  const claudeCode = [
    "claude mcp add --scope user",
    ...env.map(([k, v]) => `-e ${k}=${sh(v)}`),
    s.name,
    "--",
    ...run,
  ].join(" ");
  const codex = ["codex mcp add", ...env.map(([k, v]) => `--env ${k}=${sh(v)}`), s.name, "--", ...run].join(" ");
  // Laid out by hand, short lists on one line, so it stays a few lines tall.
  const q = (v: string) => JSON.stringify(v);
  const fields = [
    `"command": ${q(s.command)}`,
    `"args": [${s.args.map(q).join(", ")}]`,
    ...(env.length ? [`"env": { ${env.map(([k, v]) => `${q(k)}: ${q(v)}`).join(", ")} }`] : []),
  ];
  const json = [
    "{",
    '  "mcpServers": {',
    `    ${q(s.name)}: {`,
    fields.map((f) => `      ${f}`).join(",\n"),
    "    }",
    "  }",
    "}",
  ].join("\n");
  return [
    {
      id: "claude-code",
      label: "Claude Code",
      how: "在终端运行",
      text: claudeCode,
      hint: "对所有项目生效，在 Claude Code 里输入 /mcp 查看连接状态",
    },
    {
      id: "codex",
      label: "Codex",
      how: "命令行：在终端运行",
      text: codex,
      form: {
        how: "桌面应用：设置 → MCP servers → Add server，选 STDIO，逐项填入",
        fields: [
          ["名称", s.name],
          ["命令", s.command],
          ["参数", s.args.join(" ")],
          ...env.map(([k, v]): [string, string] => ["环境变量", `${k}=${v}`]),
        ],
      },
      hint: "命令行、IDE 插件和桌面应用共用 ~/.codex/config.toml，加一次即可。桌面应用里保存后点 Restart",
    },
    {
      id: "json",
      label: "Claude Desktop、Cursor",
      how: "加到 MCP 配置文件里",
      text: json,
      hint: "Claude Desktop：设置 → 开发者 → 编辑配置；Cursor：~/.cursor/mcp.json。改完重启客户端",
    },
  ];
}

/** The text with a line-break chance after each slash, so paths wrap between folders. */
function breakable(text: string) {
  const parts = text.split("/");
  return parts.flatMap((part, i) => (i < parts.length - 1 ? [part + "/", <wbr key={i} />] : [part]));
}

function CopyButton({ text, label = true }: { text: string; label?: boolean }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      className="btn ghost sm"
      title={label ? undefined : copied ? "已复制" : "复制"}
      onClick={async () => {
        await copyText(text);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? <Check size={13} /> : <Copy size={13} />}
      {label && (copied ? "已复制" : "复制")}
    </button>
  );
}

function Snippet({ label, text }: { label: string; text: string }) {
  return (
    <div className="mcp-snippet">
      <div className="mcp-snippet-head">
        <span>{label}</span>
        <CopyButton text={text} />
      </div>
      <pre>{breakable(text)}</pre>
    </div>
  );
}

/** A form's fields, each value with its own copy button, to paste one by one. */
function Fields({ label, fields }: { label: string; fields: [string, string][] }) {
  return (
    <div className="mcp-snippet">
      <div className="mcp-snippet-head">
        <span>{label}</span>
      </div>
      <div className="mcp-fields">
        {fields.map(([name, value], i) => (
          <div key={i} className="mcp-field">
            <span className="mcp-field-name">{name}</span>
            <code>{breakable(value)}</code>
            <CopyButton text={value} label={false} />
          </div>
        ))}
      </div>
    </div>
  );
}

export function McpPane() {
  const [s, setS] = useState<MCPStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [clientId, setClientId] = useState("claude-code");

  useEffect(() => {
    if (!isMyGo()) return;
    let live = true;
    const load = () => void MCP.status().then((v) => live && setS(v));
    load();
    const t = setInterval(load, 3000); // the connection count
    return () => {
      live = false;
      clearInterval(t);
    };
  }, []);

  if (!isMyGo()) {
    return (
      <div className="modal-body">
        <p className="hint">AI 接入仅在桌面应用中可用</p>
      </div>
    );
  }
  if (!s) return <div className="modal-body" />;

  const set = async (on: boolean) => {
    setBusy(true);
    setError(null);
    try {
      await MCP.setEnabled(on);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setS(await MCP.status());
      setBusy(false);
    }
  };

  // The switch says on or off; the note only adds what it can't.
  const state = !s.enabled
    ? null
    : s.listening
      ? s.clients
        ? `${s.clients} 个客户端已连接`
        : "等待客户端连接"
      : `没有启动${s.error ? `：${s.error}` : ""}`;
  const all = clients(s);
  const client = all.find((c) => c.id === clientId) ?? all[0]!;

  return (
    <div className="modal-body">
      <SettingRow
        label="允许 AI 通过 MCP 访问"
        hint={
          state && (
            <>
              {s.listening && <span className="mcp-dot" />}
              {state}
            </>
          )
        }
      >
        <Switch label="允许 AI 通过 MCP 访问" checked={s.enabled} disabled={busy} onChange={(v) => void set(v)} />
      </SettingRow>
      {error && <div className="form-error">{error}</div>}

      <p className="hint">
        接入的 AI 可以查询和修改笔记、日记、待办、账目和事项，删除的笔记进回收站。只在本机连接，数据不经过服务器
      </p>

      <div className="mcp-clients">
        <div className="settings-group">连接方式</div>
        <div className="seg" role="tablist">
          {all.map((c) => (
            <button
              key={c.id}
              role="tab"
              aria-selected={c.id === client.id}
              className={c.id === client.id ? "on" : ""}
              onClick={() => setClientId(c.id)}
            >
              {c.label}
            </button>
          ))}
        </div>
      </div>
      <Snippet key={client.id} label={client.how} text={client.text} />
      {client.form && <Fields key={`${client.id}-form`} label={client.form.how} fields={client.form.fields} />}
      <p className="hint">{client.hint}</p>
    </div>
  );
}
