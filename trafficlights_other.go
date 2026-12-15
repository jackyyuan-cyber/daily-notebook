//go:build !darwin || ios

package main

import "github.com/egoist/mygo"

// keepTrafficLights is for macOS, whose windows have the buttons.
func keepTrafficLights(*mygo.Window, mygo.Point) {}
