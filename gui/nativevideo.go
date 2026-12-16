package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/egoist/mygo/ui/video"
)

// Videos in the native editor play where they are, as the page's <video
// controls> does: a video of the notebook's own files or of a web address
// shows its first picture, a click plays it, and a bar along its bottom
// tells where it is and seeks. A YouTube or Bilibili video, which only
// their players play, stays a card (nativecards.go) that opens its page.
//
// The text draws the video's box; the picture and its controls are an
// element laid over the box, as the tables' are (tablePointers), at the
// place the box was drawn relative to the text's box, which scrolling
// does not change.

// VideoFiles is the FilesAPI that gives the path of a stored video,
// fetched first if it is not on this Mac.
type VideoFiles interface {
	VideoPath(ctx context.Context, file string) (string, error)
}

// videoSpot is a video block: what it plays, and its player once opened.
type videoSpot struct {
	src, file string  // the web address it plays, or the stored file
	ratio     float32 // its height to its width
	rect      ui.Rect // its box as drawn last, in window DIPs
	drawn     bool
	player    *ui.VideoPlayer
	opening   bool
	sized     bool   // its ratio is the player's
	err       string // why it does not play
}

// nativeVideoBarH is the height of the bar along a video's bottom.
const nativeVideoBarH = 36

// videoTrackX is where the bar's track starts: its padding, the icon, the
// time and the gaps between.
const videoTrackX = 12 + 16 + 10 + 96 + 10

// nativeVideoMaxH is as tall as a video shows: a portrait one is narrower.
const nativeVideoMaxH = 560

// nativeVideo gives a video block that plays here its box, and reports
// whether it does: false for a YouTube or Bilibili one.
func (a *App) nativeVideo(nd *nativeDoc, att *richtext.Attachment, raw json.RawMessage) bool {
	if nd.videos[att] != nil {
		return true
	}
	var n struct {
		Attrs struct {
			Src, File, Embed, Name string
			Width, Height          float64
		} `json:"attrs"`
	}
	_ = json.Unmarshal(raw, &n)
	at := n.Attrs
	web := strings.HasPrefix(at.Src, "https://") || strings.HasPrefix(at.Src, "http://")
	if at.Embed != "" || !web && at.File == "" {
		return false
	}
	v := &videoSpot{file: at.File, ratio: 9.0 / 16}
	if web {
		v.src, v.file = at.Src, ""
	}
	if at.Width > 0 && at.Height > 0 {
		v.ratio = float32(at.Height / at.Width)
	}
	if nd.videos == nil {
		nd.videos = map[*richtext.Attachment]*videoSpot{}
	}
	nd.videos[att] = v
	att.Name = at.Name
	if att.Name == "" {
		att.Name = "视频"
	}
	att.Width, att.Height = videoSize(a.blockW(nd), v.ratio)
	att.Draw = func(pt *ui.Painter, r ui.Rect) {
		v.rect, v.drawn = r, true
		a.noteRoom(nd, att, r)
		pt.Fill(r, ui.RGB(0, 0, 0), Radius)
	}
	nd.spansGen++
	return true
}

// videoSize is the box of a video of ratio in a column of w.
func videoSize(w, ratio float32) (float32, float32) {
	h := w * ratio
	if h > nativeVideoMaxH {
		h = nativeVideoMaxH
		w = h / ratio
	}
	return w, h
}

// closeVideos stops the document's videos, and their sound.
func (nd *nativeDoc) closeVideos() {
	for _, v := range nd.videos {
		if v.player != nil {
			v.player.Close()
			v.player = nil
		}
	}
	nd.videos = nil
}

// openVideo opens the player of v, which holds at its first picture until
// it is clicked; a stored file is looked for, or fetched, away from the
// window first.
func (a *App) openVideo(v *videoSpot) {
	if v.player != nil || v.opening || v.err != "" {
		return
	}
	v.opening = true
	done := func(p *ui.VideoPlayer, err error) {
		v.opening = false
		switch {
		case err != nil:
			v.err = err.Error()
		default:
			p.Pause()
			v.player = p
		}
		a.Invalidate()
	}
	if v.src != "" {
		done(video.OpenURL(v.src))
		return
	}
	files, _ := a.filesAPI().(VideoFiles)
	if files == nil {
		done(nil, fmt.Errorf("视频文件不可用"))
		return
	}
	file := v.file
	go func() {
		path, err := files.VideoPath(context.Background(), file)
		a.Update(func() {
			if err != nil {
				done(nil, err)
				return
			}
			done(video.Open(path))
		})
	}()
}

// videoOverlays lays each video's picture and controls over its box in
// box, the text's; menu is the text's context menu, opened at the video.
func (a *App) videoOverlays(c *ui.Context, nd *nativeDoc, box ui.Element, menu func(*ui.Menu)) {
	if len(nd.videos) == 0 {
		return
	}
	origin := box.Bounds()
	for att, v := range nd.videos {
		if !v.drawn {
			continue
		}
		a.openVideo(v)
		pl := v.player
		if pl != nil && !v.sized && pl.Ready() {
			// The player knows the video's real shape: the box takes it.
			if w, h := pl.Size(); w > 0 && h > 0 {
				v.ratio, v.sized = float32(h)/float32(w), true
				att.Width, att.Height = videoSize(nd.roomFor(att, a.blockW(nd)), v.ratio)
				nd.spansGen++
				a.Invalidate()
			}
		}
		if pl != nil && v.err == "" && pl.Err() != nil {
			v.err = pl.Err().Error()
		}
		r := v.rect
		ov := ui.Box(c.Key(att)).Absolute().Left(r.X - origin.X).Top(r.Y - origin.Y).Width(r.W).Height(r.H).
			Radius(Radius).Clip().Cursor(ui.CursorPointer).Label(att.Name)
		px, py, over := ov.PointerPosition()
		started := pl != nil && (pl.Playing() || pl.Position() > 0)
		showBar := pl != nil && started && (over || !pl.Playing())
		if ov.Clicked() && v.err == "" {
			switch {
			case pl == nil:
			case showBar && py >= r.H-nativeVideoBarH && pl.Duration() > 0:
				// The bar seeks to where it was clicked along its track.
				left, right := float32(videoTrackX), r.W-12
				if f := (px - left) / max(right-left, 1); f >= 0 && f <= 1 {
					pl.Seek(time.Duration(float64(f) * float64(pl.Duration())))
				} else if px < left {
					toggleVideo(pl)
				}
			default:
				toggleVideo(pl)
			}
		}
		if menu != nil {
			ov.ContextMenu(func(m *ui.Menu) {
				if i := attachmentAt(nd.rt.Text(), att); i >= 0 {
					nd.rt.SetSelection(i, i)
				}
				menu(m)
			})
		}
		ov.Children(func() {
			if pl != nil {
				ui.Video(c.Key("picture"), pl).Fill().Fit(ui.Contain).Label(att.Name)
			}
			switch {
			case v.err != "":
				ui.Column(c.Key("err")).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(6).Padding(0, 24).Children(func() {
					ui.Icon(c, Icon("film")).Size(20, 20).TextColor(ui.RGB(255, 255, 255).Alpha(0.6))
					ui.Text(c, "视频无法播放："+v.err).FontSize(FsSm).TextColor(ui.RGB(255, 255, 255).Alpha(0.7)).MaxLines(2)
				})
			case pl == nil || !started:
				// Its first picture, and a button over it that plays it.
				ui.Box(c.Key("play")).Absolute().Left(r.W/2 - 26).Top(r.H/2 - 26).Width(52).Height(52).Radius(26).
					Background(ui.RGB(0, 0, 0).Alpha(0.55)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if pl == nil {
						ui.Spinner(c).Size(18, 18)
					} else {
						ui.Icon(c, Icon("play")).Size(22, 22).TextColor(ui.RGB(255, 255, 255)).Margin(0, 0, 0, 3)
					}
				})
			}
			if showBar {
				videoBar(c, pl, r.W)
			}
		})
	}
}

// toggleVideo plays a video paused, or pauses one playing.
func toggleVideo(pl *ui.VideoPlayer) {
	if pl.Playing() {
		pl.Pause()
	} else {
		pl.Play()
	}
}

// videoBar is the bar along a video's bottom: playing or paused, where it
// is of how long, and a track of that, which a click on seeks.
func videoBar(c *ui.Context, pl *ui.VideoPlayer, w float32) {
	white := ui.RGB(255, 255, 255)
	pos, dur := pl.Position(), pl.Duration()
	ui.Row(c.Key("bar")).Absolute().Left(0).Right(0).Bottom(0).Height(nativeVideoBarH).Padding(0, 12).Gap(10).
		AlignItems(ui.Center).Background(ui.RGB(0, 0, 0).Alpha(0.45)).Children(func() {
		icon := "play"
		if pl.Playing() {
			icon = "pause"
		}
		ui.Icon(c, Icon(icon)).Size(16, 16).TextColor(white).Shrink(0)
		ui.Text(c, clock(pos)+" / "+clock(dur)).FontSize(FsSm).TextColor(white.Alpha(0.85)).Width(96).Shrink(0).FontFeatures("tnum")
		ui.Box(c.Key("track")).Grow(1).Height(4).Radius(2).Background(white.Alpha(0.3)).Children(func() {
			f := float32(0)
			if dur > 0 {
				f = min(1, float32(pos)/float32(dur))
			}
			ui.Box(c.Key("done")).Absolute().Left(0).Top(0).Bottom(0).Width(max(0, w-videoTrackX-12) * f).Radius(2).Background(white)
		})
	})
}

// clock is 1:05, or 1:02:05.
func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
