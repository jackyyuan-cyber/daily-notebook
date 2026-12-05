// Rows of every table, with awkward values, uploaded by the Mac app's engine.
import { runSync } from "../../../src/sync/engine";
import { device, MemoryRemote } from "./common";

const a = await device();
const texts = [
  'He said "hi" \\ back',
  "line1\nline2\ttab\r\nend",
  "ctl:\u0001\u0008\u000b\u000c\u001f\u007f  ",
  "😀👨‍👩‍👧 日本語 </script> a/b <&>",
  "",
  JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: '引号 " 和 \\ 反斜杠' }] }] }),
];
const reals = [0.048, 7.25, 1e-7, 0.000001, 123456789.125, 1e21, 1.5e300, 0.1 + 0.2, 5e-324, -3.5, 1764900000000.5, 1764900000000, 0, 1, 2 ** 53];
let t = 1764900000000;
for (const [i, s] of texts.entries()) {
  await a.execute(
    `INSERT INTO notes(id, kind, title, content, plain, tags, open_tasks, folder_id, journal_date, pinned, thumb, image_count, created_at, updated_at, deleted_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
    [`n${i}`, i === 1 ? "journal" : "note", s.slice(0, 20), s, s, i % 2 ? "旅行 work" : "", "[]", i === 0 ? "f1" : null, i === 1 ? "2026-12-04" : null, i % 2, i === 3 ? "att:img1" : null, i === 3 ? 1 : 0, t + i, t + i * 1000, i === 4 ? t + 5 : null],
  );
}
// A note written before thumb / image_count existed keeps the column defaults.
await a.execute(`INSERT INTO notes(id, created_at, updated_at) VALUES ('n-min', 1, 1)`);
for (const [i, r] of reals.entries()) {
  await a.execute(`INSERT INTO folders(id, name, parent_id, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, [`f${i}`, `文件夹 ${i}`, i ? "f0" : null, r, t, t + i]);
  await a.execute(`INSERT INTO todos(id, title, note, done, due_date, priority, completed_at, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, [
    `t${i}`, texts[i % texts.length], "", i % 2, i % 3 ? "2026-12-08" : null, i % 4, i % 2 ? t : null, r, t, t + i,
  ]);
  await a.execute(`INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, [
    `tr${i}`, "东京", "2026-12-19", null, 2000000, "JPY", r, '[{"id":"m1","name":"小王"}]', "", 0, t, t,
  ]);
  await a.execute(`INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, end_date, note, cur, rate, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, [
    `sub${i}`, "iCloud+", 2100, "cloud", "month", 1, "2026-11-01", "2026-11-01", null, "", i % 2 ? "USD" : "", r, t, t,
  ]);
}
await a.execute(`INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at) VALUES ('p1', 'tr0', '酒店', 'housing', 'JPY', 6000000, 1.5, ?, ?)`, [t, t]);
await a.execute(`INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at) VALUES ('s1', 'tr0', 'me', 'm1', 500, '2026-12-27', ?, ?)`, [t, t]);
await a.execute(
  `INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split, sub_id, created_at, updated_at)
   VALUES ('x1', 'expense', 144000, 'housing', '午饭 和阿哲', '2026-12-20', 'tr0', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', null, ?, ?)`,
  [t, t],
);
await a.execute(`INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at, deleted_at) VALUES ('x2', 'income', -5, 'salary', '2026-12-01', ?, ?, ?)`, [t, t, t]);
await a.execute(`INSERT INTO shares(id, slug, public, auto, published_at, created_at, updated_at) VALUES ('n0', 'Ab3_x-9', 1, 0, ?, ?, ?)`, [t, t, t]);
await a.execute(`INSERT INTO media(id, name, mime, file, size, width, height, created_at, updated_at) VALUES ('v1', 'clip 夏.mp4', 'video/mp4', 'abcdef012345.mp4', 123456789, 1920, 1080, ?, ?)`, [t, t]);
const bytes = Uint8Array.from({ length: 1001 }, (_, i) => (i * 31) % 256);
await a.execute(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, ?, ?, ?)`, [bytes, bytes.length, t, t]);
await a.execute(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at, deleted_at) VALUES ('img2', 'image/jpeg', X'', 0, 0, 0, ?, ?, ?)`, [t, t, t]);

const remote = new MemoryRemote();
const r = await runSync(a, remote, { remoteId: "fixture" });
await Bun.write(process.argv[2]!, JSON.stringify(remote.dump(), null, 1));
console.log(`wrote ${r.pushed} objects`);
