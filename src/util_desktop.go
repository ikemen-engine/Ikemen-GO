//go:build !raw && !android && !ios && !js

package main

import (
	"fmt"
	"io"
	"os"

	findfont "github.com/flopp/go-findfont"
	"github.com/sqweek/dialog"
)

// Log writer implementation
func NewLogWriter() io.Writer {
	return os.Stderr
}

// Message box implementation
func ShowInfoDialog(message, title string) {
	dialog.Message("%s", message).Title(title).Info()
}

func ShowErrorDialog(message string) {
	dialog.Message("%s", message).Title("I.K.E.M.E.N Error").Error()
}

// Returns true if the user chose to retry
func ShowRetryDialog(message string) bool {
	return dialog.Message("%s", message).Title("I.K.E.M.E.N RetryLoadOnError").YesNo()
}

// TTF font loading
func LoadFntTtf(f *Fnt, fontfile string, filename string, height int32) {
	// Search in local directory
	fileDir := SearchFile(filename, []string{fontfile, sys.motif.Def, "", "data/"}, "font/")
	// Search in system directory
	fp := fileDir
	if fp = FileExist(fp); len(fp) == 0 {
		var err error
		fileDir, err = findfont.Find(fileDir)
		if err != nil {
			panic(fmt.Errorf("failed to find ttf font %v: %w", fileDir, err))
		}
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
	f.ttf = ttf.(Font)

	// Create Ttf dummy palettes
	f.palettes = make([][256]uint32, 1)
	for i := 0; i < 256; i++ {
		f.palettes[0][i] = 0
	}
}

func selectRenderer(cfgVal string) (Renderer, FontRenderer) {
	var gfx Renderer
	var gfxFont FontRenderer

	// Now we proceed to init the render.
	switch cfgVal {
	case "OpenGL 3.3":
		gfx = &Renderer_GL33{}
		gfxFont = &FontRenderer_GL33{}
	case "Vulkan 1.3":
		gfx = &Renderer_VK{}
		gfxFont = &FontRenderer_VK{}
	default:
		fmt.Printf("Error: Invalid RenderMode '%s'. Defaulting to OpenGL 3.3.\n", cfgVal)
		gfx = &Renderer_GL33{}
		gfxFont = &FontRenderer_GL33{}
	}

	return gfx, gfxFont
}

func Logcat(s string) {
	fmt.Println(s)
}
