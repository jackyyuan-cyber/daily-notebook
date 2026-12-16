package mcptools

import (
	"strings"
	"time"

	"daily-notebook/internal/store"
)

// ---------- Notes ----------

func (c *call) folderTree() (*store.FolderTree, error) { return c.st.ListFolders() }

func folderPath(tree *store.FolderTree, id *string) any {
	if id == nil || *id == "" {
		return nil
	}
	if f, ok := tree.ByID[*id]; ok {
		return strings.Join(f.Path, " / ")
	}
	return nil
}

func (c *call) checkFolder(id *string) error {
	if id == nil || *id == "" {
		return nil
	}
	tree, err := c.folderTree()
	if err != nil {
		return err
	}
	if _, ok := tree.ByID[*id]; !ok {
		return terr("没有 id 为 " + *id + " 的文件夹，用 list_folders 查看")
	}
	return nil
}

func noteSummary(n store.NoteSummary, tree *store.FolderTree) obj {
	o := obj{{"id", n.ID}, {"kind", string(n.Kind)}, {"title", n.Title}}
	if n.Kind == store.KindJournal {
		o = append(o, kv{"journal_date", n.JournalDate})
	} else {
		o = append(o, kv{"folder_id", n.FolderID}, kv{"folder", folderPath(tree, n.FolderID)})
	}
	return append(o,
		kv{"tags", tagList(n.Tags)},
		kv{"pinned", n.Pinned != 0},
		kv{"snippet", n.Snippet},
		kv{"chars", n.Chars},
		kv{"created", stamp(n.CreatedAt)},
		kv{"updated", stamp(n.UpdatedAt)},
	)
}

func (c *call) liveNote(id string) (*store.Note, error) {
	n, err := c.st.GetNote(id)
	if err != nil {
		return nil, err
	}
	if n == nil {
		return nil, terr("没有 id 为 " + id + " 的笔记")
	}
	return n, nil
}

// saveDoc saves a whole document (and maybe the title) the way the editor does.
func (c *call) saveDoc(id string, blocks []*jnode, title *string) error {
	ch, err := changeOfDoc(&jnode{Type: "doc", Content: blocks})
	if err != nil {
		return err
	}
	if err := c.st.SaveNoteContent(id, store.NoteContentPatch{Title: title, Content: ch.JSON, Plain: ch.Text, Tags: ch.Tags, OpenTasks: ch.OpenTasks}); err != nil {
		return err
	}
	c.fx.note(id)
	return nil
}

func journalName(n *store.Note) string {
	return or(n.JournalDate, "null") + " 的日记"
}

func noteName(n *store.Note) string {
	if n.Kind == store.KindJournal {
		return journalName(n)
	}
	return "笔记" + quoted(n.Title)
}

func storedBlocks(content string) []*jnode {
	d := parseStored(content)
	if d.Content == nil {
		return []*jnode{}
	}
	return d.Content
}

func noteTools() []*tool {
	return []*tool{
		{
			name:        "list_notes",
			title:       "列出笔记",
			description: "列出笔记（不含日记），置顶在前、最近修改在前。可按文件夹、标签筛选，或查看回收站。返回摘要；正文用 get_note 读取。",
			inputSchema: schema(obj{
				{"folder_id", sStr("只看这个文件夹里的笔记")},
				{"include_subfolders", sBool("与 folder_id 一起用：包括子文件夹里的笔记，默认 false")},
				{"tag", sStr("只看带这个标签的笔记（不含 #）")},
				{"trash", sBool("true 时列出回收站（含被删除的日记）")},
				{"limit", sInt("最多返回多少条，默认 50", 1, 500)},
				{"offset", sInt("跳过前多少条，用于翻页")},
			}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				folderID, err := c.a.optStr("folder_id")
				if err != nil {
					return nil, err
				}
				tagP, err := c.a.optStr("tag")
				if err != nil {
					return nil, err
				}
				tag := strings.TrimPrefix(or(tagP, ""), "#")
				trash, err := c.a.flag("trash")
				if err != nil {
					return nil, err
				}
				tree, err := c.folderTree()
				if err != nil {
					return nil, err
				}
				var rows []store.NoteSummary
				sub := false
				if folderID != nil && *folderID != "" {
					if sub, err = c.a.flag("include_subfolders"); err != nil {
						return nil, err
					}
				}
				if sub {
					ids := map[string]bool{}
					for _, id := range tree.SubtreeIDs(*folderID) {
						ids[id] = true
					}
					all, err := c.st.ListNotes(store.NoteFilter{Tag: tag})
					if err != nil {
						return nil, err
					}
					for _, n := range all {
						if n.FolderID != nil && *n.FolderID != "" && ids[*n.FolderID] {
							rows = append(rows, n)
						}
					}
				} else {
					if rows, err = c.st.ListNotes(store.NoteFilter{FolderID: or(folderID, ""), Tag: tag, Trash: trash}); err != nil {
						return nil, err
					}
				}
				offset, err := c.a.optNum("offset")
				if err != nil {
					return nil, err
				}
				limit, err := c.a.optNum("limit")
				if err != nil {
					return nil, err
				}
				off, lim := or(offset, 0), or(limit, 50)
				from, to := jsSlice(len(rows), off, off+lim)
				notes := make([]any, 0, to-from)
				for _, n := range rows[from:to] {
					notes = append(notes, noteSummary(n, tree))
				}
				return obj{{"total", len(rows)}, {"offset", off}, {"notes", notes}}, nil
			},
		},
		{
			name:        "get_note",
			title:       "读取笔记",
			description: "按 id 读取一篇笔记或日记的全部内容，正文为 Markdown。",
			inputSchema: schema(obj{{"id", sStr("笔记 id")}}, "id"),
			annotations: annRead,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				n, err := c.liveNote(id)
				if err != nil {
					return nil, err
				}
				tree, err := c.folderTree()
				if err != nil {
					return nil, err
				}
				return noteSummary(n.NoteSummary, tree).
					with("snippet", undef).
					with("in_trash", n.DeletedAt != nil).
					with("markdown", docToMarkdown(parseStored(n.Content))), nil
			},
		},
		{
			name:        "create_note",
			title:       "新建笔记",
			description: "新建一篇笔记。正文用 Markdown：标题、列表、任务清单（- [ ] 事项）、表格、代码块、链接都会变成对应格式；图片 ![说明](https://…) 会嵌入成图片块（默认引用网络地址，download_images=true 则下载保存进笔记）；视频单独一行写 <video src=\"https://…/a.mp4\" width=\"1280\" height=\"720\"></video>（src 也可以是 B 站、YouTube 页面地址）会嵌入成可播放的视频块；正文里的 #标签 会被识别为标签。",
			inputSchema: schema(obj{
				{"title", sStr("标题")},
				{"markdown", sStr("正文（Markdown）")},
				{"folder_id", sStr("放进这个文件夹，不填则不放进文件夹")},
				{"pinned", sBool("是否置顶")},
				{"download_images", downloadImagesSchema},
			}, "title"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				title, err := c.a.reqStr("title")
				if err != nil {
					return nil, err
				}
				md, err := c.a.optStr("markdown")
				if err != nil {
					return nil, err
				}
				folderID, err := c.a.optStr("folder_id")
				if err != nil {
					return nil, err
				}
				if err := c.checkFolder(folderID); err != nil {
					return nil, err
				}
				parsed, err := markdownToBlocks(or(md, "")) // before creating: bad Markdown leaves nothing behind
				if err != nil {
					return nil, err
				}
				blocks, images, err := c.withImages(parsed)
				if err != nil {
					return nil, err
				}
				id, err := c.st.CreateNote(store.NewNote{FolderID: folderID, Title: title})
				if err != nil {
					return nil, err
				}
				if len(blocks) > 0 {
					if err := c.saveDoc(id, blocks, nil); err != nil {
						return nil, err
					}
				}
				pinned, err := c.a.flag("pinned")
				if err != nil {
					return nil, err
				}
				if pinned {
					if err := c.st.SetNotePinned(id, true); err != nil {
						return nil, err
					}
				}
				c.fx.say("新建了笔记" + quoted(title))
				return obj{{"id", id}, {"title", title}, {"images", images}}, nil
			},
		},
		{
			name:        "update_note",
			title:       "修改笔记",
			description: "修改笔记或日记：改标题、用 markdown 替换全部正文、用 append_markdown 在末尾追加、移动文件夹、置顶。只传要改的字段。替换正文前先用 get_note 读取，以免丢掉原有内容；读到的 ![…](attachment:…) 是笔记里已有的图片、单独一行的 [视频：…](…) 是视频，原样写回即可保留。",
			inputSchema: schema(obj{
				{"id", sStr("笔记 id")},
				{"title", sStr("新标题")},
				{"markdown", sStr("新的全部正文（Markdown），会替换原正文")},
				{"append_markdown", sStr("追加到正文末尾的内容（Markdown）")},
				{"folder_id", sNullable("移到这个文件夹；null 表示移出文件夹（日记不能移动）")},
				{"pinned", sBool("是否置顶")},
				{"download_images", downloadImagesSchema},
			}, "id"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				n, err := c.liveNote(id)
				if err != nil {
					return nil, err
				}
				if n.DeletedAt != nil && *n.DeletedAt != 0 {
					return nil, terr("这篇笔记在回收站里，先用 restore_note 恢复")
				}
				if c.a.has("markdown") && c.a.has("append_markdown") {
					return nil, terr("markdown 和 append_markdown 只能选一个")
				}
				title, err := c.a.optStr("title")
				if err != nil {
					return nil, err
				}
				if title != nil && n.Kind == store.KindJournal {
					return nil, terr("日记没有标题")
				}
				changes := []string{}
				var images any = undef
				if c.a.has("markdown") || c.a.has("append_markdown") {
					replace := c.a.has("markdown")
					key := "append_markdown"
					if replace {
						key = "markdown"
					}
					md, err := c.a.reqStr(key)
					if err != nil {
						return nil, err
					}
					parsed, err := markdownToBlocks(md)
					if err != nil {
						return nil, err
					}
					added, imgs, err := c.withImages(parsed)
					if err != nil {
						return nil, err
					}
					images = imgs
					blocks := added
					if !replace {
						blocks = append(trimTrailing(storedBlocks(n.Content)), added...)
					}
					if err := c.saveDoc(id, blocks, title); err != nil {
						return nil, err
					}
					if replace {
						changes = append(changes, "正文")
					} else {
						changes = append(changes, "追加内容")
					}
				} else if title != nil {
					if err := c.st.SetNoteTitle(id, *title); err != nil {
						return nil, err
					}
					c.fx.note(id)
				}
				if title != nil {
					changes = append([]string{"标题"}, changes...)
				}
				if c.a.has("folder_id") {
					if n.Kind == store.KindJournal {
						return nil, terr("日记不能放进文件夹")
					}
					folderID, err := c.a.nullable("folder_id")
					if err != nil {
						return nil, err
					}
					if err := c.checkFolder(folderID); err != nil {
						return nil, err
					}
					if err := c.st.MoveNote(id, folderID); err != nil {
						return nil, err
					}
					changes = append(changes, "文件夹")
				}
				pinned, err := c.a.optBool("pinned")
				if err != nil {
					return nil, err
				}
				if pinned != nil {
					if err := c.st.SetNotePinned(id, *pinned); err != nil {
						return nil, err
					}
					if *pinned {
						changes = append(changes, "置顶")
					} else {
						changes = append(changes, "取消置顶")
					}
				}
				if len(changes) == 0 {
					return nil, terr("没有要修改的内容")
				}
				name := "笔记" + quoted(or(title, n.Title))
				if n.Kind == store.KindJournal {
					name = journalName(n)
				}
				c.fx.say("修改了" + name + "（" + strings.Join(changes, "、") + "）")
				return obj{{"id", id}, {"changed", changes}, {"images", images}}, nil
			},
		},
		{
			name:        "delete_note",
			title:       "删除笔记",
			description: "把笔记或日记移到回收站（可以用 restore_note 或在应用的回收站里恢复）。",
			inputSchema: schema(obj{{"id", sStr("笔记 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				n, err := c.liveNote(id)
				if err != nil {
					return nil, err
				}
				if n.DeletedAt == nil || *n.DeletedAt == 0 {
					if err := c.st.TrashNote(n.ID); err != nil {
						return nil, err
					}
				}
				c.fx.note(n.ID)
				c.fx.say("把" + noteName(n) + "移到了回收站")
				return obj{{"id", n.ID}, {"in_trash", true}}, nil
			},
		},
		{
			name:        "restore_note",
			title:       "恢复笔记",
			description: "把回收站里的笔记或日记恢复回来。",
			inputSchema: schema(obj{{"id", sStr("笔记 id")}}, "id"),
			annotations: annWrite.with("idempotentHint", true),
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				n, err := c.liveNote(id)
				if err != nil {
					return nil, err
				}
				if n.Kind == store.KindJournal && n.JournalDate != nil && *n.JournalDate != "" {
					j, err := c.st.FindJournal(*n.JournalDate)
					if err != nil {
						return nil, err
					}
					if j != nil {
						return nil, terr(*n.JournalDate + " 已经有一篇日记了")
					}
				}
				if n.DeletedAt != nil && *n.DeletedAt != 0 {
					if err := c.st.RestoreNote(n.ID); err != nil {
						return nil, err
					}
				}
				c.fx.note(n.ID)
				c.fx.say("恢复了" + noteName(n))
				return obj{{"id", n.ID}, {"in_trash", false}}, nil
			},
		},
		{
			name:        "list_folders",
			title:       "列出文件夹",
			description: "列出所有笔记文件夹（可多层），含路径和笔记数。",
			inputSchema: schema(obj{}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				tree, err := c.folderTree()
				if err != nil {
					return nil, err
				}
				out := make([]any, 0, len(tree.Flat))
				for _, f := range tree.Flat {
					out = append(out, obj{{"id", f.ID}, {"name", f.Name}, {"parent_id", f.Parent}, {"path", strings.Join(f.Path, " / ")}, {"notes", f.Count}})
				}
				return obj{{"folders", out}}, nil
			},
		},
		{
			name:        "save_folder",
			title:       "新建或修改文件夹",
			description: "不传 id 时新建文件夹；传 id 时重命名或移动它（parent_id 为 null 表示移到顶层）。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的文件夹 id；不传则新建")},
				{"name", sStr("名称（新建时必填）")},
				{"parent_id", sNullable("上级文件夹 id；null 或不传表示顶层")},
			}),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				name, err := c.a.optStr("name")
				if err != nil {
					return nil, err
				}
				if name != nil {
					t := jsTrim(*name)
					name = &t
				}
				hasParent := c.a.has("parent_id")
				var parentID *string
				if hasParent {
					if parentID, err = c.a.nullable("parent_id"); err != nil {
						return nil, err
					}
				}
				if parentID != nil {
					if err := c.checkFolder(parentID); err != nil {
						return nil, err
					}
				}
				if idP == nil || *idP == "" {
					if name == nil || *name == "" {
						return nil, terr("新建文件夹需要 name")
					}
					nid, err := c.st.CreateFolder(*name, parentID)
					if err != nil {
						return nil, err
					}
					c.fx.say("新建了文件夹" + quoted(*name))
					return obj{{"id", nid}, {"name", *name}}, nil
				}
				id := *idP
				tree, err := c.folderTree()
				if err != nil {
					return nil, err
				}
				f, ok := tree.ByID[id]
				if !ok {
					return nil, terr("没有 id 为 " + id + " 的文件夹")
				}
				if name != nil && *name == "" {
					return nil, terr("名称不能为空")
				}
				if name != nil && *name != f.Name {
					if err := c.st.RenameFolder(id, *name); err != nil {
						return nil, err
					}
				}
				if hasParent && !sameStrPtr(parentID, f.Parent) {
					moved, err := c.st.MoveFolder(id, parentID)
					if err != nil {
						return nil, err
					}
					if !moved {
						return nil, terr("不能把文件夹移到它自己或它的子文件夹里")
					}
				}
				final := or(name, f.Name)
				c.fx.say("修改了文件夹" + quoted(final))
				return obj{{"id", id}, {"name", final}}, nil
			},
		},
		{
			name:        "delete_folder",
			title:       "删除文件夹",
			description: "删除文件夹及其所有子文件夹；里面的笔记全部移到回收站（笔记可恢复，文件夹不能）。",
			inputSchema: schema(obj{{"id", sStr("文件夹 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				tree, err := c.folderTree()
				if err != nil {
					return nil, err
				}
				f, ok := tree.ByID[id]
				if !ok {
					return nil, terr("没有 id 为 " + id + " 的文件夹")
				}
				ids := tree.SubtreeIDs(id)
				var notes int64
				for _, i := range ids {
					if x, ok := tree.ByID[i]; ok {
						notes += x.Count
					}
				}
				if err := c.st.DeleteFolder(id); err != nil {
					return nil, err
				}
				c.fx.say("删除了文件夹" + quoted(f.Name) + "，" + itoa64(notes) + " 篇笔记移到了回收站")
				return obj{{"id", id}, {"folders_deleted", len(ids)}, {"notes_trashed", notes}}, nil
			},
		},
		{
			name:        "list_tags",
			title:       "列出标签",
			description: "列出笔记和日记里用到的所有 #标签 及使用次数。",
			inputSchema: schema(obj{}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				tags, err := c.st.ListTags()
				if err != nil {
					return nil, err
				}
				out := make([]any, len(tags))
				for i, t := range tags {
					out[i] = obj{{"tag", t.Tag}, {"count", t.Count}}
				}
				return obj{{"tags", out}}, nil
			},
		},
	}
}

func sameStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// ---------- Journal ----------

func clock() string {
	d := time.Now()
	return pad2(d.Hour()) + ":" + pad2(d.Minute())
}

// timed leads the blocks with the time, as quick capture does ("14:32 …").
func timed(blocks []*jnode) []*jnode {
	t := clock()
	if len(blocks) > 0 && blocks[0].Type == "paragraph" {
		first := blocks[0].copy()
		first.Content = append([]*jnode{textNode(t + " ")}, blocks[0].Content...)
		return append([]*jnode{first}, blocks[1:]...)
	}
	return append([]*jnode{{Type: "paragraph", Content: []*jnode{textNode(t)}}}, blocks...)
}

func journalTools() []*tool {
	return []*tool{
		{
			name:        "list_journal",
			title:       "列出日记",
			description: "按日期列出日记（一天一篇），最新在前，返回摘要；全文用 get_journal 读取。",
			inputSchema: schema(obj{
				{"from", sDate("从这天起（含）")},
				{"to", sDate("到这天为止（含）")},
				{"limit", sInt("最多返回多少篇，默认 31", 1, 366)},
			}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				from, err := c.a.optDate("from")
				if err != nil {
					return nil, err
				}
				to, err := c.a.optDate("to")
				if err != nil {
					return nil, err
				}
				limit, err := c.a.optNum("limit")
				if err != nil {
					return nil, err
				}
				rows, err := c.st.ListJournalBetween(from, to, int(or(limit, 31)))
				if err != nil {
					return nil, err
				}
				entries := []any{}
				for _, r := range rows {
					if r.Chars > 0 || r.ImageCount > 0 {
						day := or(r.JournalDate, "")
						entries = append(entries, obj{
							{"id", r.ID}, {"date", r.JournalDate}, {"weekday", store.Weekday(day)}, {"snippet", r.Snippet},
							{"chars", r.Chars}, {"tags", tagList(r.Tags)}, {"updated", stamp(r.UpdatedAt)},
						})
					}
				}
				return obj{{"entries", entries}}, nil
			},
		},
		{
			name:        "get_journal",
			title:       "读取日记",
			description: "读取某一天的日记全文（Markdown），默认今天。",
			inputSchema: schema(obj{{"date", sDate("日期，默认今天")}}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				d, err := c.a.optDate("date")
				if err != nil {
					return nil, err
				}
				day := or(d, store.Today())
				n, err := c.st.FindJournal(day)
				if err != nil {
					return nil, err
				}
				if n == nil {
					return obj{{"date", day}, {"weekday", store.Weekday(day)}, {"exists", false}, {"markdown", ""}}, nil
				}
				return obj{
					{"id", n.ID}, {"date", day}, {"weekday", store.Weekday(day)}, {"exists", true},
					{"markdown", docToMarkdown(parseStored(n.Content))}, {"tags", tagList(n.Tags)}, {"updated", stamp(n.UpdatedAt)},
				}, nil
			},
		},
		{
			name:        "write_journal",
			title:       "写日记",
			description: "写某一天的日记（默认今天，没有就新建）。mode=append（默认）追加到末尾，像速记一样默认在开头加上当前时间（如「14:32 …」）；mode=replace 替换整篇。内容为 Markdown。",
			inputSchema: schema(obj{
				{"markdown", sStr("内容（Markdown）")},
				{"date", sDate("日期，默认今天")},
				{"mode", sEnum([]string{"append", "replace"}, "append 追加（默认），replace 替换整篇")},
				{"timestamp", sBool("追加时是否在开头加上当前时间，默认 true")},
				{"download_images", downloadImagesSchema},
			}, "markdown"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				d, err := c.a.optDate("date")
				if err != nil {
					return nil, err
				}
				day := or(d, store.Today())
				modeP, err := c.a.optStr("mode")
				if err != nil {
					return nil, err
				}
				mode := or(modeP, "append")
				if mode != "append" && mode != "replace" {
					return nil, terr("mode 只能是 append 或 replace")
				}
				md, err := c.a.reqStr("markdown")
				if err != nil {
					return nil, err
				}
				parsed, err := markdownToBlocks(md)
				if err != nil {
					return nil, err
				}
				if len(parsed) == 0 && mode == "append" {
					return nil, terr("没有要写的内容")
				}
				added, images, err := c.withImages(parsed)
				if err != nil {
					return nil, err
				}
				if mode == "append" {
					ts, err := c.a.optBool("timestamp")
					if err != nil {
						return nil, err
					}
					if or(ts, true) {
						added = timed(added)
					}
				}
				id, err := c.st.EnsureJournal(day)
				if err != nil {
					return nil, err
				}
				n, err := c.st.GetNote(id)
				if err != nil {
					return nil, err
				}
				blocks := added
				if mode != "replace" {
					content := ""
					if n != nil {
						content = n.Content
					}
					blocks = append(trimTrailing(storedBlocks(content)), added...)
				}
				if err := c.saveDoc(id, blocks, nil); err != nil {
					return nil, err
				}
				verb := "写入"
				if mode == "replace" {
					verb = "改写"
				}
				c.fx.say(verb + "了 " + day + " 的日记")
				return obj{{"id", id}, {"date", day}, {"mode", mode}, {"images", images}}, nil
			},
		},
	}
}
