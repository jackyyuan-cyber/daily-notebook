# UI pass rules (2026-12-02)

One polish pass across every layout (工作台 console, 备忘录 mac, 邮件 mail, 液态玻璃 glass) and both color modes. These rules hold for every area.

## Type
- UI text uses only `var(--fs-xs)` 11, `var(--fs-sm)` 12, `var(--fs)` 13, `var(--fs-md)` 14, `var(--fs-lg)` 15. Headings: `--fs-h3` 18, `--fs-h2` 22, `--fs-h1` 28. Don't use half-pixel sizes. Map 10/10.5 to xs, 11.5 to sm (or xs for second-line metadata), 12.5 to `--fs`. The only exception is a badge digit inside a 14px circle (9px).
- Replace literal font sizes with the tokens. `em` sizes inside editor content can stay.
- Weights: 400 / 500 / 600 only. 450 becomes 400; 650 and 700 become 600.
- Hierarchy: body text 13; secondary and metadata 12 or 11 in `--text-3`; row titles 13; pane titles 13/600 (console) or the layout's own size (mac/glass large titles); dialog titles 14/600.
- Mono (`--font-mono`) only for code, `kbd`, and short bare numbers like times, counts and dates in ASCII form. Never set Chinese text in mono. Group headers such as 文件夹 / 标签 / 最近 are plain UI font, 12px, weight 500, `--text-3`, with no letter-spacing and no uppercase.
- Money amounts use the UI font with `font-variant-numeric: tabular-nums`, not mono. That covers big figures and table cells alike.
- No letter-spacing on CJK text. A small negative tracking on large Latin/number headings is fine.

## Spacing & shape
- Spacing steps: 2, 4, 6, 8, 12, 16, 20, 24, 32. Don't use odd values like 5, 7, 9, 10, 14 or 18 unless they optically align with something specific; say why in a comment if you keep one.
- Radii: `--radius-sm` 3, `--radius` 5, `--radius-lg` 8. Replace raw literals that play one of those roles with the token. Circles (avatars, color swatches, dots) stay 50%. The glass layout's capsules are intentional; keep them, but only there.
- Shadows: `var(--shadow)` for small popovers, `var(--shadow-lg)` for dialogs and the palette, and nothing else.
- Controls on the same row share a height. Small controls are 24, default 28, and form fields in dialogs/settings 32.
- Don't add hover transforms (translate or scale). Entrance animations are a short opacity change plus at most a 4px offset.

## Copy: say less
- Remove helper and description lines that restate what the control already says ("点击一行筛选左侧流水…", "按周期折算到每个月", "图标栏、命令条…键盘优先"). Keep a description only when it carries something non-obvious: a consequence, a constraint, or data leaving the device. Make what's kept as short as possible.
- Placeholders are a few words ("新建待办", "写点什么"), not tutorials. Move syntax hints into the `title` tooltip if worth keeping.
- Empty states are one short neutral line ("还没有日记" or simply "无"), with no exhortations, emoji or exclamation marks. If a section has nothing in it and nothing to act on, it can render nothing.
- Don't show persistent keyboard cheat sheets in panels. Shortcuts belong in tooltips (`title`), the ⌘K palette and Settings → 快捷键.
- Show each number once per screen. If the list header and the stats strip show the same totals, keep only one.
- Punctuation: no trailing 。 on single-line labels, hints or empty states.

## Color
- Keep the existing palette and accent tokens. Don't introduce new hues; use `--text*`, `--border*`, `--accent*`, `--green/red/amber/blue`.
- Selected = `--selected`, hover = `--hover`, pressed = `--active`. Use the accent bar or accent color only for the current item, not decoration.
- Focus rings must be visible: `outline: 2px solid var(--accent-line)` or equivalent, never `--accent-soft`, which is invisible.

## Don't
- Don't change behavior, data, keyboard shortcuts, component APIs or `aria-*` semantics. This is a visual and copy pass.
- Don't rename classes used from other areas' files. Grep before renaming anything.
- Don't touch files outside your area. If you need a shared change (`app.css` controls, `theme.css`), note it in your final report instead.
- Don't add new dependencies.
