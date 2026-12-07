---
name: verify-sync-no-lost-writing
description: Checks that the sync engine never loses note text, by running the real engine through every order of edits and remote calls on two devices. Use after changing internal/syncer/engine.go, internal/syncer/trail.go, internal/store/sync.go, the updated_at clock triggers in internal/store/schema.go, SaveNoteContent, or the conflict-copy rules, and when asked whether a sync change is safe.
---

# Verify: sync loses no writing

**The property (NoWritingLost).** Once every device has synced until nothing moves, each text somebody typed into a note is on every device, as the note or as a conflict copy, unless a user saw that text and typed over it.

**The harm if it breaks.** Something the user wrote disappears from all their devices with no copy and no warning.

The promise is the engine's own: "so no writing is ever lost" in the package comment of `internal/syncer/engine.go`.

## Does your change touch it

Run the check when your diff touches any of these. Compare with the sync commit below: `git diff <sync commit> -- <the paths>`.

| Code | What the check relies on |
|---|---|
| `internal/syncer/engine.go`: `Run` | Pull: the `switch` on `local == nil` / `same` / default, `localDirty` (unsent, or `unseen`), both `conflictCopy` calls, and the sync state written after (`ns := rowState{etag, baseOf(rUpdated), trailIn(remoteRow)}`, with the ETag `Get` returned, not the listed one). Push: `DirtyRows`, `sign`, `Put`, then `SetSyncState` with the uploaded row's `updated_at` and trail. The order of remote calls in a run. |
| `internal/syncer/trail.go`: `unseen`, `sign`, `trailIn`, `signed`, `sumOf` | How a download is recognised as written over this device's version without having read it. |
| `internal/syncer/engine.go`: `conflictCopy`, `same`, `toWire`, `fromWire`, `upsert`, `Remote` | What a conflict copy holds, when two rows count as equal, and that `Get` returns the ETag of the body it returned. |
| `internal/store/sync.go`: `GetRow`, `UpsertRow`, `DirtyRows`, `SyncStates`, `SetSyncState`, `GetMeta`, `SetMeta`, `ClearSyncState` | The dirty rule `updated_at > base`, that `UpsertRow` fires no trigger, and that `sync_state.trail` comes back as written. |
| `internal/store/schema.go`: the `<table>_clock` triggers (migration 11), `sync_state.trail` (migration 13) | A local edit always moves `updated_at` past what the row held. |
| `internal/store/notes.go`: `SaveNoteContent` | The check's edit (`typeOver`) is a copy of its `UPDATE`. If the statement changes, change `typeOver` to match. |
| `internal/syncer/helpers_test.go`: `memRemote`, `newDevice` | The check runs on them. |

**Sync commit:** the commit that added `internal/syncer/trail.go` (`git log --diff-filter=A --format=%h -- internal/syncer/trail.go`). The check described the code above at that commit. When you move it forward, replace this line with the new hash, and do so only after you have read the diff of those paths since then and confirmed that this file and `internal/syncer/verify_nolost_test.go` still describe them.

## Run it

```bash
.claude/skills/verify-sync-no-lost-writing/check.sh
```

About a minute. `--quick` drops to 2 edits and takes about ten seconds; use it while iterating and the full run before you finish. It needs only the Go toolchain `go.mod` pins.

After a change to which ETag the engine records or to `trail.go`, also run three devices (about two minutes); two devices cannot reach the case where a third downloads between two overlapping uploads:

```bash
VERIFY_DEVICES=3 VERIFY_EDITS=3 VERIFY_SYNCS=1 .claude/skills/verify-sync-no-lost-writing/check.sh
```

| Exit | Last line | Meaning |
|---|---|---|
| 0 | `RESULT no writing is lost` | The property holds in both scopes. This is the state at the sync commit. |
| 1 | `RESULT writing is lost`, or the check did not finish | Your change broke the property, or broke the check. Read on. |

The check lives in `internal/syncer/verify_nolost_test.go` behind the build tag `verify`, so `bun run check` and plain `go test` do not run it. The ordinary tests in `internal/syncer/trail_test.go` cover single schedules of the same promise and do run there.

## What it checks

It is not a model. It runs the real `syncer.Run` on real stores against the in-memory remote, once for every schedule within the bounds, then syncs every device in turn until a whole round moves nothing, and looks for each text.

- **A step** is one remote call (`List`, `Get`, `Put`, `Delete`) plus the engine's local work up to its next remote call. Devices share nothing but the remote, so no other device can see inside a step.
- **An edit** replaces the note's text with a new one (`A1`, `B2`, …). The text the device showed at that moment counts as typed over, and no longer has to survive.
- **Two scopes**, each with its own verdict:
  - `one-at-a-time`: a device's sync finishes before another device's starts. Users still type at any time, on any device, between a sync's remote calls.
  - `overlapping`: the remote calls of two devices' syncs interleave freely.
- **Verdicts**: `PASS`; `FAIL-OVERWRITE` (writing is lost, and every losing schedule contains an upload over an object another device changed after the uploader listed: the trail no longer catches it); `FAIL` (writing is lost some other way). On a failure it prints the shortest losing schedule, step by step, with what each device holds.

**Bounds.** 2 devices; 1 note that both already hold, synced; up to 3 edits in all; 0 to 2 sync runs per device before the final settling, in every combination; every way the edits' `updated_at` values can compare (lower, equal, between, higher), including a clock behind the row; ETags that change on every upload (encrypted remote) and ETags that depend on the bytes (unencrypted). That is 15,936 schedules one at a time and 29,016 overlapping (reorderings that cannot differ are skipped; `VERIFY_NOSLEEP=1` turns the skipping off, to cross-check it). `VERIFY_DEVICES`, `VERIFY_EDITS`, `VERIFY_SYNCS` change the bounds.

**Not covered.** A pass says nothing about these:

- a device running an app that writes no trail (the iOS app, the Mac app up to 0.2.0): every device in the check runs this engine. `trail_test.go` has single cases with such an app;
- conflict copies nobody needed: the property only asks that texts survive. `engine_test.go` and `trail_test.go` check the counts in single cases;
- an edit that lands inside a step, between the engine reading a row (`GetRow`) and writing it (`upsert`);
- a sync that fails or is killed part way;
- trash, purge, and rows deleted on another device (steps 3a and 3b of `Run`);
- tables other than `notes`, images and videos, `sync_extra`, more than one note;
- a new device, a changed or wiped remote, the same day's journal created on two devices, and rows synced before trails (no sync state, or no trail);
- when syncs run (`service.go`), the transport and encryption (`cloud.go`), the iOS engine (`ios/`);
- anything beyond the bounds.

## How the engine keeps the promise when syncs overlap

The remote takes any upload, so a device that listed before another device's upload landed replaces that upload without having read it:

1. A's user types over "base": the note reads "A1". A starts a sync and lists the remote.
2. B's user types over "base": the note reads "B1". B starts a sync and lists the remote.
3. A's sync uploads "A1".
4. B's sync uploads "B1" over it, from a listing taken before step 3.

Each upload carries its trail, the ETags of the remote versions it was made from (`sync_trail`, see `trail.go`). When A next downloads the note, B's trail reaches the version before A's without passing A's, so `unseen` reports that B never read "A1", and A treats the row as changed on both sides: the newer one stays the note and the other becomes a conflict copy. Before trails, A took "B1" as an ordinary edit and "A1" was gone from every device.

If `overlapping` reports `FAIL-OVERWRITE`, this is what stopped working.

## When it fails: a real bug or a wrong check

The engine side of a failing schedule is the real code, so first assume the bug is real. Read the printed schedule and find the step where the lost text was last held.

It is the check that is wrong when:

- **It panics with "the schedule does not replay".** The engine made its remote calls in a different order on a second run of the same schedule. The check runs with `Concurrency: 1` and one note to keep runs repeatable; a change that orders remote calls by map iteration or by time breaks that. Make the check repeatable again; this is not a product bug.
- **The edit no longer matches the app.** `typeOver` copies the `UPDATE` in `SaveNoteContent`. If the app now saves differently, the schedule shows an edit the app cannot make.
- **The remote no longer matches the real one.** `memRemote` hands out a new ETag per upload, or one per content with `hashEtags`, and `Get` returns the ETag of the body it returns. If `cloud.go` starts to behave otherwise, change `memRemote`. A new method on `syncer.Remote` needs a `vRemote` method that takes its turn in the schedule before the call, as the others do.
- **The rule changed on purpose.** See below.

To confirm a schedule outside the checker, write it as an ordinary engine test with the helpers in `engine_test.go` and `trail_test.go` (`setup`, `editNote`, `p.sync`, and `p.overlap` for two syncs at once).

Never make a failure go away by lowering a bound, removing a scope, or loosening `broken()` in the test file. Report the schedule instead.

## When the change is intended

If you change what the engine promises (who wins a conflict, when a copy is made, what counts as typed over), change the property in `broken()` and the sentence at the top of this file together, and say so to the user. Then show the check can still fail: apply each variant below in turn, run the command given, see exit 1, and revert it.

| Broken variant | Where | Run | Verdict |
|---|---|---|---|
| Remote wins and no copy of the local text is kept | `engine.go`: drop the `conflictCopy(st, local, …)` call | `check.sh --quick` | `one-at-a-time FAIL` |
| Local wins and no copy of the remote text is kept | `engine.go`: drop the `conflictCopy(st, remoteRow, …)` call | `check.sh --quick` | `one-at-a-time FAIL` |
| An edit made with a clock behind the row does not move `updated_at` | `schema.go`: make the `_clock` trigger never fire | `check.sh --quick` | `one-at-a-time FAIL` |
| The base moves past an unsent local edit | `engine.go`: `baseOf(max(rUpdated, toNumber(rowValue(local, "updated_at"))))` in `ns` | `check.sh --quick` | `one-at-a-time FAIL` |
| A download is never taken as unseen | `trail.go`: make `unseen` return false | `check.sh --quick` | `overlapping FAIL-OVERWRITE` |
| The listed ETag is recorded, not the downloaded one | `engine.go`: `etag = o.etag` after `remote.Get` | the three-device command above | `overlapping FAIL-OVERWRITE` |

All six were caught at the sync commit. After that, move the sync commit forward.

For verification that drifted because changes went in without this check, use `/maintain-formal-verification-skill`.
