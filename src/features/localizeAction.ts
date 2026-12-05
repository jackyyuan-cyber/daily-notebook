// 下载外链资源: the "⋯" menu item shared by notes and journal entries, and
// the messages for it and for the automatic download after a paste.
import type { Editor } from "@tiptap/core";
import { CloudDownload } from "lucide-react";
import { localizeResources, webResources, type WebResource } from "../lib/localize";
import { useSync } from "../sync/service";
import { toast } from "../components/Toast";

/** The menu item, or nothing when the document has no web images or videos. */
export function localizeMenuItems(editor: Editor | null | undefined) {
  if (!editor || editor.isDestroyed) return [];
  const n = webResources(editor.state.doc).length;
  if (!n) return [];
  return [{ label: `下载外链资源（${n}）`, icon: CloudDownload, onClick: () => void localizeWithToast(editor) }];
}

const hostOf = (url: string) => {
  try {
    return new URL(url).hostname;
  } catch {
    return url;
  }
};

/**
 * Downloads the web resources (or `only` these) and says how it went. The
 * automatic run after a paste shows no progress, only the outcome.
 */
export async function localizeWithToast(editor: Editor, opts: { only?: WebResource[]; auto?: boolean } = {}) {
  const hasVideo = (opts.only ?? webResources(editor.state.doc)).some((r) => r.kind === "video");
  const r = await localizeResources(editor, {
    only: opts.only,
    onProgress: (done, total) => {
      // A paste of a few images is over in a moment; a video may take a while.
      if (done < total && (!opts.auto || hasVideo)) toast(`正在下载外链资源 ${done + 1} / ${total}…`);
    },
  });
  if (!r.kept && !r.failed.length) {
    if (r.busy && !opts.auto) toast("这篇的外链资源正在下载");
    return;
  }
  const synced = !!useSync.getState().settings?.provider;
  const where = synced ? "，同步时一并上传到 COS" : "（开启同步后会上传到 COS）";
  if (!r.failed.length) {
    toast(`已${opts.auto ? "自动" : ""}把 ${r.kept} 个外链资源保存进笔记${where}`);
    return;
  }
  const first = r.failed[0]!;
  toast(
    `${r.kept ? `已保存 ${r.kept} 个，` : ""}${r.failed.length} 个外链资源下载失败（${hostOf(first.url)}：${first.error}），仍保留为外链，可稍后在「⋯ → 下载外链资源」重试`,
    { tone: "error" },
  );
}
