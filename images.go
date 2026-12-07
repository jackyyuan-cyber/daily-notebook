package main

import (
	"context"
	"os"

	"daily-notebook/gui"

	"github.com/egoist/mygo"
)

// Images is what the native editor's pictures need outside the window:
// the system's panels to pick pictures and to save one, and a web
// picture's bytes, to copy or save it.
type Images struct{}

var _ gui.ImagesAPI = Images{}

// Pick asks for pictures to put in a note; none when cancelled.
func (Images) Pick(ctx context.Context) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:   mygo.CallerWindow(ctx),
		Title:    "选择图片",
		Filters:  []mygo.FileFilter{{Name: "图片", MIMETypes: []string{"image/*"}}},
		Multiple: true,
	})
}

// Save asks where to save a picture and writes it there. It returns the
// chosen path, or "" when cancelled.
func (Images) Save(ctx context.Context, name string, data []byte) (string, error) {
	dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       "另存为",
		DefaultPath: safeName(name, "图片"),
	})
	if err != nil || dst == "" {
		return "", err
	}
	return dst, os.WriteFile(dst, data, 0o644)
}

// Fetch downloads a web picture.
func (Images) Fetch(ctx context.Context, url string) (string, []byte, error) {
	img, err := Web{}.Image(ctx, url)
	return img.Mime, img.Data, err
}
