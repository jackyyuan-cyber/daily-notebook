// Code blocks: lowlight highlighting plus a copy button in the corner.
// A plain DOM node view, not React: code blocks are typed in constantly.
import CodeBlockLowlight from "@tiptap/extension-code-block-lowlight";
import type { Node as PMNode } from "@tiptap/pm/model";
import { copyText } from "../../lib/clipboard";
import { toast } from "../Toast";

const svg = (body: string) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
// lucide "copy" and "check"
const COPY_ICON = svg(
  '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
);
const CHECK_ICON = svg('<path d="M20 6 9 17l-5-5"/>');

export const CodeBlock = CodeBlockLowlight.extend({
  addNodeView() {
    return ({ node }) => {
      let current: PMNode = node;
      const prefix = this.options.languageClassPrefix ?? "language-";

      const dom = document.createElement("div");
      dom.className = "code-block";

      const pre = document.createElement("pre");
      const code = document.createElement("code");
      const setLanguage = (lang: unknown) => {
        code.className = typeof lang === "string" && lang ? prefix + lang : "";
      };
      setLanguage(node.attrs.language);
      pre.append(code);

      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "code-copy";
      btn.contentEditable = "false";
      btn.title = "复制代码";
      btn.setAttribute("aria-label", "复制代码");
      btn.innerHTML = COPY_ICON;

      let reset: ReturnType<typeof setTimeout> | undefined;
      // Keep the caret where it is: the click should not move the selection.
      btn.addEventListener("mousedown", (e) => e.preventDefault());
      btn.addEventListener("click", async (e) => {
        e.preventDefault();
        try {
          await copyText(current.textContent);
        } catch {
          toast("复制失败");
          return;
        }
        btn.innerHTML = CHECK_ICON;
        btn.classList.add("copied");
        btn.title = "已复制";
        clearTimeout(reset);
        reset = setTimeout(() => {
          btn.innerHTML = COPY_ICON;
          btn.classList.remove("copied");
          btn.title = "复制代码";
        }, 1500);
      });

      dom.append(pre, btn);

      return {
        dom,
        contentDOM: code,
        update(next) {
          if (next.type !== current.type) return false;
          current = next;
          setLanguage(next.attrs.language);
          return true;
        },
        stopEvent: (event) => btn.contains(event.target as Node),
        ignoreMutation: (m) => m.type !== "selection" && !code.contains(m.target),
        destroy: () => clearTimeout(reset),
      };
    };
  },
});
