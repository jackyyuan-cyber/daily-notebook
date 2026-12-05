import { expect, test } from "bun:test";
import { keysLabel } from "./quickShortcut";

test("keysLabel writes keys as macOS does", () => {
  expect(keysLabel("Alt+Space")).toBe("⌥Space");
  expect(keysLabel("Shift+Alt+Space")).toBe("⌥⇧Space");
  expect(keysLabel("Ctrl+Alt+Cmd+J")).toBe("⌃⌥⌘J");
  expect(keysLabel("CmdOrCtrl+Shift+k")).toBe("⇧⌘K");
  expect(keysLabel("")).toBe("关闭");
});
