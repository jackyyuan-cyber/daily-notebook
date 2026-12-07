import { useUI, PANE } from "./store/ui";
import { Page } from "./Page";
import { Toaster } from "./components/Toast";
import { MarkdownChoice } from "./components/editor/mdChoice";

const MAC = new Set(["mac", "mail", "glass"]);

/**
 * The page's root: classed as the old app's root was (.app, .mac, .mail,
 * .glass, .focus), so the stylesheets carried over apply unchanged.
 */
export function App() {
  const show = useUI((s) => s.show);
  const layout = show?.layout ?? "console";
  const cls =
    "app" +
    (MAC.has(layout) ? " mac" : "") +
    (layout === "mail" || layout === "glass" ? " " + layout : "") +
    (show?.focus ? " focus" : "") +
    (PANE === "split" ? " split" : "");
  return (
    <div className={cls}>
      <Page />
      <MarkdownChoice />
      <Toaster />
    </div>
  );
}
