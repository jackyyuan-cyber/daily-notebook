// The editor page: one document, in one editor pane of the native window
// (?pane=main or ?pane=split). See docs/native-gui.md, "The editor page".
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { isMyGo } from "mygo-runtime";
import { installMermaid } from "./lib/mermaid";
import "./styles/theme.css";
import "./styles/app.css";
import "./styles/page.css";
import "./styles/editor.css";
import "./styles/journal.css";

// The native editor asks the page for the pictures of Mermaid diagrams.
installMermaid();

async function start() {
  // The quick capture panel (/?quick) is not a document pane: it is native
  // now, and the page has nothing to show there.
  if (new URLSearchParams(location.search).has("quick")) return;
  // `bun run dev:web` in a plain browser has no Go: a stand-in answers.
  if (!isMyGo() && import.meta.env.DEV) (await import("./dev/fake")).install();
  const [{ App }, { connect }] = await Promise.all([import("./App"), import("./bridge")]);
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
  await connect();
}

void start();
