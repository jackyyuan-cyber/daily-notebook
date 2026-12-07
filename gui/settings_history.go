package gui

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

// Settings → 对话历史: every conversation with the assistant that is kept
// on this Mac, the one last talked in first. A click goes to one, beside
// its document; each can be deleted, and all of them at once.
func (a *App) historyPane(s stx, st *settingsUI) {
	c, p := s.c, s.p
	if a.assistantAPI() == nil {
		s.unavailable("AI 助手仅在桌面应用中可用")
		return
	}
	au := assistantOf(a)
	a.loadChats(au)
	chats := au.recent()
	s.body(func() {
		if len(chats) == 0 {
			s.hint("还没有对话。在笔记或日记里按 ⌘L 打开助手，问过的对话会留在这里").Margin(0)
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			Txt(c, strconv.Itoa(len(chats))+" 段对话，只保存在这台 Mac 上，不同步", FsSm, p.Text3).Grow(1).MinWidth(0)
			if s.button("全部删除", "", btnOpt{kind: btnDanger, small: true}) {
				all := chats
				a.confirmGone(&st.confirm, "删除全部 "+strconv.Itoa(len(all))+" 段对话？", "删除后不能恢复。", "全部删除", func() { a.deleteChats(all) })
			}
		})
		ui.Column(c).Margin(8, -8, 0, -8).Gap(2).AlignItems(ui.Stretch).Children(func() {
			for _, ch := range chats {
				ui.Row(c.Key(ch.id)).Gap(4).AlignItems(ui.Center).Children(func() {
					row := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(8).Radius(Radius).Label(ch.name())
					if row.Hovered() {
						row.Background(p.Hover)
					}
					row.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							Txt(c, ch.name(), Fs, p.Text).MaxLines(1).Ellipsis("…")
							meta := strconv.Itoa(len(ch.turns)) + " 轮 · " + relTime(ch.updated)
							if ch.title != "" {
								meta = ch.title + " · " + meta
							}
							Txt(c, meta, FsSm, p.Text3).MaxLines(1).Ellipsis("…")
						})
					})
					if row.Clicked() {
						a.showChat(ch)
					}
					if a.IconBtn(c, "trash-2", "删除这段对话", CtlSm).Clicked() {
						one := ch
						a.confirmGone(&st.confirm, "删除对话「"+cutRunes(one.name(), 16)+"」？", "删除后不能恢复。", "删除", func() { a.deleteChats([]*chat{one}) })
					}
				})
			}
		})
	})
}
