//go:build darwin && !ios

package main

// The window's buttons, kept where WindowOptions.TrafficLightPosition puts
// them.
//
// AppKit lays the title bar out whenever it sees fit, which puts the three
// buttons back 7pt in, in a title bar of 28. MyGo moves them again after the
// times it knows of (a resize, a new title, another appearance, leaving full
// screen), and AppKit has others: the buttons were found in the corner of
// the window, over the search field's card, every now and then. So this
// watches the buttons themselves: a frame of theirs that AppKit changes is
// put back in the same call, before the window draws, and every pass of the
// event loop checks them once more, as AppKit may also make the title bar's
// views anew.

import (
	"log"
	"os"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type nsPoint struct{ X, Y float64 }

type nsSize struct{ W, H float64 }

type nsRect struct {
	Origin nsPoint
	Size   nsSize
}

// lightsWatch is a window whose buttons are kept in place.
type lightsWatch struct {
	win objc.ID
	at  nsPoint // the close button's top left corner, from the window's
	// gap is what AppKit leaves from one button's left edge to the next's,
	// read while they are laid out, as halfway through a layout of AppKit's
	// they are not.
	gap float64
	// The views whose frames are watched: the title bar's container and the
	// buttons, as they are now.
	views [4]objc.ID
	// placing is set while the buttons are moved here, which tells of their
	// frames as AppKit's moves do.
	placing bool
	// leaving is set while the window leaves full screen, when the title
	// bar is on its way back from the window full screen showed it in.
	leaving bool
}

var (
	lights        = map[objc.ID]*lightsWatch{} // by NSWindow; the main thread's
	lightsObj     objc.ID                      // the observer of them all
	lightsVerbose = os.Getenv("DN_LIGHTS_LOG") != ""

	msgSetRect  func(obj objc.ID, sel objc.SEL, r nsRect)
	msgSetPoint func(obj objc.ID, sel objc.SEL, p nsPoint)

	selStandardButton = objc.RegisterName("standardWindowButton:")
	selSuperview      = objc.RegisterName("superview")
	selWindow         = objc.RegisterName("window")
	selFrame          = objc.RegisterName("frame")
	selSetFrame       = objc.RegisterName("setFrame:")
	selSetFrameOrigin = objc.RegisterName("setFrameOrigin:")
	selStyleMask      = objc.RegisterName("styleMask")
	selObject         = objc.RegisterName("object")
	selPostsFrame     = objc.RegisterName("setPostsFrameChangedNotifications:")
	selAddObserver    = objc.RegisterName("addObserver:selector:name:object:")
	selRemoveObserver = objc.RegisterName("removeObserver:name:object:")
	selDefaultCenter  = objc.RegisterName("defaultCenter")
	selViewMoved      = objc.RegisterName("dnViewMoved:")
	selWinUpdated     = objc.RegisterName("dnWindowUpdated:")
	selWinClosing     = objc.RegisterName("dnWindowClosing:")
	selWillLeave      = objc.RegisterName("dnWillLeaveFullScreen:")
	selDidLeave       = objc.RegisterName("dnDidLeaveFullScreen:")
)

const nsFullScreen = 1 << 14 // NSWindowStyleMaskFullScreen

// keepTrafficLights keeps w's buttons with the close button's top left
// corner at, the TrafficLightPosition the window was made with, until the
// window closes.
func keepTrafficLights(w *mygo.Window, at mygo.Point) {
	mygo.RunOnMain(func() {
		win := objc.ID(w.NativeHandle())
		if win == 0 || lights[win] != nil || !lightsObserver() {
			return
		}
		lw := &lightsWatch{win: win, at: nsPoint{float64(at.X), float64(at.Y)}}
		closeBtn, mini := win.Send(selStandardButton, 0), win.Send(selStandardButton, 1)
		if closeBtn == 0 || mini == 0 {
			return
		}
		lw.gap = objc.Send[nsRect](mini, selFrame).Origin.X - objc.Send[nsRect](closeBtn, selFrame).Origin.X
		if lw.gap <= 0 {
			return
		}
		lights[win] = lw
		center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(selDefaultCenter)
		for sel, name := range map[objc.SEL]string{
			selWinUpdated: "NSWindowDidUpdateNotification",
			selWinClosing: "NSWindowWillCloseNotification",
			selWillLeave:  "NSWindowWillExitFullScreenNotification",
			selDidLeave:   "NSWindowDidExitFullScreenNotification",
		} {
			center.Send(selAddObserver, lightsObj, sel, appKitName(name), win)
		}
		lw.place("opened")
		if lightsVerbose {
			log.Printf("traffic lights: watching, %.0fpt from one to the next", lw.gap)
		}
	})
}

// lightsObserver makes the object the notifications go to, once, and
// reports whether there is one.
func lightsObserver() bool {
	if lightsObj != 0 {
		return true
	}
	// objc_msgSend as the functions that pass a rectangle and a point,
	// which the variadic Send does not.
	libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		log.Printf("traffic lights: %v", err)
		return false
	}
	msgSend, err := purego.Dlsym(libObjC, "objc_msgSend")
	if err != nil {
		log.Printf("traffic lights: %v", err)
		return false
	}
	purego.RegisterFunc(&msgSetRect, msgSend)
	purego.RegisterFunc(&msgSetPoint, msgSend)
	watchOf := func(note objc.ID) *lightsWatch { return lights[note.Send(selObject)] }
	class, err := objc.RegisterClass("DNTrafficLights", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: selViewMoved, Fn: func(_ objc.ID, _ objc.SEL, note objc.ID) {
			// The view's window is the one full screen shows the title bar
			// in while it has it: not a window watched.
			if lw := lights[note.Send(selObject).Send(selWindow)]; lw != nil {
				lw.place("moved")
			}
		}},
		{Cmd: selWinUpdated, Fn: func(_ objc.ID, _ objc.SEL, note objc.ID) {
			if lw := watchOf(note); lw != nil {
				lw.place("found")
			}
		}},
		{Cmd: selWillLeave, Fn: func(_ objc.ID, _ objc.SEL, note objc.ID) {
			if lw := watchOf(note); lw != nil {
				lw.leaving = true
			}
		}},
		{Cmd: selDidLeave, Fn: func(_ objc.ID, _ objc.SEL, note objc.ID) {
			if lw := watchOf(note); lw != nil {
				lw.leaving = false
				lw.place("left full screen")
			}
		}},
		{Cmd: selWinClosing, Fn: func(_ objc.ID, _ objc.SEL, note objc.ID) {
			if lw := watchOf(note); lw != nil {
				lw.watch([4]objc.ID{})
				delete(lights, lw.win)
				objc.ID(objc.GetClass("NSNotificationCenter")).Send(selDefaultCenter).Send(selRemoveObserver, lightsObj, objc.ID(0), lw.win)
			}
		}},
	})
	if err != nil {
		log.Printf("traffic lights: %v", err)
		return false
	}
	lightsObj = objc.ID(class).Send(objc.RegisterName("new"))
	return lightsObj != 0
}

// appKitName is a notification's name, an NSString: each of AppKit's
// constants holds its own name.
func appKitName(name string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), name)
}

// watch has the frames of views, and no longer those watched before, tell
// when they change.
func (lw *lightsWatch) watch(views [4]objc.ID) {
	if views == lw.views {
		return
	}
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(selDefaultCenter)
	name := appKitName("NSViewFrameDidChangeNotification")
	for _, v := range lw.views {
		if v != 0 {
			center.Send(selRemoveObserver, lightsObj, name, v)
		}
	}
	for _, v := range views {
		if v != 0 {
			v.Send(selPostsFrame, true)
			center.Send(selAddObserver, lightsObj, selViewMoved, name, v)
		}
	}
	lw.views = views
}

// place puts the title bar's container and the buttons where MyGo's
// layoutTrafficLights puts them, when they are elsewhere: the close button
// at lw.at, the others after it, in a title bar that leaves as much room
// below them as above.
func (lw *lightsWatch) place(why string) {
	if lw.placing || lw.leaving {
		return
	}
	if mask := uintptr(lw.win.Send(selStyleMask)); mask&nsFullScreen != 0 {
		return // full screen hides them
	}
	var btns [3]objc.ID
	for i := range btns {
		if btns[i] = lw.win.Send(selStandardButton, i); btns[i] == 0 {
			return
		}
	}
	container := btns[0].Send(selSuperview).Send(selSuperview)
	if container == 0 || container.Send(selWindow) != lw.win {
		return // in the window of full screen's, on its way there or back
	}
	lw.placing = true
	defer func() { lw.placing = false }()
	lw.watch([4]objc.ID{container, btns[0], btns[1], btns[2]})

	moved := false
	height := objc.Send[nsRect](btns[0], selFrame).Size.H + 2*lw.at.Y
	cf := objc.Send[nsRect](container, selFrame)
	if y := objc.Send[nsRect](lw.win, selFrame).Size.H - height; differ(cf.Size.H, height) || differ(cf.Origin.Y, y) {
		cf.Size.H, cf.Origin.Y = height, y
		msgSetRect(container, selSetFrame, cf)
		moved = true
	}
	for i, b := range btns {
		want := nsPoint{lw.at.X + float64(i)*lw.gap, lw.at.Y}
		if at := objc.Send[nsRect](b, selFrame).Origin; differ(at.X, want.X) || differ(at.Y, want.Y) {
			msgSetPoint(b, selSetFrameOrigin, want)
			moved = true
		}
	}
	if moved && lightsVerbose {
		log.Printf("traffic lights: put back (%s)", why)
	}
}

func differ(a, b float64) bool { return a-b > 0.01 || b-a > 0.01 }
