import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The editor page (editor/): the one web page left, shown in each editor pane
// of the native window. Built into dist/, which mygo build embeds.
const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  root: here("./editor"),
  // pdf.js's character maps, served at /pdfjs-cmaps/.
  publicDir: here("./public"),
  plugins: [react()],
  build: {
    outDir: here("./dist"),
    emptyOutDir: true,
  },
  server: {
    // The app loads this address during `mygo dev` (devUrl in mygo.config.ts).
    port: 5173,
    strictPort: true,
    // The development app and the packaged builds are not the page's.
    watch: { ignored: ["**/.mygo/**", "**/build/**"] },
  },
});
