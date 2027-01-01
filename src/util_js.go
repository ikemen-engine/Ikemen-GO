//go:build js

package main

import (
	"fmt"
	"syscall/js"

	"golang.org/x/text/encoding"
)

// Runs f and reports whether it completed without a JS exception.
func jsTry(f func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	f()
	return true
}

// Value.Set lets a JavaScript exception escape Go. Value.Call makes it recoverable.
func jsTrySet(target js.Value, property string, value any) {
	jsTry(func() { js.Global().Get("Reflect").Call("set", target, property, value) })
}

func systemCodePage() encoding.Encoding { return nil }

func ShowRetryDialog(message string) bool {
	return js.Global().Call("confirm", message).Bool()
}

func ShowErrorDialog(message string) {
	js.Global().Get("console").Call("error", message)
	global := js.Global()
	if hook := global.Get("__ikemenShowError"); hook.Truthy() {
		hook.Invoke(message)
		return
	}
	if global.Get("alert").Truthy() {
		global.Call("alert", message)
	}
}

// TTF font loading (util_desktop.go minus the OS font-directory fallback)
func LoadFntTtf(f *Fnt, fontfile string, filename string, height int32) {
	// Search in local directory
	fileDir := SearchFile(filename, []string{fontfile, sys.motif.Def, "", "data/"}, "font/")
	if fp := FileExist(fileDir); len(fp) == 0 {
		panic(fmt.Errorf("failed to find ttf font %v", fileDir))
	}
	// Load ttf
	if height == -1 {
		height = int32(f.Size[1])
	} else {
		f.Size[1] = uint16(height)
	}
	ttf, err := gfxFont.LoadFont(fileDir, height, int(sys.gameWidth), int(sys.gameHeight))
	if err != nil {
		panic(fmt.Errorf("failed to load ttf font %v: %w", fileDir, err))
	}
	f.ttf = ttf

	f.palettes = make([][256]uint32, 1)
}

func selectRenderer(cfgVal string) (Renderer, FontRenderer) {
	// The browser build always renders through WebGL2.
	return &Renderer_WebGL2{}, &FontRenderer_WebGL2{}
}

func Logcat(s string) {
	fmt.Println(s)
}

// Returns the browser UI language (GOOS=js matches no
// util_<os>.go file, so the js backend provides its own implementation).
func osPreferredLanguage() string {
	navigator := js.Global().Get("navigator")
	if navigator.Truthy() {
		if lang := navigator.Get("language"); lang.Truthy() {
			return lang.String()
		}
	}
	return ""
}
