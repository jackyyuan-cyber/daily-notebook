// What the page shows, as Go tells it (EditorDoc in gui/docarea.go), and a
// revision the page's queries re-run on: after its own writes, and when it
// comes back into view (what it shows may have changed in the window).
import { create } from "zustand";
import type { EditorDoc } from "../mygo";

/** "main" (the active tab) or "split" (the document to its right). */
export const PANE: "main" | "split" = new URLSearchParams(location.search).get("pane") === "split" ? "split" : "main";

interface PageState {
  /** What this pane shows; null until Go said. */
  show: EditorDoc | null;
  rev: number;
  bump(): void;
}

export const useUI = create<PageState>((set) => ({
  show: null,
  rev: 0,
  bump: () => set((s) => ({ rev: s.rev + 1 })),
}));
