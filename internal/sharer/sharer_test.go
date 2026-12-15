package sharer

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/internal/sharerender"
	"daily-notebook/internal/store"
)

type published struct {
	slug, html string
	files      []sharerender.WireFile
}

type fakeServer struct {
	mu          sync.Mutex
	url         string
	connected   bool
	pages       map[string]published
	log         []string
	active      int
	maxActive   int
	delay       time.Duration
	unpublished []string
	err         error
}

func newFakeServer() *fakeServer {
	return &fakeServer{url: "https://share.example.com", connected: true, pages: map[string]published{}}
}

func (f *fakeServer) Settings() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Settings{URL: f.url, Connected: f.connected}
}

func (f *fakeServer) Connect(url, token string) (Settings, error) {
	f.mu.Lock()
	f.url, f.connected = url, token != ""
	f.mu.Unlock()
	return f.Settings(), nil
}

func (f *fakeServer) Disconnect() error {
	f.mu.Lock()
	f.connected = false
	f.mu.Unlock()
	return nil
}

func (f *fakeServer) Publish(slug, html string, files []sharerender.WireFile) (string, error) {
	f.mu.Lock()
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	err, delay := f.err, f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
	if err != nil {
		return "", err
	}
	f.pages[slug] = published{slug, html, files}
	f.log = append(f.log, "publish:"+slug)
	return f.url + "/s/" + slug, nil
}

func (f *fakeServer) Unpublish(slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pages, slug)
	f.unpublished = append(f.unpublished, slug)
	f.log = append(f.log, "unpublish:"+slug)
	return nil
}

func (f *fakeServer) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, l := range f.log {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

type harness struct {
	t      *testing.T
	st     *store.Store
	server *fakeServer
	svc    *Service
	have   map[string]bool
	asked  []string
	mu     sync.Mutex
}

func newHarness(t *testing.T, tweak func(*Config)) *harness {
	st, err := store.OpenIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := &harness{t: t, st: st, server: newFakeServer(), have: map[string]bool{}}
	cfg := Config{
		Store:  st,
		Server: h.server,
		Ensure: func(f string) bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.asked = append(h.asked, f)
			return h.have[f]
		},
		Location: time.UTC,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	h.svc = New(cfg)
	t.Cleanup(h.svc.Stop)
	return h
}

func (h *harness) note(title, content string) string {
	h.t.Helper()
	id, err := h.st.CreateNote(store.NewNote{Title: title})
	if err != nil {
		h.t.Fatal(err)
	}
	if content != "" {
		if err := h.st.SaveNoteContent(id, store.NoteContentPatch{Content: content, Plain: "x"}); err != nil {
			h.t.Fatal(err)
		}
	}
	return id
}

func (h *harness) share(id string) *store.Share {
	h.t.Helper()
	s, err := h.st.GetShare(id)
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

const doc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}`

func TestPublishSavesTheShareAndReusesItsLink(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Plan", doc)
	url, warnings, err := h.svc.Publish(id)
	if err != nil {
		t.Fatal(err)
	}
	sh := h.share(id)
	if sh == nil || sh.Public != 1 || len(sh.Slug) != 22 {
		t.Fatalf("%+v", sh)
	}
	if url != "https://share.example.com/s/"+sh.Slug || len(warnings) != 0 {
		t.Fatal(url, warnings)
	}
	if h.svc.URL(sh.Slug) != url {
		t.Fatal(h.svc.URL(sh.Slug))
	}
	n, _ := h.st.GetNote(id)
	if sh.PublishedAt == nil || *sh.PublishedAt != n.UpdatedAt {
		t.Fatalf("published_at %v, note %d", sh.PublishedAt, n.UpdatedAt)
	}
	page := h.server.pages[sh.Slug]
	if !strings.Contains(page.html, "Hello") || !strings.Contains(page.html, `<base href="/s/`+sh.Slug+`/">`) {
		t.Fatal(page.html)
	}
	// Publishing again updates the same page.
	url2, _, err := h.svc.Publish(id)
	if err != nil || url2 != url || h.server.count("publish:") != 2 {
		t.Fatal(url2, err, h.server.log)
	}
}

func TestPublishSendsImagesAndChecksMedia(t *testing.T) {
	h := newHarness(t, nil)
	img, err := h.st.SaveAttachment(store.AttachmentInput{Mime: "image/png", Data: []byte{1, 2, 3}, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	id := h.note("Media", `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"`+img+`"}},{"type":"video","attrs":{"file":"clip.mp4"}}]}`)
	if _, _, err := h.svc.Publish(id); err == nil || !strings.Contains(err.Error(), "有 1 个文件不在这台 Mac 上") {
		t.Fatal(err)
	}
	if h.server.count("publish:") != 0 || h.share(id) != nil {
		t.Fatal("published without the video")
	}
	h.have["clip.mp4"] = true
	if _, _, err := h.svc.Publish(id); err != nil {
		t.Fatal(err)
	}
	page := h.server.pages[h.share(id).Slug]
	var media, data int
	for _, f := range page.files {
		if f.Media == "clip.mp4" {
			media++
		}
		if f.Data == "AQID" {
			data++
		}
	}
	if media != 1 || data != 1 {
		t.Fatalf("%+v", page.files)
	}
	if !slices.Equal(h.asked, []string{"clip.mp4", "clip.mp4"}) {
		t.Fatal(h.asked)
	}
}

func TestPublishWarnsAboutMissingImages(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Gone", `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"nope"}}]}`)
	_, warnings, err := h.svc.Publish(id)
	if err != nil || !slices.Equal(warnings, []string{sharerender.MissingImageWarning}) {
		t.Fatal(warnings, err)
	}
}

func TestPublishingADeletedNoteFails(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Bye", doc)
	if err := h.st.TrashNote(id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.svc.Publish(id); !errors.Is(err, sharerender.ErrNoteDeleted) {
		t.Fatal(err)
	}
	if _, _, err := h.svc.Publish("missing"); !errors.Is(err, sharerender.ErrNoteDeleted) {
		t.Fatal(err)
	}
}

func TestUnpublishTakesThePageDown(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Plan", doc)
	h.svc.Publish(id)
	slug := h.share(id).Slug
	if err := h.svc.Unpublish(id); err != nil {
		t.Fatal(err)
	}
	if sh := h.share(id); sh.Public != 0 || sh.Slug != slug {
		t.Fatalf("%+v", sh)
	}
	if _, ok := h.server.pages[slug]; ok {
		t.Fatal("page still up")
	}
	// A note never shared: nothing to do.
	if err := h.svc.Unpublish(h.note("Other", doc)); err != nil || h.server.count("unpublish:") != 1 {
		t.Fatal(err, h.server.log)
	}
}

func TestRotateGivesANewLink(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Plan", doc)
	old, _, _ := h.svc.Publish(id)
	oldSlug := h.share(id).Slug
	url, err := h.svc.Rotate(id)
	if err != nil {
		t.Fatal(err)
	}
	sh := h.share(id)
	if url == old || sh.Slug == oldSlug || sh.Public != 1 || url != h.svc.URL(sh.Slug) {
		t.Fatal(url, sh)
	}
	if _, ok := h.server.pages[oldSlug]; ok {
		t.Fatal("old page still up")
	}
	// Private: a new slug for later, nothing uploaded.
	h.svc.Unpublish(id)
	before := h.server.count("publish:")
	url, err = h.svc.Rotate(id)
	if err != nil || url != "" || h.server.count("publish:") != before || h.share(id).Slug == sh.Slug || h.share(id).Public != 0 {
		t.Fatal(url, err, h.share(id))
	}
	// Never shared.
	other := h.note("Other", doc)
	if url, err := h.svc.Rotate(other); err != nil || url != "" || h.share(other) == nil {
		t.Fatal(url, err)
	}
}

func TestSetAutoUpdate(t *testing.T) {
	h := newHarness(t, nil)
	id := h.note("Plan", doc)
	if err := h.svc.SetAutoUpdate(id, true); err != nil {
		t.Fatal(err)
	}
	sh := h.share(id)
	if sh.Auto != 1 || sh.Public != 0 || sh.Slug == "" {
		t.Fatalf("%+v", sh)
	}
	h.svc.SetAutoUpdate(id, false)
	if h.share(id).Auto != 0 || h.share(id).Slug != sh.Slug {
		t.Fatal(h.share(id))
	}
}

func TestReconcile(t *testing.T) {
	h := newHarness(t, nil)
	trashed := h.note("Trashed", doc)
	auto := h.note("Auto", doc)
	manual := h.note("Manual", doc)
	private := h.note("Private", doc)
	for _, id := range []string{trashed, auto, manual} {
		if _, _, err := h.svc.Publish(id); err != nil {
			t.Fatal(err)
		}
	}
	h.svc.SetAutoUpdate(auto, true)
	h.svc.SetAutoUpdate(private, true)
	h.st.TrashNote(trashed)
	h.st.TrashNote(private)
	time.Sleep(2 * time.Millisecond) // a later updated_at
	for _, id := range []string{auto, manual} {
		if err := h.st.SaveNoteContent(id, store.NoteContentPatch{Content: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Edited"}]}]}`, Plain: "Edited"}); err != nil {
			t.Fatal(err)
		}
	}
	publishes := h.server.count("publish:")
	h.svc.Reconcile()
	if sh := h.share(trashed); sh.Public != 0 || !slices.Contains(h.server.unpublished, sh.Slug) {
		t.Fatalf("trashed: %+v", sh)
	}
	if h.server.count("publish:") != publishes+1 || !strings.Contains(h.server.pages[h.share(auto).Slug].html, "Edited") {
		t.Fatal(h.server.log)
	}
	n, _ := h.st.GetNote(auto)
	if *h.share(auto).PublishedAt != n.UpdatedAt {
		t.Fatal("published_at not updated")
	}
	if strings.Contains(h.server.pages[h.share(manual).Slug].html, "Edited") {
		t.Fatal("manual note re-uploaded")
	}
	if h.share(private).Public != 0 || h.server.count("unpublish:") != 1 {
		t.Fatal(h.server.log)
	}
	// Nothing left to do.
	h.svc.Reconcile()
	if h.server.count("publish:") != publishes+1 || h.server.count("unpublish:") != 1 {
		t.Fatal(h.server.log)
	}
	// Not connected: no calls.
	h.server.Disconnect()
	h.st.SaveNoteContent(auto, store.NoteContentPatch{Content: doc, Plain: "again"})
	h.svc.Reconcile()
	if h.server.count("publish:") != publishes+1 {
		t.Fatal(h.server.log)
	}
}

const chartDoc = `{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"graph TD; A-->B"}]}]}`

func TestDiagramsAreDrawnOrWaitedFor(t *testing.T) {
	var mu sync.Mutex
	page := true // the editor page is there
	h := newHarness(t, func(c *Config) {
		c.Chart = func(code string, dark bool) (*sharerender.Chart, error) {
			mu.Lock()
			defer mu.Unlock()
			if !page {
				return nil, errors.New("no editor page")
			}
			return &sharerender.Chart{PNG: fmt.Append(nil, code, dark), Width: 100, Height: 50}, nil
		}
	})
	setPage := func(on bool) {
		mu.Lock()
		page = on
		mu.Unlock()
	}
	edit := func(id, content string) {
		t.Helper()
		time.Sleep(2 * time.Millisecond) // a later updated_at
		if err := h.st.SaveNoteContent(id, store.NoteContentPatch{Content: content, Plain: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	id := h.note("Chart", chartDoc)
	_, warnings, err := h.svc.Publish(id)
	if err != nil || len(warnings) != 0 {
		t.Fatal(warnings, err)
	}
	slug := h.share(id).Slug
	if p := h.server.pages[slug]; !strings.Contains(p.html, `<figure class="chart">`) || len(p.files) != 2 {
		t.Fatalf("no diagram: %s %v", p.html, p.files)
	}
	h.svc.SetAutoUpdate(id, true)

	// The page is gone (the window closed): the automatic upload waits, and
	// the published page keeps its diagram.
	setPage(false)
	edit(id, strings.Replace(chartDoc, "A-->B", "A-->C", 1))
	publishes := h.server.count("publish:")
	was := *h.share(id).PublishedAt
	h.svc.Reconcile()
	if h.server.count("publish:") != publishes || *h.share(id).PublishedAt != was {
		t.Fatal("uploaded without its diagram", h.server.log)
	}
	// It is back: the next check uploads.
	setPage(true)
	h.svc.Reconcile()
	if p := h.server.pages[slug]; h.server.count("publish:") != publishes+1 || !strings.Contains(p.html, `<figure class="chart">`) {
		t.Fatal(h.server.log)
	}

	// Published by hand with no page: as code, and the user is told.
	setPage(false)
	if _, warnings, err = h.svc.Publish(id); err != nil || !slices.Equal(warnings, []string{sharerender.UndrawnChartWarning}) {
		t.Fatal(warnings, err)
	}
	if p := h.server.pages[slug]; strings.Contains(p.html, "<figure") || !strings.Contains(p.html, "graph TD; A--&gt;C") || len(p.files) != 0 {
		t.Fatalf("not code: %s", p.html)
	}
}

func TestOneUploadPerNoteAtATime(t *testing.T) {
	h := newHarness(t, nil)
	h.server.delay = 20 * time.Millisecond
	id := h.note("Plan", doc)
	other := h.note("Other", doc)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := h.svc.Publish(id); err != nil {
				t.Error(err)
			}
		}()
	}
	busy := false
	deadline := time.Now().Add(time.Second)
	for !busy && time.Now().Before(deadline) {
		busy = h.svc.Busy(id)
		time.Sleep(time.Millisecond)
	}
	wg.Wait()
	if !busy || h.svc.Busy(id) {
		t.Fatal("busy not reported")
	}
	if h.server.maxActive != 1 {
		t.Fatalf("%d uploads at once", h.server.maxActive)
	}
	// Different notes upload side by side.
	h.server.maxActive = 0
	wg.Add(2)
	for _, n := range []string{id, other} {
		go func() { defer wg.Done(); h.svc.Publish(n) }()
	}
	wg.Wait()
	if h.server.maxActive != 2 {
		t.Fatalf("%d uploads at once", h.server.maxActive)
	}
	if len(h.svc.queues) != 0 {
		t.Fatal("queues left behind")
	}
}

func TestBackgroundCheckAfterEditsSettle(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.StartDelay = 10 * time.Millisecond
		c.Settle = 30 * time.Millisecond
		c.AutoDelay = 10 * time.Millisecond
		c.Interval = time.Hour
	})
	id := h.note("Plan", doc)
	h.svc.Publish(id)
	h.svc.Start()
	h.svc.Start() // harmless
	h.st.TrashNote(id)
	deadline := time.Now().Add(3 * time.Second)
	for h.share(id).Public != 0 {
		if time.Now().After(deadline) {
			t.Fatal("trashed note's page still up")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestStartWaitsForAConnection(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.StartDelay = time.Millisecond; c.Settle = time.Millisecond })
	h.server.connected = false
	h.svc.Start()
	if h.svc.started {
		t.Fatal("started without a server")
	}
	if _, err := h.svc.Connect("https://x.example", "token"); err != nil {
		t.Fatal(err)
	}
	if !h.svc.started {
		t.Fatal("not started after connecting")
	}
}
