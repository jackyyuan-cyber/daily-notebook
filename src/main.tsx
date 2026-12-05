import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles/theme.css";
import "./styles/app.css";
import "./styles/layout.css";
import "./styles/controls.css";
import "./styles/editor.css";
import "./styles/journal.css";
import "./styles/todos.css";
import "./styles/ledger.css";
import "./styles/settings.css";
import "./styles/shell.css";
import "./styles/quicktx.css";
import "./styles/todos-table.css";
import "./styles/ledger-stats.css";
import "./styles/mac.css";
import { applyAccent, savedAccent } from "./lib/accent";

applyAccent(savedAccent());

// The quick capture panel (⌥Space) is its own small window, /?quick: it loads
// the capture box alone, not the whole app.
const quick = new URLSearchParams(location.search).has("quick");

// MCP requests from AI clients arrive here, one JSON-RPC line at a time,
// sent by Go (mcp.go) to whichever page is open: the main window, or the
// hidden quick capture panel when the main window is closed.
declare global {
  interface Window {
    __dnMcp?: (line: string) => Promise<string>;
  }
}
window.__dnMcp = (line) => import("./mcp/server").then((m) => m.handleLine(line));

const root = createRoot(document.getElementById("root")!);
if (quick) {
  void import("./features/journal/QuickCapture").then(({ QuickCapture }) =>
    root.render(
      <StrictMode>
        <QuickCapture />
      </StrictMode>,
    ),
  );
} else {
  void import("./App").then(({ App }) =>
    root.render(
      <StrictMode>
        <App />
      </StrictMode>,
    ),
  );
}
