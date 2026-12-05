// Objects uploaded by the iOS engine, read by the Mac app's engine: every one
// is pulled, a second run finds nothing to do (the rows compare equal), and
// uploading them again from here gives the same bytes.
import { runSync } from "../../../src/sync/engine";
import { device, MemoryRemote } from "./common";

const bodies = (await Bun.file(process.argv[2]!).json()) as Record<string, string>;
const remote = new MemoryRemote();
for (const [k, v] of Object.entries(bodies)) await remote.put(k, v);
const d = await device();
const n = Object.keys(bodies).length;
const r1 = await runSync(d, remote, { remoteId: "ios" });
if (r1.pulled !== n || r1.pushed !== 0) throw new Error(`first run: ${JSON.stringify({ ...r1, changed: undefined })}, expected ${n} pulled`);
const r2 = await runSync(d, remote, { remoteId: "ios" });
if (r2.pulled || r2.pushed || r2.deleted || r2.conflicts) throw new Error(`second run not idle: ${JSON.stringify(r2)}`);
const fresh = new MemoryRemote();
const r3 = await runSync(d, fresh, { remoteId: "elsewhere" });
if (r3.pushed !== n) throw new Error(`re-upload pushed ${r3.pushed}, expected ${n}`);
let bad = 0;
for (const [k, v] of Object.entries(bodies)) {
  const again = fresh.objects.get(k)?.body;
  if (again !== v) {
    bad++;
    console.log(`DIFF ${k}\n  ios: ${v.slice(0, 300)}\n  mac: ${again?.slice(0, 300)}`);
  }
}
if (bad) throw new Error(`${bad} objects differ`);
console.log(`ok: ${n} objects pulled, idle on the second run, re-uploaded byte for byte`);
