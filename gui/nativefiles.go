package gui

import (
	"context"
	"errors"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/richdoc"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Files in the native editor (the page's files.tsx): those dropped from
// Finder, pasted, or picked with the / menu's 文件 go in at the caret, in
// their order. A picture is a picture; a Markdown file asks, in a small
// menu at the caret, whether to become the note's text or stay a file
// (mdChoice.tsx); any other file is kept as it is and shows as a card, with
// Quick Look, open and save as. Videos, spreadsheets, PDFs, HTML and text
// files, which the page reads into blocks of their own, stay the page's.

// mdTextLimit is the page's TEXT_LIMIT: a Markdown file larger than this is
// a file, without a question.
const mdTextLimit = 2 << 20

type fileKind int

const (
	filePage     fileKind = iota // the page's to put in
	filePicture                  // an image block
	fileMarkdown                 // asks: text, or a file
	fileOther                    // a file, kept as it is
)

// kindOfFile is how a file goes into a note, by its name; a folder is the
// page's, which puts its files in.
func kindOfFile(path string) fileKind {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return filePage
	} else if imageFile(path) {
		return filePicture
	} else if ext := strings.ToLower(filepath.Ext(path)); ext == ".md" || ext == ".markdown" {
		if err == nil && info.Size() > mdTextLimit {
			return fileOther
		}
		return fileMarkdown
	} else {
		switch ext {
		case ".xlsx", ".xls", ".csv", ".ods", ".pdf", ".html", ".htm", ".txt":
			return filePage
		}
		if strings.HasPrefix(mime.TypeByExtension(ext), "video/") {
			return filePage
		}
		switch ext {
		case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi":
			return filePage
		}
	}
	return fileOther
}

// StoredFile is a file copied into the media folder: its ID, which its
// media row takes, its name there and its size in bytes.
type StoredFile struct {
	ID, File string
	Size     int64
}

// mdAsk is the question about the Markdown files among files on their way
// into a document: text, or files.
type mdAsk struct {
	paths []string // every file going in, in order
	count int      // the Markdown files among them
	index int      // the answer picked: 0 text, 1 files
}

// nativeOpen reports whether the native editor still has nd open, as when
// files read away from the window are ready to go in.
func (a *App) nativeOpen(nd *nativeDoc) bool {
	for _, open := range a.nativeDocs() {
		if open == nd {
			return true
		}
	}
	return false
}

// putFiles puts files in the document at the caret, asking first about the
// Markdown files among them, and tells about those only the page puts in.
func (a *App) putFiles(nd *nativeDoc, paths []string) {
	var take []string
	md, left := 0, false
	for _, p := range paths {
		switch kindOfFile(p) {
		case filePage:
			left = true
			continue
		case fileMarkdown:
			md++
		}
		take = append(take, p)
	}
	if left {
		a.Toast("这种文件暂时要在网页编辑器中插入")
	}
	switch {
	case len(take) == 0:
	case md > 0:
		// A newer question replaces the one before, with its files.
		nd.ask = &mdAsk{paths: take, count: md}
		nd.focusText = true // its keys go by the text
		a.Invalidate()
	default:
		a.insertFiles(nd, take, false)
	}
}

// pickFiles asks for files with the system's panel and puts them in the
// document.
func (a *App) pickFiles(nd *nativeDoc) {
	api := a.filesAPI()
	if api == nil {
		a.Toast("无法选择文件")
		return
	}
	run := func() {
		paths, err := api.Pick(context.Background())
		a.Update(func() {
			switch {
			case err != nil:
				a.Toast(err.Error())
			case len(paths) > 0 && a.nativeOpen(nd):
				a.putFiles(nd, paths)
			}
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
}

// filePiece is a file as it goes into the text: a block carried whole, a
// picture or a file's card, or Markdown to become text.
type filePiece struct {
	block richtext.Paragraph
	md    string
	text  bool
}

// insertFiles reads and stores files away from the window, as a large one
// takes a while to copy, and puts them in the document at the caret, in
// their order, if a pane still shows it. The Markdown files become the
// note's text, or files when attachMd.
func (a *App) insertFiles(nd *nativeDoc, paths []string, attachMd bool) {
	run := func() {
		var pieces []filePiece
		var failed error
		for _, path := range paths {
			kind := kindOfFile(path)
			switch {
			case kind == filePicture:
				pics, err := readPictures([]string{path})
				for _, pic := range pics {
					var block richtext.Paragraph
					if block, err = a.storePicture(pic); err == nil {
						pieces = append(pieces, filePiece{block: block})
					}
				}
				if err != nil {
					failed = err
				}
			case kind == fileMarkdown && !attachMd:
				data, err := os.ReadFile(path)
				if err != nil {
					failed = errors.New("无法读取「" + filepath.Base(path) + "」")
					continue
				}
				pieces = append(pieces, filePiece{md: string(data), text: true})
			default:
				block, err := a.storeFile(path)
				if err != nil {
					failed = errors.New("无法保存「" + filepath.Base(path) + "」：" + err.Error())
					continue
				}
				pieces = append(pieces, filePiece{block: block})
			}
		}
		a.Update(func() {
			if failed != nil {
				a.Toast(failed.Error())
			}
			if len(pieces) == 0 || !a.nativeOpen(nd) {
				return
			}
			for _, pc := range pieces {
				if pc.text {
					a.insertMarkdown(nd, pc.md)
				} else {
					insertBlocks(nd.rt, pc.block)
				}
			}
			a.nativeEdited(nd)
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
}

// storePicture stores a picture, scaled down when large, and returns its
// image block.
func (a *App) storePicture(pic newPicture) (richtext.Paragraph, error) {
	in, err := mcptools.PrepareImage(pic.mime, pic.data)
	if err == nil {
		var id string
		if id, err = a.Store.SaveAttachment(in); err == nil {
			return richdoc.Carry(richdoc.NewImage(id, pic.name, in.Width, in.Height)), nil
		}
	}
	return richtext.Paragraph{}, errors.New("无法读取图片「" + pic.name + "」")
}

// storeFile copies a file into the media folder, records it as the page
// does (lib/media.ts), and returns its attachment block.
func (a *App) storeFile(path string) (richtext.Paragraph, error) {
	api := a.filesAPI()
	if api == nil {
		return richtext.Paragraph{}, errors.New("原文件不可用")
	}
	done, err := api.Import(context.Background(), path)
	if err != nil {
		return richtext.Paragraph{}, err
	}
	name := filepath.Base(path)
	typ, _, _ := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(path))))
	if typ == "" && kindOfFile(path) == fileMarkdown {
		typ = "text/markdown" // not a type every system knows
	}
	row := store.MediaRow{ID: done.ID, Name: name, Mime: typ, File: done.File, Size: done.Size}
	if row.Mime == "" {
		row.Mime = "application/octet-stream"
	}
	if err := a.Store.SaveMedia(row); err != nil {
		return richtext.Paragraph{}, err
	}
	return richdoc.Carry(richdoc.NewAttachment(done.ID, done.File, name, done.Size, typ)), nil
}

// insertMarkdown puts a Markdown file's text in the document as its
// formatting: in the caret's line when it is empty, else on lines of its
// own after it, where the caret goes on.
func (a *App) insertMarkdown(nd *nativeDoc, s string) {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\uFEFF"), "\r\n", "\n")
	if strings.TrimSpace(s) == "" {
		return
	}
	t := markdownPictures(richtext.ParseMarkdown(strings.TrimRight(s, "\n")))
	d := nd.rt
	_, caret := d.Selection()
	start, end := d.Text().ParagraphRange(caret)
	at := start
	if start != end {
		paras := []richtext.Paragraph{{}}
		for _, p := range t.Paragraphs() {
			paras = append(paras, p)
		}
		t, at = richtext.TextOf(paras...), end
	}
	a.adoptImages(nd, t, nd.colW) // sized before the text is laid out
	d.Edit(func(e *richtext.Edit) {
		e.Replace(at, end, t)
		e.Select(at+t.Len(), at+t.Len())
	})
}

// askItems are the question's answers, as the page's.
var askItems = [2]struct{ title, icon string }{{"作为正文", "file-text"}, {"作为附件", "paperclip"}}

// answerAsk goes on with the files the question was about.
func (a *App) answerAsk(nd *nativeDoc, attach bool) {
	ask := nd.ask
	if ask == nil {
		return
	}
	nd.ask = nil
	nd.focusText = true
	a.insertFiles(nd, ask.paths, attach)
}

// askKey is the question's part of EditorOptions.OnKey: true takes the key.
// The arrows move between the answers, Enter or Tab gives the one picked,
// Escape puts nothing in.
func (a *App) askKey(nd *nativeDoc, key ui.Key, mods ui.Modifiers) bool {
	ask := nd.ask
	if ask == nil || mods != 0 {
		return false
	}
	switch key {
	case ui.KeyDown, ui.KeyUp:
		ask.index = 1 - ask.index
	case ui.KeyEnter, ui.KeyTab:
		a.answerAsk(nd, ask.index == 1)
	case ui.KeyEscape:
		nd.ask = nil
	default:
		return false
	}
	a.Invalidate()
	return true
}

// nativeAsk draws the question under the caret, as the / menu, over the
// window, as it reaches past the text of a short note: box holds the
// editor, which the pane shows from top to bottom, in the box's
// coordinates, the text starting side from its left. A caret scrolled out
// has it at the pane's top. A click anywhere else puts nothing in.
func (a *App) nativeAsk(c *ui.Context, nd *nativeDoc, box ui.Element, top, bottom, side float32) {
	ask := nd.ask
	if ask == nil {
		return
	}
	p := a.P()
	const rowH = float32(32)
	h := float32(len(askItems))*rowH + 8
	x, y := side, top+8
	if caret, ok := nd.rt.CaretRect(); ok {
		x, y = caret.X, caret.Y+caret.H+6
		if y+h > bottom && caret.Y-6-h >= top {
			y = caret.Y - 6 - h
		}
	}
	origin := box.Bounds()
	ui.Overlay(c, func() {
		back := ui.Box(c.Key("md-ask-back")).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		list := ui.Column(c.Key("md-ask")).Absolute().Left(origin.X+x).Top(origin.Y+y).Width(220).Padding(4).AlignItems(ui.Stretch).
			Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).Role(ui.RoleMenu).Label("Markdown 文件")
		p.Shadow.Apply(list).Children(func() {
			for i, it := range askItems {
				active := i == ask.index
				row := ui.Row(c.Key(it.title)).Height(rowH-4).Padding(0, 8).Gap(8).Radius(RadiusSm).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Role(ui.RoleMenuItem).Label(it.title)
				if active {
					row.Background(p.Active)
				}
				row.Children(func() {
					ui.Icon(c, Icon(it.icon)).Size(15, 15).TextColor(p.Text2).Shrink(0)
					Txt(c, it.title, Fs, p.Text).NoWrap()
					ui.Spacer(c)
					if i == 0 && ask.count > 1 {
						Txt(c, strconv.Itoa(ask.count)+" 个文件", FsXs, p.Text3).NoWrap()
					}
				})
				if row.Hovered() && !active {
					ask.index = i
					c.Invalidate()
				}
				if row.Clicked() {
					a.answerAsk(nd, i == 1)
				}
			}
		})
		// Its keys, when the text has not the keyboard: with it, they come
		// by the editor (askKey).
		for _, key := range []ui.Key{ui.KeyDown, ui.KeyUp, ui.KeyEnter, ui.KeyTab, ui.KeyEscape} {
			if list.OverlayShortcut(0, key) {
				a.askKey(nd, key, 0)
			}
		}
		if back.Clicked() && nd.ask == ask {
			nd.ask = nil
			a.Invalidate()
		}
	})
}
