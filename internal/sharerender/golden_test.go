package sharerender

// Golden tests against the TypeScript renderer: testdata/golden/*.json hold
// what src/share/render.ts produced for the inputs in testdata/cases.json
// (regenerate with `TZ=UTC bun internal/sharerender/testdata/gen.ts`).
//
// Pages must match byte for byte, with one intentional difference: code
// block highlighting. render.ts used highlight.js; Highlight is a smaller
// tokenizer, so inside <pre><code> only the text (spans removed) has to be
// the same.
//
// render.ts is gone, and what came after it has no TypeScript to compare
// with: the stylesheet's later rules were added to the golden pages by hand,
// and the cases in goCases (Mermaid diagrams) are this renderer's own
// output, read through once and kept from changing unnoticed. Write them
// again with `go test ./internal/sharerender -run TestGolden -update`.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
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
	// Charts are the diagrams the page's Mermaid code draws, by code: the
	// light look's and the dark one's. Code not here describes no diagram.
	Charts   map[string]goldenChart `json:"charts,omitempty"`
	HTML     string                 `json:"html"`
	Files    []WireFile             `json:"files"`
	Warnings []string               `json:"warnings"`
}

type goldenChart struct {
	Light goldenPic `json:"light"`
	Dark  goldenPic `json:"dark"`
}

type goldenPic struct {
	PNG    string  `json:"png"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// goCases are the cases of testdata/cases.json made after render.ts.
var goCases = []string{"mermaid"}

var update = flag.Bool("update", false, "write the golden files of goCases from this renderer")

func (g *golden) options() Options {
	return Options{
		Location: time.UTC,
		Attachment: func(id string) (*Attachment, error) {
			a, ok := g.Attachments[id]
			if !ok {
				return nil, nil
			}
			data, err := base64.StdEncoding.DecodeString(a.Data)
			return &Attachment{Mime: a.Mime, Data: data}, err
		},
		Chart: func(code string, dark bool) (*Chart, error) {
			c, ok := g.Charts[code]
			if !ok {
				return nil, nil
			}
			pic := c.Light
			if dark {
				pic = c.Dark
			}
			data, err := base64.StdEncoding.DecodeString(pic.PNG)
			return &Chart{PNG: data, Width: pic.Width, Height: pic.Height}, err
		},
	}
}

// writeGoCases renders goCases from cases.json into their golden files.
func writeGoCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Attachments json.RawMessage        `json:"attachments"`
		Charts      map[string]goldenChart `json:"charts"`
		Cases       []struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
			Note struct {
				Title       string          `json:"title"`
				Kind        string          `json:"kind"`
				JournalDate *string         `json:"journal_date"`
				UpdatedAt   int64           `json:"updated_at"`
				Doc         json.RawMessage `json:"doc"`
			} `json:"note"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	for _, c := range spec.Cases {
		if !slices.Contains(goCases, c.Name) {
			continue
		}
		var g golden
		if err := json.Unmarshal(spec.Attachments, &g.Attachments); err != nil {
			t.Fatal(err)
		}
		var doc bytes.Buffer
		if err := json.Compact(&doc, c.Note.Doc); err != nil {
			t.Fatal(err)
		}
		g.Note.Title, g.Note.Kind, g.Note.JournalDate, g.Note.UpdatedAt = c.Note.Title, c.Note.Kind, c.Note.JournalDate, c.Note.UpdatedAt
		g.Note.Content = doc.String()
		if g.Note.Kind == "" {
			g.Note.Kind = "note"
		}
		if g.Slug = c.Slug; g.Slug == "" {
			g.Slug = "AbCdEfGhIjKlMnOpQrStUv"
		}
		g.Charts = spec.Charts
		n := Note{Title: g.Note.Title, Kind: g.Note.Kind, Content: g.Note.Content, UpdatedAt: g.Note.UpdatedAt}
		if g.Note.JournalDate != nil {
			n.JournalDate = *g.Note.JournalDate
		}
		res, err := Render(n, g.Slug, g.options())
		if err != nil {
			t.Fatal(err)
		}
		g.HTML, g.Files, g.Warnings = res.HTML, WireFiles(res.Files), res.Warnings
		if g.Warnings == nil {
			g.Warnings = []string{}
		}
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(g); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("testdata/golden", c.Name+".json"), out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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
	if *update {
		writeGoCases(t)
	}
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
			res, err := Render(n, g.Slug, g.options())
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
