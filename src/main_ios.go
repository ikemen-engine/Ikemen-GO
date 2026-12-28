//go:build ios

package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/veandco/go-sdl2/sdl"
)

func platformInit() bool {
	Logcat("Inside realMain...")
	runtime.LockOSThread()
	if sys.baseDir == "" {
		panic("FATAL: iOS baseDir not set")
	}
	Logcat("sys.baseDir is: " + sys.baseDir)

	if err := os.Chdir(sys.baseDir); err != nil {
		Logcat(fmt.Sprintf("LOG: CHDIR FAILED: %v\n", err))
		// Don't panic yet, let's see if we can continue
	} else {
		Logcat("LOG: CHDIR SUCCESSFUL")
	}

	// Set the orientation hints (all must be supported)
	setOrientationHints()

	// Init SDL NOW
	if err := sdl.Init(sdl.INIT_AUDIO | sdl.INIT_VIDEO | sdl.INIT_EVENTS | sdl.INIT_TIMER | sdl.INIT_JOYSTICK | sdl.INIT_GAMECONTROLLER); err != nil {
		Logcat("LOG: SDL Init Failed: " + err.Error())
		return false
	}
	Logcat("LOG: SDL Init SUCCESS")
	return true
}

func platformInitSubSystems() {}
