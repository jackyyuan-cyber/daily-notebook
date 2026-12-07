package sharerender

// The non-network parts of src/share/service.ts. The flow a caller runs
// to publish note id (publishNote / rotateLink / the auto-update check):
//
//  1. Flush pending saves, load the note; if it is gone or in the trash,
//     fail with ErrNoteDeleted.
//  2. slug := the share row's slug, or NewSlug() for a first publish
//     (rotateLink: always NewSlug(), after unpublishing the old slug).
//  3. res, err := Render(note, slug, Options{Attachment: <attachments row
//     by id>}).
//  4. CheckMedia(res.Files, ensure) where ensure makes sure the media file
//     is on this Mac (downloading it from sync if needed); its error is
//     the one to show.
//  5. Upload: Share.Publish(slug, res.HTML, WireFiles(res.Files)) in
//     share.go (asks the server which files it lacks, uploads those, then
//     PUTs the page with the list of file names to keep). Media files go
//     from the media folder by name, the rest as bytes.
//  6. Save the share row: slug, public = 1, published_at = note.UpdatedAt
//     (not the time of upload: Reconcile compares it with the note's).
//  7. Show each of res.Warnings to the user (publishNote does; the
//     background re-upload does not).
//
// One upload per note at a time (service.ts queued them per note id).
// Unpublishing is Share.Unpublish(slug) then public = 0 on the row.

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// ErrNoteDeleted is the error for sharing a note that is gone or in the trash.
var ErrNoteDeleted = errors.New("这篇笔记已删除，不能分享")

// NewSlug is a new page id: 128 random bits, URL-safe base64 without
// padding (22 characters), so a link cannot be guessed. The share server
// accepts ^[A-Za-z0-9_-]{16,64}$.
func NewSlug() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand does not fail on supported systems
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// PageURL is the address of a published page on the server at base (as
// Share.Settings().URL, no trailing slash).
func PageURL(base, slug string) string {
	if base == "" {
		return ""
	}
	return base + "/s/" + slug
}

// MediaNames lists the media-folder files the page sends from disk.
func MediaNames(files []File) []string {
	var out []string
	for _, f := range files {
		if f.Media != "" {
			out = append(out, f.Media)
		}
	}
	return out
}

// CheckMedia makes sure every media file the page uses is on this Mac:
// ensure is called for each and should fetch a missing one (from sync)
// and report whether it is there now. Sharing stops when any is not.
func CheckMedia(files []File, ensure func(name string) bool) error {
	lost := 0
	for _, name := range MediaNames(files) {
		if !ensure(name) {
			lost++
		}
	}
	if lost > 0 {
		return fmt.Errorf("有 %d 个文件不在这台 Mac 上，也没能从同步下载，暂时不能分享", lost)
	}
	return nil
}

// WireFile is a file as Share.Publish (share.go ShareFile) takes it: a
// media-folder name, or the bytes in standard base64.
type WireFile struct {
	Name  string `json:"name"`
	Media string `json:"media,omitempty"`
	Data  string `json:"data,omitempty"`
}

// WireFiles converts the page's files for Share.Publish.
func WireFiles(files []File) []WireFile {
	out := make([]WireFile, len(files))
	for i, f := range files {
		if f.Media != "" {
			out[i] = WireFile{Name: f.Name, Media: f.Media}
		} else {
			out[i] = WireFile{Name: f.Name, Data: base64.StdEncoding.EncodeToString(f.Data)}
		}
	}
	return out
}

// ShareRow is what the background check reads for one share (a
// repo.listShares row).
type ShareRow struct {
	Public bool
	Auto   bool
	// NoteState is "live", "deleted" (in the trash) or "missing".
	NoteState string
	// NoteUpdatedAt is the note's updated_at (0 when there is no note).
	NoteUpdatedAt int64
	// PublishedAt is the note's updated_at when it was last uploaded (0:
	// never).
	PublishedAt int64
}

// Action is what the background check does with a share.
type Action int

const (
	// Keep: nothing to do.
	Keep Action = iota
	// Unpublish: the note is gone or in the trash; take the page down.
	Unpublish
	// Republish: an auto-updating note changed since it was uploaded;
	// upload it again under the same slug.
	Republish
)

// Reconcile decides what reconcileShares did for one share. Run it over
// all shares after edits settle (service.ts: 30 s after a change, 10 s
// after start, and every 5 minutes), only while connected, one pass at a
// time, and keep going when one share fails.
func Reconcile(s ShareRow) Action {
	switch {
	case !s.Public:
		return Keep
	case s.NoteState != "live":
		return Unpublish
	case s.Auto && s.NoteUpdatedAt != 0 && s.NoteUpdatedAt > s.PublishedAt:
		return Republish
	}
	return Keep
}
