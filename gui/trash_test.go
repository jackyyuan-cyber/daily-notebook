package gui

import (
	"strings"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

const trashDoc = `{"type":"doc","content":[
{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"购物清单"}]},
{"type":"paragraph","content":[{"type":"text","text":"周末去超市，"},{"type":"text","marks":[{"type":"bold"}],"text":"别忘了"},{"type":"text","text":" #生活"}]},
{"type":"taskList","content":[
 {"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"牛奶"}]}]},
 {"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"鸡蛋"}]}]}]},
{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"1. 不是有序列表"}]}]}]},
{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"少买零食"}]}]},
{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"fmt.Println(\"hi\")"}]}]}`

// seedTrash trashes a note and a journal entry; it returns the note's id.
func seedTrash(t *testing.T, a *App) (string, string) {
	t.Helper()
	st := a.Store
	id, err := st.CreateNote(store.NewNote{Title: "购物"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNoteContent(id, store.NoteContentPatch{Content: trashDoc, Plain: "购物清单\n周末去超市，别忘了 #生活\n牛奶\n鸡蛋", Tags: []string{"生活"}, OpenTasks: []string{"鸡蛋"}}); err != nil {
		t.Fatal(err)
	}
	j, err := st.EnsureJournal(store.AddDays(today(), -1))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNoteContent(j, store.NoteContentPatch{Content: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"昨天的日记"}]}]}`, Plain: "昨天的日记", Tags: []string{}, OpenTasks: []string{}}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{j, id} {
		if err := st.TrashNote(x); err != nil {
			t.Fatal(err)
		}
	}
	return id, j
}

func TestTrashLayouts(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, l, theme)
			id, _ := seedTrash(t, a)
			a.Go(SecTrash)
			tt := newTester(a)
			tt.Frame()
			if !tt.HasText("回收站") || !tt.HasText("日记 · 昨天") || !tt.HasText("未选择") {
				t.Fatalf("%s: %q", l, tt.Texts())
			}
			snapshot(t, tt, "trash-"+string(l)+"-"+theme+"-empty")
			a.TrashID = id
			tt.Frame()
			if !tt.HasText("只读") || !tt.HasText("恢复") || !tt.HasText("永久删除") {
				t.Fatalf("%s: detail %q", l, tt.Texts())
			}
			snapshot(t, tt, "trash-"+string(l)+"-"+theme)
		}
	}
}

func TestTrashActions(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	id, j := seedTrash(t, a)
	a.Go(SecTrash)
	tt := newTester(a)
	tt.Frame()

	if err := tt.Click("购物"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.TrashID != id {
		t.Fatalf("picked %q", a.TrashID)
	}
	if err := tt.Click("恢复"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(id); n.DeletedAt != nil || a.TrashID != "" || !tt.HasText("笔记已恢复") {
		t.Fatalf("not restored: %q", tt.Texts())
	}

	// 永久删除 asks first; 取消 keeps it.
	a.TrashID = j
	tt.Frame()
	if err := tt.Click("永久删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("永久删除这篇内容？此操作无法撤销。") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	snapshot(t, tt, "trash-confirm")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(j); n == nil {
		t.Fatal("取消 deleted it")
	}

	// 清空 empties the trash after asking.
	if err := a.Store.TrashNote(id); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("永久删除回收站中的 2 篇内容？此操作无法撤销。") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	// The dialog's 清空 has the focus: Enter presses it.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if trashConfirmOf(a).open {
		t.Fatal("the dialog stays")
	}
	if items, _ := a.Store.ListNotes(store.NoteFilter{Trash: true}); len(items) != 0 {
		t.Fatalf("trash still has %d", len(items))
	}
	if !tt.HasText("回收站是空的") {
		t.Errorf("empty state: %q", tt.Texts())
	}
}

func TestTrashConfirmPurges(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	id, _ := seedTrash(t, a)
	a.Go(SecTrash)
	a.TrashID = id
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("永久删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n, _ := a.Store.GetNote(id); n != nil {
		t.Errorf("not purged")
	}
	if a.TrashID != "" {
		t.Errorf("still picked %q", a.TrashID)
	}
}

func TestTrMarkdown(t *testing.T) {
	md := trMarkdown(trashDoc, "")
	for _, want := range []string{"## 购物清单", "**别忘了**", `\#生活`, "- [x] 牛奶", "- [ ] 鸡蛋", `- 1\. 不是有序列表`, "> 少买零食", "```go\nfmt.Println(\"hi\")\n```"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	if got := trMarkdown("not json", "a\n*b*"); !strings.Contains(got, `\*b\*`) {
		t.Errorf("plain fallback: %q", got)
	}
}
