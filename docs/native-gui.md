# Native GPU interface: architecture

Daily Notebook's window is drawn by MyGo's native UI (`github.com/egoist/mygo/ui`,
Metal on macOS), not by a web page. The one exception is the document
editor: each editor pane is a `ui.WebView` showing a small Tiptap page.

MyGo's docs are in the module cache: `$(go env GOMODCACHE)/github.com/egoist/mygo@v0.10.0/docs/ui/`
(start with `README.md`, `views.md`, `layout.md`, `styling.md`, `input.md`,
`testing.md`; widgets each have a page) and the examples next to them
(`examples/notes`, `examples/gallery`, `examples/embed-webview`). Read the
relevant page before using a widget; `go doc github.com/egoist/mygo/ui.<Name>`
gives exact signatures.

## Layout of the repository

| Path | What |
|---|---|
| `main.go`, `*.go` (package main) | App wiring: window, menus, platform services (Cloud, Media, Share, Updates, MCP, Quick panel, Mail). `gui_services.go` adapts them to the interfaces package gui declares (`Services.Get`); `sync_wire.go` and `share_wire.go` start sync and sharing. |
| `internal/store` | The SQLite data layer: every query the app makes. Go owns the database (`notebook.db` in the data folder). |
| `internal/syncer` | The sync engine and its service (sync on start, on focus, after edits, every 5 minutes). It writes the same remote objects as the old TypeScript engine; `testdata/crosscheck.json` pins that. |
| `internal/sharer`, `internal/sharerender` | Publishing notes: the share flow, and a note → the static HTML page the share server serves. |
| `internal/gmail`, `internal/mailsort` | Mail: a read-only Gmail client (OAuth for a desktop app, inbox, headers, body text), and the two prompts that sort a batch of mail and read a bill. `mail.go` in package main runs them daily and keeps the result in the `mail_*` tables, which do not sync. |
| `internal/categories` | The ledger's categories (`categories.json`), their icons and colors. |
| `gui/` (package gui) | The whole native interface. |
| `gui/icons/*.svg` | lucide icons; `gui.Icon("folder-plus")`. After using a new one, run `bun scripts/gen-icons.ts`: it picks up every lucide name quoted in `gui/*.go` (names built at run time go in its `EXTRA`). |
| `gui/brands/*.svg` | Subscription brand logos (`BrandTile`). |
| `editor/` | The editor web page (Vite + React + Tiptap), the only frontend left. |

## How package gui is put together

- `app.go`: `App` holds the store, the window, `Services` (calls into package
  main), the navigation state (`UIState`, state.go) and the settings (`Prefs`,
  prefs.go, saved to `ui-state.json`). `App.View` is the window's content.
- Modules plug in **from init functions in their own files**, so no shared file
  needs editing:
  - `registerSection(SecTodos, func(a *App) SectionView { … })`: a module's
    list column (`ListTitle`, `ListActions`, `List`) and page (`Page`).
  - `registerOverlay(order, func(a *App, c *ui.Context))`: dialogs, the palette,
    anything over the layout; return early when closed.
  - `registerCommand(&Command{…})`: named actions for the menu and palette.
  - `registerLedgerView(LedgerTrips, …)`: the ledger's month / trips / subs views.
- `frame.go` composes the four layouts; `chrome*.go` are the title bar, rail,
  status bar, source list, tab strip, toasts and the focus-mode edges;
  `foldernav.go` the folder tree; `search.go` the ⌘K palette; `docarea.go`
  the editor panes; `assistant.go` the assistant's panel beside them;
  `widgets.go` the shared controls; `theme.go` the tokens.
- Services package main provides are interfaces declared here
  (`settings_services.go`: `CloudAPI`, `UpdatesAPI`, `MCPAPI`, `QuickAPI`,
  `ShareService`, `AssistantAPI`; `mail_services.go`: `MailAPI`; `services.go`: `SyncService`), looked up through
  `Services.Get`. A nil one shows its page as unavailable, which is how the
  tests run.

### Data in views

Views run every frame. Read data with `Load(a, key, fetch)`, which caches by
key and re-queries after any write (`a.Rev` bumps when the store reports a
change). Make the key unique per query and its parameters:
`Load(a, "todos:"+string(a.TodoFilter), func() ([]store.Todo, error) { return a.Store.ListTodos(...) })`.
Write through `a.Store`; the change notification refreshes every view.
Long work (network) goes in a goroutine and comes back with `a.Update(func(){…})`.
State a module keeps across frames that is not in `UIState`: fields on the
module's own struct (made once in its `registerSection` maker), or `Local(a, key, mk)`.

### Look

- Colors only from `a.P()` (the `Palette`: `BgList`, `Text3`, `Selected`, `Hover`,
  `Accent`…), sizes from the constants in theme.go (`Fs`, `FsSm`, `Radius`, `Ctl`…).
  Follow `design/UI-PASS-RULES.md`: type scale, spacing steps 2/4/6/8/12/16/20/24/32,
  weights 400/500/600, mono only for code/keys/bare ASCII numbers, money with
  tabular figures (`Money(e)`), no mono on Chinese text, minimal copy.
- Use the shared controls in widgets.go (`IconBtn`, `Btn`, `PrimaryBtn`, `Seg`,
  `ListRow`, `NavItem`, `ColHeader`, `Empty`, `Dialog`, `Field`, `Kbd`…) and
  MyGo's widgets (`ui.TextInput`, `ui.Select`, `ui.Checkbox`, `ui.Switch`,
  `ui.DateInput`, `ui.DecimalInput`, `ui.Popover`, `ContextMenu`, `ui.List`,
  `ui.Table`, `ui.Chart`, `ui.Scroll`…), which take their colors from the
  theme the palette sets.
- Every layout: the list column's header is `ColHeader` (邮件 moves it into
  its toolbar for you), a page's is `PageHeader` / `PageTitle`; rows in
  液态玻璃 round with `RadiusLg`. Check your
  views in all four layouts and both color modes.
- Each view was ported from the React app (deleted; `git show main:src/...`
  has it, with the CSS under `src/styles/`). Keep its texts, states,
  keyboard behavior and empty states when changing it.

### Testing views

`ui.NewTester(a.View, 1280, 820)` runs the window without one: click, type,
read texts, and `tt.Image()` is the frame as an image. Use `newTestApp(t)`
(testing_test.go) for an App on a temp database with the given layout and
theme. Save PNGs of your views (all four layouts, light and dark) to a temp dir
and look at them (Read the PNG) to check the look against the CSS.

## The editor page

`editor/` builds the document pane: the note's or the journal day's header
and the Tiptap editor, with everything the editor had (slash menu, images,
files, videos, sheets, links, outline, markdown paste). It calls Go through the
bindings `mygo generate` writes (`editor/src/mygo.ts`):

- `Store.*` (gui/editorbridge.go): the store methods the page needs, under
  the names and JSON shapes `src/db/repo.ts` had, so the page's data code is a
  thin shim over them.
- `Editor.Doc()` pulls what the pane shows; the `editorShow` event pushes
  changes (`EditorDoc` in docarea.go: kind, id/date, theme, accent, layout,
  wide, outline, focus, autoLocalize). `Editor.Report(words, saving)` feeds
  the status bar.
- The page acts on the window through the rest of `Editor`: `OpenNote`,
  `OpenJournal`, `OpenSplit`, `CloseSplit`, `Command(id)`, `Toast`,
  `Share(noteId)` (the share dialog), `SetWide`, `SetOutline`, `NoteGone`
  (a trashed note closes its tabs), `Changed` (refresh the lists after a
  write), `Focus` (the pane took the keyboard).
- Events back to the page: `docReplaced` (sync rewrote open notes),
  `flushDocs` (save now, before a sync or a share), `quickNote` (append
  captured text to today's journal).
- On its first load the page hands the old app's localStorage settings to
  `Editor.ImportLegacy`, once, so tabs, layout and widths carry over.
- Besides `Store` and `Editor` the page calls `Cloud.settings`, `Media.*`
  (attachments) and `Web.*` (link previews).
