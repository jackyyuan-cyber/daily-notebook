package main

// Wires the share flow (internal/sharer) to the share server client
// (share.go) and the media folder.

import (
	"context"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/sharer"
	"daily-notebook/internal/sharerender"
	"daily-notebook/internal/store"
)

// shareServer is Share as the service's Server.
type shareServer struct{ s *Share }

func (v shareServer) Settings() sharer.Settings {
	st := v.s.Settings()
	return sharer.Settings{URL: st.URL, Connected: st.Connected}
}

func (v shareServer) Connect(url, token string) (sharer.Settings, error) {
	st, err := v.s.Connect(url, token)
	return sharer.Settings{URL: st.URL, Connected: st.Connected}, err
}

func (v shareServer) Disconnect() error { return v.s.Disconnect() }

func (v shareServer) Publish(slug, html string, files []sharerender.WireFile) (string, error) {
	out := make([]ShareFile, len(files))
	for i, f := range files {
		out[i] = ShareFile{Name: f.Name, Media: f.Media, Data: f.Data}
	}
	return v.s.Publish(slug, html, out)
}

func (v shareServer) Unpublish(slug string) error { return v.s.Unpublish(slug) }

// startSharing makes the share service and starts keeping published pages
// in step when a server is connected.
func startSharing(app *gui.App, st *store.Store, share *Share, media *Media) *sharer.Service {
	s := sharer.New(sharer.Config{
		Store:  st,
		Server: shareServer{share},
		Ensure: func(file string) bool {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			ok, err := media.Ensure(ctx, file)
			return err == nil && ok
		},
		Flush:   func() { app.FlushEditors(3 * time.Second) },
		Changed: app.Invalidate,
		Chart: func(code string, dark bool) (*sharerender.Chart, error) {
			png, w, h, err := app.ShareChart(code, dark)
			if err != nil || png == nil {
				return nil, err
			}
			return &sharerender.Chart{PNG: png, Width: w, Height: h}, nil
		},
	})
	go s.Start() // reading the token may wait on the Keychain
	return s
}
