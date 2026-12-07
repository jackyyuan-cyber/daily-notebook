package sharerender

// Golden tests against the TypeScript renderer: testdata/golden/*.json hold
// what src/share/render.ts produced for the inputs in testdata/cases.json
// (regenerate with `TZ=UTC bun internal/sharerender/testdata/gen.ts`).
//
// Pages must match byte for byte, with one intentional difference: code
// block highlighting. render.ts used highlight.js; Highlight is a smaller
// tokenizer, so inside <pre><code> only the text (spans removed) has to be
// the same.

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

type golden struct {
	Note struct {
		Title       string  `json:"title"`
		Kind        string  `json:"kind"`
		JournalDate *string `json:"journal_date"`
		Content     string  `json:"content"`
		UpdatedAt   int64   `json:"updated_at"`
	} `json:"note"`
	Slug        string `json:"slug"`
	Attachments map[string]struct {
		Mime string `json:"mime"`
		Data string `json:"data"`
	} `json:"attachments"`
	HTML     string     `json:"html"`
	Files    []WireFile `json:"files"`
	Warnings []string   `json:"warnings"`
}

var (
	codeBlockRE = regexp.MustCompile(`(?s)(<pre(?: data-lang="[^"]*")?><code>)(.*?)(</code></pre>)`)
	spanTagRE   = regexp.MustCompile(`<span class="[^"]*">|</span>`)
)

// stripHighlight removes highlighting spans inside code blocks.
func stripHighlight(html string) string {
	return codeBlockRE.ReplaceAllStringFunc(html, func(m string) string {
		p := codeBlockRE.FindStringSubmatch(m)
		return p[1] + spanTagRE.ReplaceAllString(p[2], "") + p[3]
	})
}

func firstDiff(t *testing.T, got, want string) {
	t.Helper()
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	lo := max(0, i-120)
	t.Errorf("differs at byte %d:\n got …%s…\nwant …%s…", i, got[lo:min(len(got), i+120)], want[lo:min(len(want), i+120)])
}

func TestGolden(t *testing.T) {
	paths, _ := filepath.Glob("testdata/golden/*.json")
	if len(paths) < 2 {
		t.Fatal("no golden files")
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		if name == "hrefs" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var g golden
			if err := json.Unmarshal(raw, &g); err != nil {
				t.Fatal(err)
			}
			n := Note{Title: g.Note.Title, Kind: g.Note.Kind, Content: g.Note.Content, UpdatedAt: g.Note.UpdatedAt}
			if g.Note.JournalDate != nil {
				n.JournalDate = *g.Note.JournalDate
			}
			res, err := Render(n, g.Slug, Options{
				Location: time.UTC,
				Attachment: func(id string) (*Attachment, error) {
					a, ok := g.Attachments[id]
					if !ok {
						return nil, nil
					}
					data, err := base64.StdEncoding.DecodeString(a.Data)
					return &Attachment{Mime: a.Mime, Data: data}, err
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			got, want := res.HTML, g.HTML
			if got != want {
				gb, wb := codeBlockRE.FindAllString(got, -1), codeBlockRE.FindAllString(want, -1)
				same := 0
				for i := range min(len(gb), len(wb)) {
					if gb[i] == wb[i] {
						same++
					}
				}
				t.Logf("%d of %d code blocks highlighted as highlight.js does", same, len(wb))
				got, want = stripHighlight(got), stripHighlight(want)
			}
			if got != want {
				firstDiff(t, got, want)
			}
			if files := WireFiles(res.Files); !reflect.DeepEqual(files, g.Files) && (len(files) > 0 || len(g.Files) > 0) {
				t.Errorf("files:\n got %+v\nwant %+v", files, g.Files)
			}
			if !reflect.DeepEqual(res.Warnings, g.Warnings) && (len(res.Warnings) > 0 || len(g.Warnings) > 0) {
				t.Errorf("warnings: got %q, want %q", res.Warnings, g.Warnings)
			}
		})
	}
}

func TestGoldenHrefs(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden/hrefs.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]*string
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got, ok := SafeHref(*c[0])
		switch {
		case c[1] == nil && ok:
			t.Errorf("SafeHref(%q) = %q, want refused", *c[0], got)
		case c[1] != nil && (!ok || got != *c[1]):
			t.Errorf("SafeHref(%q) = %q %v, want %q", *c[0], got, ok, *c[1])
		}
	}
}
