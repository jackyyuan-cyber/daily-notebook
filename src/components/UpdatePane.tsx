// Settings → 版本与更新: the running version, the newer one with its notes,
// the download and the restart.
import { CircleCheck, Download, LoaderCircle, RefreshCw, RotateCw, ShieldCheck } from "lucide-react";
import { isMyGo } from "mygo-runtime";
import { relativeTime } from "../lib/date";
import { checkForUpdates, formatBytes, installUpdate, restartToUpdate, setAutoCheck, useUpdates } from "../lib/updates";
import { SettingRow, Switch } from "./common";

export function UpdatePane() {
  const { state: s, error } = useUpdates();

  if (!isMyGo()) {
    return (
      <div className="modal-body">
        <p className="hint">软件更新仅在桌面应用中可用</p>
      </div>
    );
  }
  if (!s) return <div className="modal-body" />;

  const checking = s.status === "checking";
  const hasNew = s.status === "available" || s.status === "downloading" || s.status === "ready" || (s.status === "error" && !!s.version);
  const pct = s.total > 0 ? Math.min(100, (s.downloaded / s.total) * 100) : 0;

  return (
    <div className="modal-body">
      <div className="sync-card">
        <div className="sync-card-row">
          <span className="k">当前版本</span>
          <span className="v mono-num">{s.current}</span>
        </div>
        <div className="sync-card-row">
          <span className="k">上次检查</span>
          <span className="v">
            {checking ? "检查中…" : s.checkedAt ? relativeTime(Date.parse(s.checkedAt)) : "尚未检查"}
          </span>
        </div>
      </div>

      {!s.enabled && <p className="hint">{s.reason}</p>}

      {s.enabled && s.status === "latest" && (
        <div className="notice ok">
          <CircleCheck size={14} />
          <span>已是最新版本</span>
        </div>
      )}

      {hasNew && (
        <div className="update-card">
          <div className="update-card-head">
            <b>新版本 {s.version}</b>
            {s.date && <span>{new Date(s.date).toLocaleDateString("zh-CN")}</span>}
          </div>
          {s.notes && <ReleaseNotes text={s.notes} />}
          {s.status === "downloading" && (
            <div className="update-progress">
              <span className="video-progress">
                <i style={{ width: `${pct}%` }} />
              </span>
              <span className="update-progress-text">
                {s.total ? `${formatBytes(s.downloaded)} / ${formatBytes(s.total)}` : "正在连接…"}
              </span>
            </div>
          )}
          {s.status === "ready" && (
            <div className="notice ok">
              <ShieldCheck size={14} />
              <span>已下载并通过签名校验。重启后生效，也会在下次退出时自动安装</span>
            </div>
          )}
        </div>
      )}

      {(error || (s.status === "error" && s.error)) && <div className="form-error">{error || s.error}</div>}

      {s.enabled && (
        <SettingRow label="自动检查更新" hint="启动后和每 6 小时检查一次，不会自动下载">
          <Switch label="自动检查更新" checked={s.autoCheck} onChange={(v) => void setAutoCheck(v)} />
        </SettingRow>
      )}

      <p className="hint">更新包从同步存储桶的 releases/ 读取，安装前校验签名</p>

      <div className="modal-actions">
        {s.enabled && s.status !== "ready" && s.status !== "downloading" && (
          <button className={"btn" + (hasNew ? "" : " primary")} disabled={checking} onClick={() => void checkForUpdates()}>
            <RefreshCw size={14} className={checking ? "spin" : ""} />
            检查更新
          </button>
        )}
        {(s.status === "available" || (s.status === "error" && s.version)) && (
          <button className="btn primary" onClick={() => void installUpdate()}>
            <Download size={14} /> 下载并安装
          </button>
        )}
        {s.status === "downloading" && (
          <button className="btn primary" disabled>
            <LoaderCircle size={14} className="spin" /> 正在下载…
          </button>
        )}
        {s.status === "ready" && (
          <button className="btn primary" onClick={() => void restartToUpdate()}>
            <RotateCw size={14} /> 立即重启
          </button>
        )}
      </div>
    </div>
  );
}

/** The release notes are the version's CHANGELOG.md section: a light Markdown subset. */
function ReleaseNotes({ text }: { text: string }) {
  const blocks: { list: boolean; lines: string[] }[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trimEnd();
    if (!line.trim()) continue;
    const item = /^\s*[-*]\s+(.*)$/.exec(line);
    const last = blocks[blocks.length - 1];
    if (item) {
      if (last?.list) last.lines.push(item[1]!);
      else blocks.push({ list: true, lines: [item[1]!] });
    } else {
      blocks.push({ list: false, lines: [line.replace(/^#+\s*/, "")] });
    }
  }
  const inline = (s: string) => s.replace(/\*\*(.+?)\*\*/g, "$1").replace(/`(.+?)`/g, "$1");
  return (
    <div className="update-notes">
      {blocks.map((b, i) =>
        b.list ? (
          <ul key={i}>
            {b.lines.map((l, j) => (
              <li key={j}>{inline(l)}</li>
            ))}
          </ul>
        ) : (
          <p key={i}>{inline(b.lines[0]!)}</p>
        ),
      )}
    </div>
  );
}
