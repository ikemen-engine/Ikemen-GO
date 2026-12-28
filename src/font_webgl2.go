//go:build js

package main

import (
	"encoding/binary"
	"fmt"
	"image"
	colour "image/color"
	"io"
	"os"

	"github.com/golang/freetype"
	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/mobile/exp/f32"
)

type Font_WebGL2 struct {
	fontChar     map[rune]*character
	ttf          *truetype.Font
	scale        int32
	windowWidth  int
	windowHeight int
	textures     []*TextureAtlas
	color        color
	blendEq      BlendEquation
	blendSrc     BlendFunc
	blendDst     BlendFunc
	shaderPalFX  ShaderPalFX
	customShader CustomShaderRenderData

	// Glyphs for other on-screen sizes, by pixel size
	rasterFonts map[int32]*Font_WebGL2
}

type FontRenderer_WebGL2 struct {
	shaderProgram *ShaderProgram_WebGL2
	vao           uint32
	vbo           uint32
}

// Sets up shaders, VAO, and VBO
func (r *FontRenderer_WebGL2) Init(renderer interface{}) {
	// Configure WebGL2 shader
	r.newProgram(300, vertexFontShader, fragmentFontShader)

	// Register attributes
	r.shaderProgram.RegisterAttributes("vert", "vertTexCoord")

	// Configure VAO/VBO for texture quads
	r.vao = glGenVertexArray()
	r.vbo = glGenBuffer()
	glBindVertexArray(r.vao)
	glBindBuffer(gl_ARRAY_BUFFER, r.vbo)

	// Pre-allocate for maximum batch size
	glBufferDataSize(gl_ARRAY_BUFFER, MaxFontBatchSize*6*4*4, gl_DYNAMIC_DRAW)

	// Configure attributes
	vLoc := uint32(r.shaderProgram.attributes["vert"])
	glEnableVertexAttribArray(vLoc)
	glVertexAttribPointer(vLoc, 2, gl_FLOAT, false, 4*4, 0)

	tLoc := uint32(r.shaderProgram.attributes["vertTexCoord"])
	glEnableVertexAttribArray(tLoc)
	glVertexAttribPointer(tLoc, 2, gl_FLOAT, false, 4*4, 2*4)

	// Unbind for safety
	glBindVertexArray(0)
	glBindBuffer(gl_ARRAY_BUFFER, 0)
}

// Builds the font structure
func (r *FontRenderer_WebGL2) LoadFont(file string, scale int32, windowWidth int, windowHeight int) (interface{}, error) {
	fd, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer fd.Close()

	f, err := r.LoadTrueTypeFont(fd, scale, 32, 127, LeftToRight)
	if err != nil {
		return nil, err
	}
	f.windowWidth = windowWidth
	f.windowHeight = windowHeight
	return f, nil
}

// Sets the color used when drawing the text
func (f *Font_WebGL2) SetColor(red float32, green float32, blue float32, alpha float32) {
	f.color.r = red
	f.color.g = green
	f.color.b = blue
	f.color.a = alpha
}

// Sets how Printf blends the text when blending is on.
func (f *Font_WebGL2) SetBlending(eq BlendEquation, src, dst BlendFunc) {
	f.blendEq, f.blendSrc, f.blendDst = eq, src, dst
}

func (f *Font_WebGL2) SetPalFX(state ShaderPalFX) {
	f.shaderPalFX = state
}

func (f *Font_WebGL2) SetCustomShader(shader CustomShaderRenderData) {
	f.customShader = shader
}

func (f *Font_WebGL2) UpdateResolution(windowWidth int, windowHeight int) {
	f.windowWidth = windowWidth
	f.windowHeight = windowHeight
}

func (r *FontRenderer_WebGL2) SetFontPipeline() {
	mr := gfx.(*Renderer_WebGL2)

	// Do nothing if we were already using the font shader
	if mr.program == r.shaderProgram.program {
		return
	}

	mr.ChangeProgram(r.shaderProgram.program)

	// Bind VAO
	glBindVertexArray(r.vao)

	// We need to bind VBO here as well
	glBindBuffer(gl_ARRAY_BUFFER, r.vbo)
}

// Draws a string to the screen, formatted like printf
func (f *Font_WebGL2) Printf(x, y float32, xscl, yscl float32, spacingXAdd float32,
	align int32, blend bool, window [4]int32,
	rxadd float32, rot Rotation, projectionMode int32, fLength float32, rcx, rcy float32,
	fs string, argv ...interface{}) error {

	text := fmt.Sprintf(fs, argv...)
	indices := []rune(text)
	r := gfx.(*Renderer_WebGL2)
	fr := gfxFont.(*FontRenderer_WebGL2)

	if len(indices) == 0 {
		return nil
	}

	// Activate corresponding render state
	program := fr.shaderProgram
	custom := false
	if f.customShader.name != "" {
		if id, ok := r.customShaderMap[f.customShader.name]; ok {
			if shader, ok := r.customShaders[id]; ok {
				program = shader
				custom = true
			}
		}
	}
	if custom {
		// Like SetFontPipeline, but with the custom program. The glyph data lives in the font's VAO and VBO
		r.currentProgram = program
		r.ChangeProgram(program.program)
		glBindVertexArray(fr.vao)
		glBindBuffer(gl_ARRAY_BUFFER, fr.vbo)
	} else {
		fr.SetFontPipeline()
	}

	// Buffer to store vertex data for multiple glyphs
	batchSize := Min(MaxFontBatchSize, int32(len(indices)))
	if custom {
		batchSize = 1
	}
	batchVertices := make([]float32, 0, batchSize*6*4)

	//setup blending mode
	if blend {
		r.EnableBlending(f.blendEq, f.blendSrc, f.blendDst)
	} else {
		r.DisableBlending()
	}

	//restrict drawing to a certain part of the window
	r.EnableScissor(window[0], window[1], window[2], window[3])

	// Setup Custom Shader
	if custom {
		w, h := float32(f.windowWidth), float32(f.windowHeight)
		proj := gfx.OrthographicProjectionMatrix(0, w, h, 0, -1, 1)
		identity := []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		r.SetUniformMatrix("projection", proj[:])
		r.SetUniformMatrix("modelview", identity)

		r.SetUniformISub(program.uniforms["tex"], 0) // Glyph atlas stays on unit 0
		r.SetUniformI("isFlat", 0)
		r.SetUniformI("isRgba", 1)
		r.SetUniformI("supersample", 0)
		r.SetUniformI("mask", 0)
		r.SetUniformI("isTrapez", 0)
		r.SetUniformI("useQuad", 0)
		r.SetUniformI("neg", int(Btoi(f.shaderPalFX.neg)))
		r.SetUniformF("alpha", f.color.a)
		r.SetUniformFv("add", f.shaderPalFX.add[:])
		mult := []float32{f.shaderPalFX.mult[0] * f.color.r, f.shaderPalFX.mult[1] * f.color.g, f.shaderPalFX.mult[2] * f.color.b}
		r.SetUniformFv("mult", mult)
		r.SetUniformF("gray", f.shaderPalFX.gray)
		r.SetUniformF("hue", f.shaderPalFX.hue)
		r.SetUniformF("scroll", f.shaderPalFX.scroll)
		r.SetUniformFv("tint", []float32{0, 0, 0, 0})

		// Same engine-provided values RenderSprite gives custom shaders
		if f.customShader.tex1 != nil {
			gfx.SetTexture("tex1", f.customShader.tex1)
		}
		if f.customShader.tex2 != nil {
			gfx.SetTexture("tex2", f.customShader.tex2)
		}
		f.customShader.setUniforms()
	} else {
		// Set texture location
		r.SetUniformISub(program.uniforms["tex"], 0)

		//set text color
		r.SetUniformFSub(program.uniforms["textColor"], f.color.r, f.color.g, f.color.b, f.color.a)

		// Set PalFX uniforms
		r.SetUniformFSub(program.uniforms["palAdd"], f.shaderPalFX.add[0], f.shaderPalFX.add[1], f.shaderPalFX.add[2])
		r.SetUniformFSub(program.uniforms["palMul"], f.shaderPalFX.mult[0], f.shaderPalFX.mult[1], f.shaderPalFX.mult[2])
		r.SetUniformFSub(program.uniforms["palGray"], f.shaderPalFX.gray)
		r.SetUniformFSub(program.uniforms["palHue"], f.shaderPalFX.hue)
		r.SetUniformFSub(program.uniforms["palScroll"], f.shaderPalFX.scroll)
		r.SetUniformISub(program.uniforms["palNeg"], int32(Btoi(f.shaderPalFX.neg)))

		//set screen resolution
		r.SetUniformFSub(program.uniforms["resolution"], float32(f.windowWidth), float32(f.windowHeight))
	}

	// Use glyphs made at the on-screen size, k scales them back to font units
	rscl := yscl
	if rscl == 0 {
		rscl = xscl
	}
	gs := f.rasterFont(rscl)
	k := float32(f.scale) / float32(gs.scale)
	gxscl, gyscl := xscl*k, yscl*k

	//calculate alignment position
	alignScale := xscl
	if alignScale == 0 {
		alignScale = yscl
	}
	if align == 0 {
		x -= gs.widthRunes(indices, alignScale*k, spacingXAdd*alignScale) * 0.5
	} else if align < 0 {
		x -= gs.widthRunes(indices, alignScale*k, spacingXAdd*alignScale)
	}
	needsTransform := rxadd != 0 || !rot.IsZero()
	textureID := int32(-1)
	spacing := spacingXAdd * xscl
	renderedAny := false
	// Iterate through all characters in string
	for i := range indices {
		//get rune
		runeIndex := indices[i]

		//find rune in fontChar list
		ch, ok := gs.fontChar[runeIndex]

		//load missing runes in batches of 32
		if !ok {
			low := runeIndex - (runeIndex % 32)
			gs.GenerateGlyphs(low, low+31)
			ch, ok = gs.fontChar[runeIndex]
		}

		//skip runes that are not in font character range
		if !ok {
			//fmt.Printf("%c %d\n", runeIndex, runeIndex)
			continue
		}

		if (int32(len(batchVertices)/24) >= batchSize || (textureID != -1 && textureID != int32(ch.textureID))) && !custom {
			// Render the current batch
			f.renderGlyphBatch(batchVertices, uint32(textureID))
			// Clear the batch buffers
			batchVertices = batchVertices[:0]
		}
		textureID = int32(ch.textureID)

		if renderedAny {
			x += spacing
		}

		//calculate position and size for current rune
		//padding := float32(2)
		xpos := x + float32(ch.bearingH)*gxscl
		//ypos := y - (float32(ch.height-ch.bearingV)-padding)*scale
		ypos := y - float32(ch.height-ch.bearingV)*gyscl
		w := float32(ch.width) * gxscl
		h := float32(ch.height) * gyscl

		x1, y1 := xpos+w, ypos
		x2, y2 := xpos, ypos
		x3, y3 := xpos, ypos+h
		x4, y4 := xpos+w, ypos+h
		if needsTransform {
			x1, y1, x2, y2, x3, y3, x4, y4 = transformTextQuad(
				x1, y1, x2, y2, x3, y3, x4, y4,
				rxadd, rot, projectionMode, fLength, rcx, rcy,
			)
		}

		batchVertices = append(batchVertices,
			x1, y1, ch.uv[2], ch.uv[1],
			x2, y2, ch.uv[0], ch.uv[1],
			x3, y3, ch.uv[0], ch.uv[3],

			x3, y3, ch.uv[0], ch.uv[3],
			x4, y4, ch.uv[2], ch.uv[3],
			x1, y1, ch.uv[2], ch.uv[1],
		)
		// Now advance cursors for next glyph (note that advance is number of 1/64 pixels)
		x += float32((ch.advance >> 6)) * gxscl // Bitshift by 6 to get value in pixels (2^6 = 64 (divide amount of 1/64th pixels by 64 to get amount of pixels))
		renderedAny = true
		if custom {
			f.renderGlyph(batchVertices, ch.texture)
			// Clear the batch buffers
			batchVertices = batchVertices[:0]
		}
	}

	// Render any remaining glyphs in the batch
	if len(batchVertices) > 0 {
		f.renderGlyphBatch(batchVertices, uint32(textureID))
	}

	// Disable scissor just in case
	r.DisableScissor()

	return nil
}

// Text width, with spacing added between glyphs
func (f *Font_WebGL2) widthRunes(indices []rune, scale float32, spacing float32) float32 {
	if len(indices) == 0 {
		return 0
	}

	var width float32
	renderedAny := false

	// Iterate through all characters in string
	for i := range indices {

		//get rune
		runeIndex := indices[i]

		//find rune in fontChar list
		ch, ok := f.fontChar[runeIndex]

		//load missing runes in batches of 32
		if !ok {
			low := runeIndex - (runeIndex % 32)
			f.GenerateGlyphs(low, low+31)
			ch, ok = f.fontChar[runeIndex]
		}

		//skip runes that are not in font character range
		if !ok {
			//fmt.Printf("%c %d\n", runeIndex, runeIndex)
			continue
		}

		if renderedAny {
			width += spacing
		}

		// Now advance cursors for next glyph (note that advance is number of 1/64 pixels)
		width += float32(ch.advance>>6) * scale // Bitshift by 6 to get value in pixels (2^6 = 64 (divide amount of 1/64th pixels by 64 to get amount of pixels))
		renderedAny = true
	}

	return width
}

// Helper function to render a batch of glyphs
func (f *Font_WebGL2) renderGlyphBatch(vertices []float32, textureID uint32) {
	fr := gfxFont.(*FontRenderer_WebGL2)

	glBindBuffer(gl_ARRAY_BUFFER, fr.vbo)
	glBufferSubData(gl_ARRAY_BUFFER, 0, f32.Bytes(binary.LittleEndian, vertices...))

	gfx.(*Renderer_WebGL2).SetActiveTexture0()
	glBindTexture(gl_TEXTURE_2D, textureID)
	glDrawArrays(gl_TRIANGLES, 0, int32(len(vertices))/4)
}

func (f *Font_WebGL2) renderGlyph(vertices []float32, texture Texture) {
	fr := gfxFont.(*FontRenderer_WebGL2)

	glBindBuffer(gl_ARRAY_BUFFER, fr.vbo)
	glBufferSubData(gl_ARRAY_BUFFER, 0, f32.Bytes(binary.LittleEndian, vertices...))
	gfx.SetTexture("tex", texture)
	glDrawArrays(gl_TRIANGLES, 0, int32(len(vertices))/4)
}

func (r *FontRenderer_WebGL2) ReleaseFontPipeline() {
	glBindVertexArray(0)
	glBindBuffer(gl_ARRAY_BUFFER, 0)
}

// Returns the width of a piece of text in pixels
func (f *Font_WebGL2) Width(rscl, scale float32, spacingXAdd float32, fs string, argv ...interface{}) float32 {
	gs := f
	if rscl != 0 {
		gs = f.rasterFont(rscl)
	}
	k := float32(f.scale) / float32(gs.scale)
	return gs.widthRunes([]rune(fmt.Sprintf(fs, argv...)), scale*k, spacingXAdd*scale)
}

// Returns the glyphs for text drawn at yscl. The DEF size uses f itself.
func (f *Font_WebGL2) rasterFont(yscl float32) *Font_WebGL2 {
	size := ttfRasterSize(f.scale, yscl)
	if size == f.scale {
		return f
	}
	size = ttfPickRasterSize(f.rasterFonts, size)
	if rf, ok := f.rasterFonts[size]; ok {
		return rf
	}
	if f.rasterFonts == nil {
		f.rasterFonts = make(map[int32]*Font_WebGL2)
	}
	// Holds glyphs only, drawing settings stay on f
	rf := &Font_WebGL2{
		fontChar: make(map[rune]*character),
		ttf:      f.ttf,
		scale:    size,
		textures: []*TextureAtlas{CreateTextureAtlas(sys.cfg.Video.FontTextureAtlasSize, sys.cfg.Video.FontTextureAtlasSize, 32, true)},
	}
	f.rasterFonts[size] = rf
	return rf
}

// Builds a set of textures from the glyphs of a ttf file
func (f *Font_WebGL2) GenerateGlyphs(low, high rune) error {
	//create a freetype context for drawing
	c := freetype.NewContext()
	c.SetDPI(72)
	c.SetFont(f.ttf)
	c.SetFontSize(float64(f.scale))
	c.SetHinting(font.HintingFull)

	//create new face to measure glyph dimensions
	ttfFace := truetype.NewFace(f.ttf, &truetype.Options{
		Size:    float64(f.scale),
		DPI:     72,
		Hinting: font.HintingFull,
	})

	// Add padding to prevent cropping
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3085
	padding := 2

	//make each glyph
	for ch := low; ch <= high; ch++ {
		char := new(character)

		drawGlyph := true
		gBnd, gAdv, ok := ttfFace.GlyphBounds(ch)
		if !ok {
			// Some fonts do not provide bounds for every requested rune. This is common for control chars.
			// Keep loading the font and create an invisible placeholder so future lookups do not retry this glyph forever.
			drawGlyph = false
			if adv, advOK := ttfFace.GlyphAdvance(ch); advOK {
				gAdv = adv
			} else {
				gAdv = 0
			}
			gBnd = f.ttf.Bounds(fixed.Int26_6(f.scale))
		}

		gh := int32((gBnd.Max.Y - gBnd.Min.Y) >> 6)
		gw := int32((gBnd.Max.X - gBnd.Min.X) >> 6)

		//if glyph has no dimensions set to a max value
		if gw == 0 || gh == 0 {
			gBnd = f.ttf.Bounds(fixed.Int26_6(f.scale))
			gw = int32((gBnd.Max.X - gBnd.Min.X) >> 6)
			gh = int32((gBnd.Max.Y - gBnd.Min.Y) >> 6)

			//above can sometimes yield 0 for font smaller than 48pt, 1 is minimum
			if gw == 0 || gh == 0 {
				gw = 1
				gh = 1
			}
		}

		//The glyph's ascent and descent equal -bounds.Min.Y and +bounds.Max.Y.
		gAscent := int(-gBnd.Min.Y) >> 6
		gdescent := int(gBnd.Max.Y) >> 6

		//set w,h and adv, bearing V and bearing H in char
		//char.width = int(gw)
		//char.height = int(gh)
		char.width = int(gw) + (padding * 2)
		char.height = int(gh) + (padding * 2)
		char.advance = int(gAdv)
		char.bearingV = gdescent
		//char.bearingH = (int(gBnd.Min.X) >> 6)
		char.bearingH = (int(gBnd.Min.X) >> 6) - padding

		//create image to draw glyph
		//fg, bg := image.NewUniform(colour.RGBA{255, 255, 255, 255}), image.NewUniform(colour.RGBA{0, 0, 0, 255}) // No need to fill in the background
		fg := image.NewUniform(colour.RGBA{255, 255, 255, 255})
		//rect := image.Rect(0, 0, int(gw)+padding*2, int(gh)+padding*2)
		rect := image.Rect(0, 0, char.width, char.height)
		rgba := image.NewRGBA(rect)
		//draw.Draw(rgba, rgba.Bounds(), bg, image.ZP, draw.Src) // No need to fill in the background

		//set the glyph dot
		//px := 0 - (int(gBnd.Min.X) >> 6) + padding
		//py := gAscent + padding
		px := padding - (int(gBnd.Min.X) >> 6)
		py := padding + gAscent
		pt := freetype.Pt(px, py)

		// Draw the text from mask to image
		c.SetClip(rgba.Bounds())
		c.SetDst(rgba)
		c.SetSrc(fg)
		if drawGlyph {
			if _, err := c.DrawString(string(ch), pt); err != nil {
				// Some fonts have broken hinting bytecode. Keep full hinting for normal fonts.
				// Retry glyph without hinting instead of failing the whole font load.
				c2 := freetype.NewContext()
				c2.SetDPI(72)
				c2.SetFont(f.ttf)
				c2.SetFontSize(float64(f.scale))
				c2.SetHinting(font.HintingNone)
				c2.SetClip(rgba.Bounds())
				c2.SetDst(rgba)
				c2.SetSrc(fg)
				if _, err := c2.DrawString(string(ch), pt); err != nil {
					Logcat(fmt.Sprintf("WebGL2: ERROR DRAWING STRING: %v", err.Error()))
					return err
				}
			}
		}
		// Logcat(fmt.Sprintf("Char: %c | Box: %dx%d | Dot: %v | Bounds: %v\n", ch, gw, gh, pt, gBnd))

		var uv [4]float32
		textureIndex := 0
		w, h := int32(rgba.Rect.Dx()), int32(rgba.Rect.Dy())
		pix := rgba.Pix
		stride := int32(rgba.Stride) // This was added to unify desktop and Android

		//char.width = rect.Dx()  // Use the actual image width (with padding)
		//char.height = rect.Dy() // Use the actual image height (with padding)
		//char.bearingH = (int(gBnd.Min.X) >> 6) - padding

		for {
			if textureIndex >= len(f.textures) {
				f.textures = append(f.textures, CreateTextureAtlas(sys.cfg.Video.FontTextureAtlasSize, sys.cfg.Video.FontTextureAtlasSize, 32, true))
			}

			var inserted bool
			uv, inserted = f.textures[textureIndex].AddImage(w, h, stride, pix)

			if inserted {
				break
			}

			textureIndex++
		}

		texAtlas := f.textures[textureIndex]

		// This block is no longer necessary after the padding fix and actually introduces blur
		// aw := float32(texAtlas.width)
		// ah := float32(texAtlas.height)
		// off_u := 0.5 / aw
		// off_v := 0.5 / ah
		// uv[0] += off_u
		// uv[1] += off_v
		// uv[2] -= off_u
		// uv[3] -= off_v

		char.uv = uv
		char.textureID = texAtlas.texture.(*Texture_WebGL2).handle
		char.texture = gfx.newSubTexture(f.textures[textureIndex].texture, int32(char.width), int32(char.height), char.uv)
		// Logcat(fmt.Sprintf("WebGL2: Texture ID: %v", texAtlas.texture.(*Texture_WebGL2).handle))

		//add char to fontChar list
		f.fontChar[ch] = char
	}

	gfx.(*Renderer_WebGL2).SetActiveTexture0()
	glBindTexture(gl_TEXTURE_2D, 0)
	return nil
}

// Builds OpenGL buffers and glyph textures based on a ttf file
func (r *FontRenderer_WebGL2) LoadTrueTypeFont(reader io.Reader, scale int32, low, high rune, dir Direction) (*Font_WebGL2, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}

	// Read the truetype font.
	ttf, err := truetype.Parse(data)
	if err != nil && err.Error() == "freetype: invalid TrueType format: bad kern table length" {
		ttf, err = truetype.Parse(stripKernTable(data))
	}
	if err != nil {
		return nil, err
	}

	//make Font stuct type
	f := new(Font_WebGL2)
	f.fontChar = make(map[rune]*character)
	f.ttf = ttf
	f.scale = scale
	f.SetColor(1.0, 1.0, 1.0, 1.0) //set default white
	f.SetPalFX(NewShaderPalFX())
	f.textures = append(f.textures, CreateTextureAtlas(sys.cfg.Video.FontTextureAtlasSize, sys.cfg.Video.FontTextureAtlasSize, 32, true))

	err = f.GenerateGlyphs(low, high)
	if err != nil {
		Logcat(fmt.Sprintf("Error generating glyphs: %v", err.Error()))
		return nil, err
	}

	return f, nil
}

// Links the frag and vertex shader programs
func (r *FontRenderer_WebGL2) newProgram(version uint, vertexSrc, fragmentSrc string) {
	var err error
	if r.shaderProgram, err = gfx.(*Renderer_WebGL2).newShaderProgram(vertexSrc, fragmentSrc, "", "font shader", true); err != nil {
		chk(err)
	}
	r.shaderProgram.RegisterUniforms("textColor", "resolution", "tex", "palAdd", "palMul", "palGray", "palHue", "palScroll", "palNeg")
}
