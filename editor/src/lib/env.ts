// Whether the page runs in the app, with Go behind it: false in a plain
// browser, and with the stand-in runtime of `bun run dev:web` (dev/fake.ts).
import { isMyGo } from "mygo-runtime";

export const inApp = () => isMyGo() && !(globalThis as { __dnFake?: boolean }).__dnFake;
