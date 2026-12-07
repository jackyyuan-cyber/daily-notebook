package main

import (
	"testing"

	"daily-notebook/gui"
)

// TestEditorPageBinds: everything main binds to the editor page can be
// bound. mygo.Bind panics on a method it cannot expose, which would stop
// the app as it starts.
func TestEditorPageBinds(t *testing.T) {
	bindEditorPage(gui.New(nil, gui.Services{}), &Cloud{}, &Media{})
}
