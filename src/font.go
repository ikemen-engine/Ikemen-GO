package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
)

const MaxFontBatchSize = 250

type FontRenderer interface {
	Init(renderer interface{})
	LoadFont(file string, scale int32, windowWidth int, windowHeight int) (Font, error)
	//LoadTrueTypeFont(program uint32, r io.Reader, scale int32, low, high rune, dir Direction) (Font, error)
	//newProgram(GLSLVersion uint, vertexShaderSource, fragmentShaderSource string) (uint32, error)
}

type Font interface {
	Metrics() font.Metrics
	SetColor(red float32, green float32, blue float32, alpha float32)
	SetBlending(eq BlendEquation, src, dst BlendFunc)
	SetPalFX(spfx ShaderPalFX)
	UpdateResolution(windowWidth int, windowHeight int)
	Printf(x, y float32, xscl, yscl float32, spacingXAdd float32, align int32, blend bool, window [4]int32,
		rxadd float32, rot Rotation, projectionMode int32, fLength float32, rcx, rcy float32,
		fs string, argv ...interface{}) error
	// rscl is the y scale the text is drawn at, 0 measures at the DEF size
	Width(rscl, scale float32, spacingXAdd float32, fs string, argv ...interface{}) float32
	SetCustomShader(shader CustomShaderRenderData)
}

type character struct {
	textureID uint32 // ID handle of the glyph texture
	texture   Texture
	uv        [4]float32
	width     int //glyph width
	height    int //glyph height
	advance   int //glyph advance
	bearingH  int //glyph bearing horizontal
	bearingV  int //glyph bearing vertical
}

// Max extra TTF glyph sizes per font. After that the closest size is reused.
const ttfMaxRasterSizes = 8

// Pixel size at which TTF text drawn at yscl appears on screen.
func ttfRasterSize(nominal int32, yscl float32) int32 {
	px := float64(nominal) * math.Abs(float64(yscl)) * float64(sys.heightScale)
	if px <= 0 || math.IsNaN(px) || math.IsInf(px, 0) {
		return nominal
	}
	// Must fit an atlas page, but never go below the DEF size
	limit := Max(sys.cfg.Video.FontTextureAtlasSize/2, nominal)
	return Clamp(int32(math.Round(px)), 1, limit)
}

// Returns size, or the closest existing one when the limit is reached.
func ttfPickRasterSize[T any](sets map[int32]T, size int32) int32 {
	if _, ok := sets[size]; ok || len(sets) < ttfMaxRasterSizes {
		return size
	}
	best := int32(-1)
	for s := range sets {
		if best < 0 || Abs(s-size) < Abs(best-size) || (Abs(s-size) == Abs(best-size) && s > best) {
			best = s
		}
	}
	return best
}

// Creates a texture page for glyphs, made larger if a glyph of this size wouldn't fit
// Without this, a glyph too big for the page would keep adding new pages forever
func ttfNewAtlas(w, h, depth int32) *TextureAtlas {
	size := sys.cfg.Video.FontTextureAtlasSize
	// AddImage needs 1 free pixel on each side
	return CreateTextureAtlas(Max(size, w+2), Max(size, h+2), depth, true)
}

type color struct {
	r float32
	g float32
	b float32
	a float32
}

// Direction represents the direction in which strings should be rendered.
type Direction uint8

// Known directions.
const (
	LeftToRight Direction = iota // E.g.: Latin
	RightToLeft                  // E.g.: Arabic
	TopToBottom                  // E.g.: Chinese
)

// FntCharImage stores sprite and position
type FntCharImage struct {
	ofs, w uint16
	img    []Sprite
}

// TtfFont implements TTF font rendering on supported platforms
type TtfFont interface {
	Metrics() font.Metrics
	SetColor(red float32, green float32, blue float32, alpha float32)
	SetBlending(eq BlendEquation, src, dst BlendFunc)
	SetPalFX(spfx ShaderPalFX)
	// rscl is the y scale the text is drawn at, 0 measures at the DEF size
	Width(rscl, scale float32, spacingXAdd float32, fs string, argv ...interface{}) float32
	Printf(x, y float32, xscl, yscl float32, spacingXAdd float32, align int32, blend bool, window [4]int32,
		rxadd float32, rot Rotation, projectionMode int32, fLength float32, rcx, rcy float32,
		fs string, argv ...interface{}) error
	UpdateResolution(windowWidth int, windowHeight int)
	SetCustomShader(shader CustomShaderRenderData)
}

// Fnt is a interface for basic font information
type Fnt struct {
	images      map[int32]map[rune]*FntCharImage
	palettes    [][256]uint32
	coldepth    []byte
	ver, ver2   uint16
	Type        string
	BankType    string
	Size        [2]uint16
	Spacing     [2]int32
	colors      int32
	offset      [2]int32
	ttf         TtfFont
	paltex      Texture
	lastPalBank int32
	lastPalBase *uint32
	paltexCache map[*uint32]Texture
	spritePals  bool // glyphs are drawn with their own sprite palette instead of a bank palette

	// Inline glyphs drawn with this font, from the DEF file or [Files] fontN.glyphs.*
	glyphOffset  [2]float32
	glyphScale   [2]float32
	glyphSpacing float32
}

func newFnt() *Fnt {
	return &Fnt{
		images:      make(map[int32]map[rune]*FntCharImage),
		BankType:    "palette",
		lastPalBank: -1,
		paltexCache: make(map[*uint32]Texture),
		glyphScale:  [2]float32{1, 1},
	}
}

// workaround for https://github.com/golang/freetype/issues/8
func stripKernTable(ttf []byte) []byte {
	if len(ttf) < 12 {
		return ttf
	}

	offset := 0
	if string(ttf[:4]) == "ttcf" {
		if len(ttf) < 16 {
			return ttf
		}
		offset = int(binary.BigEndian.Uint32(ttf[12:16]))
		if offset < 0 || len(ttf)-offset < 12 {
			return ttf
		}
	}

	numTables := int(binary.BigEndian.Uint16(ttf[offset+4 : offset+6]))
	tableDir := offset + 12
	if len(ttf) < tableDir+16*numTables {
		return ttf
	}

	out := append([]byte(nil), ttf...)
	for i := 0; i < numTables; i++ {
		p := tableDir + 16*i
		if string(out[p:p+4]) == "kern" {
			// Keep the table directory entry, but make the table empty.
			// golang/freetype will then ignore kerning instead of failing Parse.
			binary.BigEndian.PutUint32(out[p+12:p+16], 0)
			break
		}
	}

	return out
}

func loadFnt(filename string, height int32) (*Fnt, error) {
	if HasExtension(filename, ".fnt") {
		return loadFntV1(filename)
	}

	return loadFntV2(filename, height)
}

func loadFntV1(filename string) (*Fnt, error) {
	f := newFnt()
	f.images[0] = make(map[rune]*FntCharImage)

	fp, err := os.Open(filename)

	if err != nil {
		return nil, Error("File not found")
	}

	defer func() { chk(fp.Close()) }()

	// Read header
	buf := make([]byte, 12)
	n, err := fp.Read(buf)

	// Error reading file
	if err != nil {
		return nil, err
	}

	// Error is not a valid fnt file
	if string(buf[:n]) != "ElecbyteFnt\x00" {
		return nil, Error("Unrecognized FNT file: " + string(buf[:n]))
	}

	read := func(x interface{}) error {
		return binary.Read(fp, binary.LittleEndian, x)
	}

	if err := read(&f.ver); err != nil {
		return nil, err
	}

	if err := read(&f.ver2); err != nil {
		return nil, err
	}

	var pcxDataOffset, pcxDataLength, txtDataOffset, txtDataLength uint32
	if err := read(&pcxDataOffset); err != nil {
		return nil, err
	}

	if err := read(&pcxDataLength); err != nil {
		return nil, err
	}

	if err := read(&txtDataOffset); err != nil {
		return nil, err
	}

	if err := read(&txtDataLength); err != nil {
		return nil, err
	}

	spr := newSprite()
	if err := spr.readPcxHeader(fp, int64(pcxDataOffset)); err != nil {
		return nil, err
	}

	fp.Seek(int64(pcxDataOffset)+128, 0)
	px := make([]byte, pcxDataLength-128-768)
	if err := read(px); err != nil {
		return nil, err
	}

	spr.Pal = make([]uint32, 256)
	var rgb [3]byte
	for i := range spr.Pal {
		if err := read(rgb[:]); err != nil {
			return nil, err
		}
		var alpha byte = 255
		if i == 0 {
			alpha = 0
		}
		spr.Pal[i] = uint32(alpha)<<24 | uint32(rgb[2])<<16 | uint32(rgb[1])<<8 | uint32(rgb[0])
	}

	px = spr.RlePcxDecode(px)
	fp.Seek(int64(txtDataOffset), 0)
	buf = make([]byte, txtDataLength)
	n, err = io.ReadFull(fp, buf)
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	// Like MUGEN, read what's there when the header claims more text than the file has.
	if n < len(buf) {
		LogMessage("WARNING: %v: text data is %v bytes, header says %v", filename, n, txtDataLength)
		buf = buf[:n]
	}
	lines := SplitAndTrim(string(buf), "\n")
	i := 0
	mapflg, defflg := true, true
	for {
		var name string
		for ; i < len(lines); i++ {
			name, _ = SectionName(lines[i])
			if len(name) > 0 {
				i++
				break
			}
		}
		if len(name) == 0 {
			break
		}
		switch name {
		case "map":
			if mapflg {
				mapflg = false
				re := regexp.MustCompile(`(\S+)(?:\s+(\S+)(?:\s+(\S+))?)?`)
				ofs := uint16(0)
				w := int32(0)
				for ; i < len(lines); i++ {
					if len(lines[i]) > 0 && lines[i][0] == '[' {
						break
					}
					cap := re.FindStringSubmatch(strings.SplitN(lines[i], ";", 2)[0])
					if len(cap) > 0 {
						var c rune
						if len(cap[1]) >= 2 && cap[1][0] == '0' &&
							(cap[1][1] == 'X' || cap[1][1] == 'x') {
							hex := strings.ToLower(cap[1][2:])
							for _, r := range hex {
								if '0' <= r && r <= '9' {
									c = c<<4 | (r - '0')
								} else if 'a' <= r && r <= 'f' {
									c = c<<4 | (r - 'a' + 10)
								} else {
									break
								}
							}
						} else {
							c = rune(cap[1][0])
						}
						if len(cap[2]) > 0 {
							ofs = I32ToU16(Atoi(cap[2]))
						}
						fci := &FntCharImage{ofs: ofs}
						f.images[0][c] = fci
						if len(cap[3]) > 0 {
							w = Atoi(cap[3])
							if w < 0 {
								ofs += I32ToU16(int32(ofs) - w)
								w = 0 - w
							}
							fci.w = I32ToU16(w)
							ofs += fci.w - f.Size[0]
						} else {
							fci.w = f.Size[0]
						}
						ofs += f.Size[0]
					}
				}
			}
		case "def":
			if defflg {
				defflg = false
				is := NewIniSection()
				is.Parse(lines, &i)
				loadDefInfo(f, filename, is, 0)
			}
		}
	}
	c := Min(255, int32(math.Ceil(float64(f.colors)/16))*16)
	f.palettes = make([][256]uint32, 255/c)
	for i := int32(0); int(i) < len(f.palettes); i++ {
		copy(f.palettes[i][:256-c], spr.Pal[:256-c])
		copy(f.palettes[i][256-c:], spr.Pal[256-c*(i+1):256-c*i])
	}
	copyCharRect := func(dst []byte, dw int, src []byte, x, w, h int) {
		dw2 := dw
		if x+dw > w {
			dw2 = w - x
		}
		if dw2 > 0 {
			for i := 0; i < h; i++ {
				copy(dst[dw*i:dw*i+dw2], src[w*i+x:w*i+x+dw2])
			}
		}
	}
	for _, fci := range f.images[0] {
		fci.img = make([]Sprite, len(f.palettes))
		for i, p := range f.palettes {
			if i == 0 {
				fci.img[0].shareCopy(spr)
				fci.img[0].Size[0] = fci.w
				px2 := make([]byte, int(fci.w)*int(fci.img[0].Size[1]))
				copyCharRect(px2, int(fci.w), px, int(fci.ofs),
					int(spr.Size[0]), int(spr.Size[1]))
				fci.img[0].SetPxl(px2)
			} else {
				i, fci := i, fci
				sys.mainThreadTask <- func() {
					fci.img[i].shareCopy(&fci.img[0])
					fci.img[i].Size[0] = fci.w
				}
			}
			fci.img[i].Offset[0], fci.img[i].Offset[1], fci.img[i].Pal = 0, 0, p[:]
		}
	}
	return f, nil
}

func loadFntV2(filename string, height int32) (*Fnt, error) {
	f := newFnt()

	content, err := LoadText(filename)

	if err != nil {
		return nil, Error("File not found")
	}

	lines := SplitAndTrim(string(content), "\n")
	i := 0
	var name string

	for ; i < len(lines); i++ {
		name, _ = SectionName(lines[i])
		if len(name) > 0 {
			is := NewIniSection()
			i++
			is.Parse(lines, &i)
			i--
			switch name {
			case "def":
				loadDefInfo(f, filename, is, height)
			}
		}
	}
	return f, nil
}

func loadDefInfo(f *Fnt, filename string, is IniSection, height int32) {
	f.Type = strings.ToLower(is["type"])
	if _, ok := is["banktype"]; ok {
		f.BankType = strings.ToLower(is["banktype"])
	}
	ary := SplitAndTrim(is["size"], ",")
	if len(ary[0]) > 0 {
		f.Size[0] = I32ToU16(Atoi(ary[0]))
	}
	if len(ary) > 1 && len(ary[1]) > 0 {
		f.Size[1] = I32ToU16(Atoi(ary[1]))
	}
	ary = SplitAndTrim(is["spacing"], ",")
	if len(ary[0]) > 0 {
		f.Spacing[0] = Atoi(ary[0])
	}
	if len(ary) > 1 && len(ary[1]) > 0 {
		f.Spacing[1] = Atoi(ary[1])
	}
	f.colors = Clamp(Atoi(is["colors"]), 1, 255)
	ary = SplitAndTrim(is["offset"], ",")
	if len(ary[0]) > 0 {
		f.offset[0] = Atoi(ary[0])
	}
	if len(ary) > 1 && len(ary[1]) > 0 {
		f.offset[1] = Atoi(ary[1])
	}
	is.ReadF32("glyphs.offset", &f.glyphOffset[0], &f.glyphOffset[1])
	is.ReadF32("glyphs.scale", &f.glyphScale[0], &f.glyphScale[1])
	is.ReadF32("glyphs.spacing", &f.glyphSpacing)

	if len(is["file"]) > 0 {
		if f.Type == "truetype" {
			LoadFntTtf(f, filename, is["file"], height)
		} else {
			LoadFntSff(f, filename, is["file"])
		}
	}
}

func LoadFntSff(f *Fnt, fontfile string, filename string) {
	fileDir := SearchFile(filename, []string{fontfile, sys.motif.Def, "", "data/"}, "font/")
	sff, err := loadSff(fileDir, SffTypeFont, false, false)

	if err != nil {
		panic(err)
	}

	// Load sprites
	var pal_default []uint32
	for k, sprite := range sff.sprites {
		s := sff.cloneSpriteWithPal(sprite.Group, sprite.Number, &sff.palList)
		if sprite.Group == 0 || f.BankType == "sprite" {
			if f.images[int32(sprite.Group)] == nil {
				f.images[int32(sprite.Group)] = make(map[rune]*FntCharImage)
			}
			offsetX := uint16(s.Offset[0])
			sizeX := uint16(s.Size[0])

			fci := &FntCharImage{
				ofs: offsetX,
				w:   sizeX,
			}
			fci.img = make([]Sprite, 1)
			fci.img[0] = *s
			f.images[int32(sprite.Group)][rune(k[1])] = fci
		}
	}

	// SFFv1 has no palette table, so Mugen draws every glyph with the palette of the first sprite in the file
	if sff.header.Version[0] == 1 {
		pal_default = sff.palList.Get(0)
	}

	// Load palettes
	f.palettes = make([][256]uint32, sff.header.NumberOfPalettes)
	f.coldepth = make([]byte, sff.header.NumberOfPalettes)
	var idef int
	for i := 0; i < int(sff.header.NumberOfPalettes); i++ {
		var pal []uint32
		si, ok := sff.palList.PalTable[[...]uint16{0, uint16(i)}]
		if ok && si >= 0 {
			pal = sff.palList.Get(si)
			if i == 0 {
				idef = si
			}
			switch sff.palList.numcols[[...]uint16{0, uint16(i)}] {
			case 256:
				f.coldepth[i] = 8
			case 32:
				f.coldepth[i] = 5
			}
		} else {
			pal = sff.palList.Get(idef)
		}
		copy(f.palettes[i][:], pal)
	}
	if len(f.palettes) == 0 && pal_default != nil {
		f.palettes = make([][256]uint32, 1)
		copy(f.palettes[0][:], pal_default)
	}
	// In Mugen, sprite banks replace glyphs rather than palettes, so each glyph keeps its own palette
	f.spritePals = f.BankType == "sprite"
}

// Returns the width of the given character
func (f *Fnt) CharWidth(c rune, bt int32) int32 {
	fci := f.images[bt][c]
	// Characters without a glyph, like a no-break space, are drawn as spaces
	if c == ' ' || fci == nil {
		return int32(f.Size[0])
	}
	return int32(fci.w)
}

// Returns the width of the given text.
// This depends on each char's width and font spacing
func (f *Fnt) TextWidth(txt string, bank int32, spacingXAdd int32) (w int32) {
	if len(txt) == 0 {
		return 0
	}
	// TTF: ask renderer for width in one pass (and include spacingXAdd).
	if f.Type == "truetype" {
		if f.ttf == nil {
			return 0
		}
		return int32(math.Round(float64(f.ttf.Width(0, 1, float32(spacingXAdd), "%s", txt))))
	}
	if f.BankType != "sprite" {
		bank = 0
	}
	// Sprite fonts: avoid byte-index "last rune" bug by tracking rune index.
	runeCount := utf8.RuneCountInString(txt)
	ri := 0
	for _, c := range txt {
		cw := f.CharWidth(c, bank)
		// in mugen negative spacing matching char width seems to skip calc,
		// even for 1 symbol string (which normally shouldn't use spacing)
		if cw+f.Spacing[0]+spacingXAdd > 0 {
			w += cw
			if ri < runeCount-1 {
				w += f.Spacing[0] + spacingXAdd
			}
		}
		ri++
	}
	return
}

// Unrounded TextWidth, measured with the glyphs DrawTtf uses at y scale rscl.
func (f *Fnt) lineWidth(txt string, bank, spacingXAdd int32, rscl float32) float32 {
	if f.Type == "truetype" && f.ttf != nil && txt != "" {
		return f.ttf.Width(rscl, 1, float32(spacingXAdd), "%s", txt)
	}
	return float32(f.TextWidth(txt, bank, spacingXAdd))
}

func (f *Fnt) getCharSpr(c rune, bank, bt int32) *Sprite {
	fci := f.images[bt][c]
	if fci == nil {
		return nil
	}

	if bank < int32(len(fci.img)) {
		return &fci.img[bank]
	}

	return &fci.img[0]
}

func (f *Fnt) drawChar(
	x, y,
	xscl, yscl float32,
	bank, bt int32,
	c rune, pal []uint32,
	rp RenderParams,
) float32 {
	if c == ' ' {
		return float32(f.Size[0]) * xscl
	}

	spr := f.getCharSpr(c, bank, bt)
	if spr == nil || spr.Tex == nil {
		return 0
	}

	// Only paletted sprites (<=8bpp) use palette mapping.
	if spr.coldepth <= 8 {
		// The sprite's own palette is used for sprite bank fonts, and when its color
		// depth mismatches the bank palette (Mugen 1.1 ignores the bank then)
		if f.spritePals && len(f.images[bt][c].img[0].Pal) > 0 {
			pal = f.images[bt][c].img[0].Pal
		} else if len(f.palettes) != 0 && len(f.coldepth) > int(bank) &&
			f.images[bt][c].img[0].coldepth != 32 &&
			f.coldepth[bank] != f.images[bt][c].img[0].coldepth {
			pal = f.images[bt][c].img[0].Pal[:] //palfx.getFxPal(f.images[bt][c].img[0].Pal[:], false)
		}
	}

	x -= xscl * float32(spr.Offset[0])
	y -= yscl * float32(spr.Offset[1])
	if spr.coldepth <= 8 {
		// Cache palette textures per palette, not per sprite
		var base *uint32
		if len(pal) > 0 {
			base = &pal[0]
		}
		if base == nil {
			f.paltex = nil
			f.lastPalBase = nil
		} else if f.lastPalBase == base && f.paltex != nil {
			// fast path
		} else if tx, ok := f.paltexCache[base]; ok && tx != nil {
			f.paltex = tx
			f.lastPalBase = base
		} else {
			// first time seeing this palette: upload once and reuse
			f.paltex = NewTextureFromPalette(pal)
			f.paltexCache[base] = f.paltex
			f.lastPalBase = base
		}
	}

	// Update only the render parameters that change between each character
	rp.tex = spr.Tex
	if spr.coldepth <= 8 {
		rp.paltex = f.paltex
	} else {
		// RGBA / truecolor glyphs must NOT use paltex.
		// Leaving paltex non-nil here makes the renderer think the glyph is indexed.
		rp.paltex = nil
	}
	rp.size = spr.Size
	rp.x = -x * sys.widthScale
	rp.y = -y * sys.heightScale

	RenderSprite(rp)
	return float32(spr.Size[0]) * xscl
}

func (f *Fnt) Print(txt string, x, y, xscl, yscl, rxadd float32, rot Rotation, projectionMode int32, fLength float32, bank, align int32,
	window *[4]int32, palfx *PalFX, frgba [4]float32) {
	if !sys.frameSkip {
		if f.Type == "truetype" {
			f.DrawTtf(txt, x, y, xscl, yscl, rxadd, rot, projectionMode, fLength, align, true, window, frgba, TT_default, [2]int32{255, 0}, palfx, 0, 0, CustomShaderRenderData{})
		} else {
			f.DrawText(txt, x, y, xscl, yscl, rxadd, rot, projectionMode, fLength, bank, align, window, frgba, TT_default, [2]int32{255, 0}, palfx, 0, 0, CustomShaderRenderData{})
		}
	}
}

// Where a bitmap text line starts before alignment, and its rotation point.
func (f *Fnt) textPosition(x, y, xscl, yscl float32, rot Rotation) (float32, float32, float32, float32) {
	x += float32(f.offset[0])*xscl + float32(sys.gameWidth-320)/2
	y += float32(f.offset[1]-int32(f.Size[1])+1)*yscl + float32(sys.gameHeight-240)

	var rcx, rcy float32

	if rot.IsZero() {
		if xscl < 0 {
			x *= -1
		}
		if yscl < 0 {
			y *= -1
		}
		rcx, rcy = rcx*sys.widthScale, 0
	} else {
		rcx, rcy = (x+rcx)*sys.widthScale, y*sys.heightScale
		x, y = Abs(xscl)*float32(f.offset[0]), Abs(yscl)*float32(f.offset[1])
	}

	return x, y, rcx, rcy
}

// Draws the given text with the current font sprites
func (f *Fnt) DrawText(txt string, x, y, xscl, yscl, rxadd float32,
	rot Rotation, projectionMode int32, fLength float32, bank, align int32, window *[4]int32,
	frgba [4]float32, trans TransType, alpha [2]int32, palfx *PalFX, spacingXAdd int32, advance float32, shader CustomShaderRenderData) {

	if len(txt) == 0 || xscl == 0 || yscl == 0 {
		return
	}

	var bt int32
	if f.BankType == "sprite" {
		bt = bank
		bank = 0
	} else if bank < 0 || len(f.palettes) <= int(bank) {
		bank = 0
	}

	// Characters without a glyph are drawn as spaces. Replaced per rune, so
	// multi-byte characters don't leave stray bytes behind.
	txt = strings.Map(func(c rune) rune {
		if c != ' ' && f.images[bt][c] == nil {
			return ' '
		}
		return c
	}, txt)

	x, y, rcx, rcy := f.textPosition(x, y, xscl, yscl, rot)

	if align == 0 {
		x -= float32(f.TextWidth(txt, bank, spacingXAdd)) * xscl * 0.5
	} else if align < 0 {
		x -= float32(f.TextWidth(txt, bank, spacingXAdd)) * xscl
	}
	x += advance * xscl

	var pal []uint32
	if len(f.palettes) != 0 {
		pal = f.palettes[bank][:] //palfx.getFxPal(f.palettes[bank][:], false)
	}

	// Only force a new paltex on bank change; otherwise reuse the previous one
	if f.lastPalBank != bank {
		f.paltex = nil
		f.lastPalBank = bank
		f.lastPalBase = nil
	}

	alphaVal := int32(255 * sys.brightness * frgba[3])

	// Set the trans type
	tt := TT_none
	if frgba[3] < 1.0 {
		tt = TT_add
	}
	blendAlpha := [2]int32{alphaVal, 255 - alphaVal}
	// A set trans replaces the alpha of the font color.
	if trans != TT_default {
		tt = trans
		blendAlpha = [2]int32{int32(float32(alpha[0]) * sys.brightness), alpha[1]}
	}

	// Sprite fonts can't use frgba like TTF can, so we will leverage PalFX.mul to apply color
	pfxCopy := palfx.withStackedColor(frgba[0], frgba[1], frgba[2])

	// Initialize common render parameters
	rp := RenderParams{
		tex:            nil,
		paltex:         nil,
		size:           [2]uint16{0, 0},
		x:              0,
		y:              0,
		tile:           notiling,
		xts:            xscl * sys.widthScale,
		xbs:            xscl * sys.widthScale,
		ys:             yscl * sys.heightScale,
		vs:             1,
		rxadd:          rxadd,
		xas:            1,
		yas:            1,
		rot:            rot,
		tint:           0,
		blendMode:      tt,
		blendAlpha:     blendAlpha,
		mask:           0,
		pfx:            pfxCopy,
		window:         window,
		rcx:            rcx,
		rcy:            rcy,
		projectionMode: projectionMode,
		fLength:        fLength * sys.heightScale,
		xOffset:        0,
		yOffset:        0,
		customShader:   shader,
	}

	for _, c := range txt {
		x += f.drawChar(x, y, xscl, yscl, bank, bt, c, pal, rp) + xscl*float32(f.Spacing[0]+spacingXAdd)
	}
}

func (f *Fnt) DrawTtf(txt string, x, y, xscl, yscl, rxadd float32, rot Rotation,
	projectionMode int32, fLength float32, align int32,
	blend bool, window *[4]int32, frgba [4]float32, trans TransType, alpha [2]int32, palfx *PalFX, spacingXAdd, advance float32, shader CustomShaderRenderData) {

	if len(txt) == 0 {
		return
	}

	if f.ttf != nil {
		f.ttf.UpdateResolution(int(sys.gameWidth), int(sys.gameHeight))
	}

	x += float32(f.offset[0])*xscl + float32(sys.gameWidth-320)/2
	//y += float32(f.offset[1]-int32(f.Size[1])+1)*yscl + float32(sys.gameHeight-240)
	rcx := x
	x += advance * xscl

	// Use same window as sprites and let the renderer handle it
	//win := [4]int32{(*window)[0], sys.scrrect[3] - ((*window)[1] + (*window)[3]),
	//	(*window)[2], (*window)[3]}

	blendMode := TT_none
	if frgba[3] < 1 {
		blendMode = TT_add
	}
	alphaVal := int32(255 * Clamp(frgba[3], float32(0), float32(1)))
	blendAlpha := [2]int32{alphaVal, 255 - alphaVal}
	if trans != TT_default {
		blendMode, blendAlpha = trans, alpha
	}

	var spfx ShaderPalFX

	if palfx != nil {
		spfx = palfx.getFinalPalFx(blendMode, blendAlpha)
	} else {
		spfx = NewShaderPalFX()
	}
	f.ttf.SetCustomShader(shader)
	// A set trans replaces the alpha of the font color and blends the text like a sprite.
	if trans != TT_default {
		renderWithBlending(func(eq BlendEquation, src, dst BlendFunc, a float32) {
			f.ttf.SetPalFX(spfx)
			f.ttf.SetBlending(eq, src, dst)
			f.ttf.SetColor(frgba[0], frgba[1], frgba[2], a)
			f.ttf.Printf(x, y, xscl, yscl, spacingXAdd, align, true, *window,
				rxadd, rot, projectionMode, fLength, rcx, y, "%s", txt)
		}, blendMode, blendAlpha, false, &spfx, true)
		return
	}
	f.ttf.SetPalFX(spfx)
	f.ttf.SetBlending(BlendAdd, BlendSrcAlpha, BlendOneMinusSrcAlpha)
	f.ttf.SetColor(frgba[0], frgba[1], frgba[2], frgba[3])
	f.ttf.Printf(x, y, xscl, yscl, spacingXAdd, align, blend, *window,
		rxadd, rot, projectionMode, fLength, rcx, y,
		"%s", txt) //x, y, scale, spacingXAdd, align, blend, window, transform, string, printf args
}

type TextSprite struct {
	ownerid        int32
	id             int32
	text, textInit string
	nameLimits     *NameLimits
	glyphSection   string
	literal        bool // user-entered text has no motif escapes or glyph tags
	glyphStoryboard *Storyboard // storyboard text reads [SceneDef] actions first
	glyphDevice    int // zero follows the last active menu device
	template       string
	params         []interface{}
	fnt            *Fnt
	bank, align    int32
	x, y           float32
	xscl, yscl     float32
	window         [4]int32
	xshear         float32
	rot            Rotation
	projection     int32
	fLength        float32
	xvel, yvel     float32
	localScale     float32
	localcoordW    int32 // Localcoord width of the text's params
	fontLocalW     int32 // Localcoord width the font was made for
	offsetX        float32
	layerno        int16
	palfx          *PalFX
	trans          TransType
	alpha          [2]int32
	frgba          [4]float32 // ttf fonts
	removetime     int32      // text sctrl
	elapsedTicks   float32
	textSpacing    [2]float32
	textDelay      float32
	textWrap       TextWrap
	vel            [2]float32
	accel          [2]float32
	friction       [2]float32
	maxDist        [2]float32
	hidewithbars   bool
	windowDefault  bool // The clip follows sys.scrrect if no window was authored.
	// initial, unscaled values
	offsetInit   [2]float32
	transInit    TransType
	alphaInit    [2]int32
	scaleInit    [2]float32
	windowInit   [4]float32
	velocityInit [2]float32
	customShader CustomShader
}

func NewTextSprite() *TextSprite {
	ts := &TextSprite{}
	ts.loadDefaults()
	return ts
}

// More like a reset but that name is taken
func (ts *TextSprite) Clear() {
	ts.loadDefaults()
}

func (ts *TextSprite) loadDefaults() {
	pfx := ts.palfx
	prm := ts.params[:0]

	*ts = TextSprite{
		id:         -1,
		align:      1,
		xscl:       1,
		yscl:       1,
		window:     sys.scrrect,
		frgba:      [...]float32{1.0, 1.0, 1.0, 1.0},
		trans:      TT_default,
		alpha:      [2]int32{255, 0},
		transInit:  TT_default,
		alphaInit:  [2]int32{255, 0},
		removetime: 1,
		localScale: 1,
		friction:   [2]float32{1.0, 1.0},
		scaleInit:  [2]float32{1.0, 1.0},
	}
	ts.windowDefault = true

	ts.params = prm

	if pfx == nil {
		ts.palfx = newPalFX()
	} else {
		ts.palfx = pfx
	}
	ts.palfx.clear()
	ts.customShader.clear()
}

// Creates a shallow copy with independent palette mapping
func (ts *TextSprite) Copy() *TextSprite {
	if ts == nil {
		return nil
	}
	// Shallow copy all value fields and pointers first.
	nt := &TextSprite{}
	*nt = *ts
	// Deep-copy PalFX so instances do not share effect state.
	if ts.palfx != nil {
		pf := newPalFX()
		*pf = *ts.palfx
		nt.palfx = pf
	}
	// sharing ts.fnt is intentional/harmless.
	return nt
}

func (ts *TextSprite) SetLocalcoord(lx, ly int32) {
	if lx <= 0 || ly <= 0 {
		return
	}
	v := float64(lx)
	if lx*3 > ly*4 {
		v = float64(ly) * 4 / 3
	}
	ts.localScale = float32(320 / v)
	ts.offsetX = localcoordOffsetX(float64(lx), v)
}

// Like SetLocalcoord but for char texts, so scaling works more like characters
func (ts *TextSprite) SetLocalcoordChar(lc [2]int32) {
	if lc[0] <= 0 {
		return
	}

	gameW := float64(sys.gameWidth)
	gameH := float64(sys.gameHeight)
	localW := float64(lc[0])

	v := gameW
	if gameW*3 > gameH*4 {
		v = gameH * 4 / 3
	}

	// Scale coordinate space so that localcoord width matches full screen width
	ts.localScale = float32(gameW / localW)
	ts.localcoordW = lc[0]

	// Shift coordinate origin to where the screen edge is, regardless of aspect ratio
	// Note: offsetX is not in local scale
	extraW := gameW - v
	ts.offsetX = float32(-extraW / 2)
}

func (ts *TextSprite) SetPos(x, y float32) {
	ts.offsetInit[0] = x
	ts.offsetInit[1] = y
	ts.x = x*ts.localScale + ts.offsetX
	ts.y = y * ts.localScale
}

func (ts *TextSprite) AddPos(x, y float32) {
	ts.x += x * ts.localScale
	ts.y += y * ts.localScale
}

func (ts *TextSprite) SetScale(xscl, yscl float32) {
	ts.scaleInit[0] = xscl
	ts.scaleInit[1] = yscl
	ts.xscl = xscl * ts.localScale
	ts.yscl = yscl * ts.localScale
}

// Sets the scale so the font looks the same in any localcoord.
func (ts *TextSprite) SetCharScale(xscl, yscl float32) {
	ts.SetScale(xscl, yscl)
	if ts.localcoordW > 0 && ts.fontLocalW > 0 {
		ratio := float32(ts.localcoordW) / float32(ts.fontLocalW)
		ts.xscl *= ratio
		ts.yscl *= ratio
	}
	if ts.fnt == sys.debugFont.fnt {
		ts.xscl *= sys.debugFont.xscl
		ts.yscl *= sys.debugFont.yscl
	}
}

// Switches to another localcoord, keeping the current params in the new one.
func (ts *TextSprite) ChangeLocalcoordChar(lc [2]int32) {
	if lc[0] <= 0 {
		return
	}
	oldScale := ts.localScale
	ts.SetLocalcoordChar(lc)
	// Rescale everything that was multiplied by the old localScale
	k := ts.localScale / oldScale
	ts.x = (ts.x-ts.offsetX)*k + ts.offsetX
	ts.y *= k
	ts.xvel *= k
	ts.yvel *= k
	ts.vel[0] *= k
	ts.vel[1] *= k
	ts.maxDist[0] *= k
	ts.maxDist[1] *= k
	ts.accel[0] *= k
	ts.accel[1] *= k
	ts.SetCharScale(ts.scaleInit[0], ts.scaleInit[1])
}

func (ts *TextSprite) SetWindow(window [4]float32) {
	if window == [4]float32{0, 0, 0, 0} {
		return
	}
	ts.windowInit = window
	ts.windowDefault = false
	ts.window = ts.drawWindow()
}

func (ts *TextSprite) drawWindow() [4]int32 {
	if ts.windowDefault {
		return sys.scrrect
	}
	if ts.windowInit == [4]float32{0, 0, 0, 0} {
		return ts.window
	}
	// Pixel bounds depend on the aspect state selected for this draw pass.
	window := ts.windowInit
	x := window[0]*ts.localScale + ts.offsetX
	y := window[1] * ts.localScale
	w := (window[2] - window[0]) * ts.localScale
	h := (window[3] - window[1]) * ts.localScale
	// Keep scissor Y consistent with the respective draw paths:
	//  - Sprite fonts (DrawText) add +(sys.gameHeight-240) to Y
	//  - TTF fonts (DrawTtf) do NOT add that offset
	if ts.fnt == nil || ts.fnt.Type != "truetype" {
		y += sys.gameHeight - 240
	}
	return screenRect(x+(sys.gameWidth-320)/2, y, w, h)
}

func (ts *TextSprite) SetColor(r, g, b, a int32) {
	ts.frgba = [4]float32{float32(r) / 255, float32(g) / 255, float32(b) / 255, float32(a) / 255}
}

// How text wraps at the right edge of its window (textwrap in motifs and the Text sctrl):
// not at all, between words, or at any character.
type TextWrap int32

const (
	TW_none TextWrap = iota
	TW_word
	TW_char
)

// Reads a textwrap value: empty, n or 0 disable wrapping, c wraps at any character,
// any other value wraps between words.
func parseTextWrap(mode string) TextWrap {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch {
	case mode == "" || mode == "0" || mode[0] == 'n':
		return TW_none
	case mode[0] == 'c':
		return TW_char
	}
	return TW_word
}

func (ts *TextSprite) SetTextWrap(mode string) {
	ts.textWrap = parseTextWrap(mode)
}

func (ts *TextSprite) SetTextSpacing(xs, ys float32) {
	ts.textSpacing = [2]float32{xs, ys} // TODO: / ts.localScale?
}

func (ts *TextSprite) SetVelocity(xvel, yvel float32) {
	ts.velocityInit[0] = xvel
	ts.velocityInit[1] = yvel
	ts.xvel = xvel * ts.localScale
	ts.yvel = yvel * ts.localScale
	ts.vel = [2]float32{}
}

func (ts *TextSprite) SetMaxDist(x, y float32) {
	ts.maxDist[0] = x * ts.localScale
	ts.maxDist[1] = y * ts.localScale
}

func (ts *TextSprite) SetAccel(xacc, yacc float32) {
	ts.accel[0] = xacc * ts.localScale
	ts.accel[1] = yacc * ts.localScale
}

func (ts *TextSprite) TextWidth(txt string) float32 {
	if ts.fnt == nil {
		return 0
	}
	txt = decodeShiftJIS(txt)
	if !ts.literal && strings.Contains(txt, "<") {
		return ts.glyphTextWidth(ts.glyphRuns(txt))
	}
	spacingXAdd := int32(math.Round(float64(ts.textSpacing[0])))
	return ts.fnt.lineWidth(txt, ts.bank, spacingXAdd, ts.yscl)
}

func (ts *TextSprite) getLineLength(windowWrap bool) int32 {
	// Compute the available line length in the same coordinate space that TextWidth() use ("local 320" space).
	if ts.fnt == nil {
		return 0
	}

	// Base "full screen" width in text space. Character texts use their own localcoord.
	lcWidth := float32(sys.motif.Info.Localcoord[0])
	if ts.localcoordW > 0 {
		lcWidth = float32(ts.localcoordW)
	}
	if ts.localScale > 0 {
		lcWidth = lcWidth * ts.localScale
	}
	// Window boundaries expressed in text space.
	var left, right float32
	if windowWrap && ts.windowInit != [4]float32{0, 0, 0, 0} && ts.localScale > 0 {
		// windowInit is in motif localcoords; convert to text space.
		left = ts.windowInit[0]*ts.localScale + ts.offsetX
		right = ts.windowInit[2]*ts.localScale + ts.offsetX
	} else {
		// No explicit window: use the whole localcoord width.
		left = ts.offsetX
		right = left + lcWidth
	}

	switch ts.align {
	case 1: // left
		return int32(math.Round(float64(right - ts.x)))
	case 0: // center
		leftCap := float64(ts.x - left)
		rightCap := float64(right - ts.x)
		return int32(math.Round(math.Min(leftCap, rightCap) * 2))
	default: // right
		return int32(math.Round(float64(ts.x - left)))
	}
}

// Drawing and mouse hit testing use the same label, including any ellipsis.
func (ts *TextSprite) displayText() string {
	text := strings.ReplaceAll(ts.text, "\t", "    ")
	if !ts.literal {
		text = strings.ReplaceAll(decodeShiftJIS(text), "\\n", "\n")
	}
	limits := ts.nameLimits
	if limits == nil {
		return text
	}
	// Measure the complete label with its ellipsis so spacing and kerning count
	fits := func(s string) bool {
		if limits.MaxChars > 0 && utf8.RuneCountInString(s) > limits.MaxChars {
			return false
		}
		return limits.MaxWidth <= 0 || ts.TextWidth(s)*Abs(ts.scaleInit[0]) <= limits.MaxWidth
	}
	if fits(text) {
		return text
	}

	ellipsis := limits.Ellipsis
	if !fits(ellipsis) {
		// A very narrow slot may only fit part of the ellipsis
		text, ellipsis = ellipsis, ""
	}
	runes := []rune(text)
	n := sort.Search(len(runes), func(i int) bool {
		return !fits(string(runes[:i+1]) + ellipsis)
	})
	return string(runes[:n]) + ellipsis
}

// Wraps the fullLine text based on the typedLen and other parameters
func (ts *TextSprite) wrapText(fullLine string, typedLen int) {
	// If typedLen <= 0, nothing to display
	if ts.fnt == nil || ts.drawWindow()[2] <= 0 {
		return
	}
	// If typing hasn't started yet, make sure nothing is shown.
	if typedLen <= 0 {
		ts.text = ""
		return
	}
	// Callers count the runes of the text as written, where each invalid UTF-8 byte is one rune
	if !utf8.ValidString(fullLine) {
		end := 0
		for i := 0; i < typedLen && end < len(fullLine); i++ {
			_, size := utf8.DecodeRuneInString(fullLine[end:])
			end += size
		}
		typedLen = utf8.RuneCountInString(decodeShiftJIS(fullLine[:end]))
		fullLine = decodeShiftJIS(fullLine)
	}

	// Recognized inline tags are indivisible when wrapping or revealing text.
	// Keep the source-rune cursor used by dialogue and storyboard timing.
	tagLength := func(s string) int {
		if ts.literal || len(s) == 0 || s[0] != '<' {
			return 0
		}
		end := strings.IndexByte(s, '>')
		if end < 0 {
			return 0
		}
		tag := s[1:end]
		if tag == "/" {
			return end + 1
		}
		if _, ok := colorTag(tag); ok {
			return end + 1
		}
		if _, ok := ts.resolveGlyph(tag); ok {
			return end + 1
		}
		return 0
	}

	// Return the byte index after at most n source runes, stopping before a tag
	// whose closing bracket has not been reached by the typewriter yet.
	toByteIndex := func(s string, n int) int {
		if n <= 0 {
			return 0
		}
		count := 0
		for idx := 0; idx < len(s); {
			if count == n {
				return idx
			}
			if size := tagLength(s[idx:]); size > 0 {
				runes := utf8.RuneCountInString(s[idx : idx+size])
				if count+runes > n {
					return idx
				}
				count += runes
				idx += size
				continue
			}
			_, size := utf8.DecodeRuneInString(s[idx:])
			count++
			idx += size
		}
		return len(s)
	}
	runePrefix := func(s string, n int) string {
		end := toByteIndex(s, n)
		if end > len(s) {
			end = len(s)
		}
		return s[:end]
	}

	type wrapTokenKind int
	const (
		wrapTokenWord wrapTokenKind = iota
		wrapTokenSpaces
		wrapTokenNewline
	)
	type wrapToken struct {
		kind     wrapTokenKind
		text     string // visible/raw text chunk (for newline this is "")
		rawRunes int    // how many source runes this token consumes
	}

	// Tokenize the RAW source text, preserving spaces and treating "\n" as a control token.
	tokenize := func(s string) []wrapToken {
		var out []wrapToken
		for i := 0; i < len(s); {
			// Escaped newline sequence in source text.
			if strings.HasPrefix(s[i:], "\\n") {
				out = append(out, wrapToken{kind: wrapTokenNewline, rawRunes: 2})
				i += 2
				continue
			}

			r, size := utf8.DecodeRuneInString(s[i:])
			switch r {
			case '\n':
				out = append(out, wrapToken{kind: wrapTokenNewline, rawRunes: 1})
				i += size
				continue
			case ' ', '\t':
				start := i
				rawRunes := 0
				for i < len(s) {
					if strings.HasPrefix(s[i:], "\\n") {
						break
					}
					rr, ss := utf8.DecodeRuneInString(s[i:])
					if rr != ' ' && rr != '\t' {
						break
					}
					i += ss
					rawRunes++
				}
				out = append(out, wrapToken{
					kind:     wrapTokenSpaces,
					text:     s[start:i],
					rawRunes: rawRunes,
				})
				continue
			default:
				start := i
				rawRunes := 0
				for i < len(s) {
					if strings.HasPrefix(s[i:], "\\n") {
						break
					}
					if ts.textWrap == TW_char && rawRunes > 0 {
						break
					}
					if size := tagLength(s[i:]); size > 0 {
						rawRunes += utf8.RuneCountInString(s[i : i+size])
						i += size
						continue
					}
					rr, ss := utf8.DecodeRuneInString(s[i:])
					if rr == '\n' || rr == ' ' || rr == '\t' {
						break
					}
					i += ss
					rawRunes++
				}
				out = append(out, wrapToken{
					kind:     wrapTokenWord,
					text:     s[start:i],
					rawRunes: rawRunes,
				})
			}
		}
		return out
	}

	// No wrapping: cut to typedLen, omit a trailing '\' before a pending "\n"
	if ts.textWrap == TW_none {
		endByte := toByteIndex(fullLine, typedLen)
		if endByte > len(fullLine) {
			endByte = len(fullLine)
		}
		// Avoid showing a dangling '\' if the next byte is 'n'
		if endByte > 0 && endByte < len(fullLine) &&
			fullLine[endByte-1] == '\\' && fullLine[endByte] == 'n' {
			endByte--
		}
		ts.text = fullLine[:endByte]
		return
	}

	lineLen := ts.getLineLength(true)

	measureWidth := func(text string) int32 {
		text = strings.ReplaceAll(text, "\t", "    ")
		return int32(math.Round(float64(ts.TextWidth(text)) * float64(ts.xscl)))
	}

	tokens := tokenize(fullLine)

	var result strings.Builder
	var currentLine strings.Builder
	remaining := typedLen

	pendingSpaces := ""
	pendingSpacesRunes := 0

	flushPendingVisible := func() bool {
		if pendingSpacesRunes <= 0 {
			return true
		}
		show := pendingSpacesRunes
		if remaining < show {
			show = remaining
		}
		if show > 0 {
			currentLine.WriteString(runePrefix(pendingSpaces, show))
			remaining -= show
		}
		if show < pendingSpacesRunes {
			return false
		}
		pendingSpaces = ""
		pendingSpacesRunes = 0
		return true
	}

loop:
	for _, tok := range tokens {
		if remaining <= 0 {
			break
		}

		switch tok.kind {
		case wrapTokenSpaces:
			pendingSpaces += tok.text
			pendingSpacesRunes += tok.rawRunes

		case wrapTokenNewline:
			// Spaces before an explicit newline are real typed characters and must be preserved.
			if !flushPendingVisible() {
				break loop
			}
			// Do not emit the line break until the whole control sequence is consumed.
			if remaining < tok.rawRunes {
				break loop
			}

			result.WriteString(currentLine.String())
			result.WriteString("\n")
			currentLine.Reset()
			remaining -= tok.rawRunes

		case wrapTokenWord:
			// Decide line placement using the full word before drawing any part of it.
			if currentLine.Len() > 0 {
				candidate := currentLine.String() + pendingSpaces + tok.text
				if measureWidth(candidate) > lineLen {
					result.WriteString(currentLine.String())
					result.WriteString("\n")
					currentLine.Reset()

					// Inter-word spaces consumed before a wrapped word remain invisible,
					// but they still consume typing time from the source text.
					if pendingSpacesRunes > 0 {
						if remaining < pendingSpacesRunes {
							break loop
						}
						remaining -= pendingSpacesRunes
						pendingSpaces = ""
						pendingSpacesRunes = 0
					}
				}
			}

			if !flushPendingVisible() {
				break loop
			}

			show := tok.rawRunes
			if remaining < show {
				show = remaining
			}
			if show > 0 {
				currentLine.WriteString(runePrefix(tok.text, show))
				remaining -= show
			}
			if show < tok.rawRunes {
				break loop
			}
		}
	}

	// Trailing spaces at end-of-text should be preserved.
	if remaining > 0 && pendingSpacesRunes > 0 {
		_ = flushPendingVisible()
	}

	result.WriteString(currentLine.String())
	ts.text = strings.TrimRight(result.String(), "\n")
}

// Advances a "typewriter" cursor (typedLen / charDelayCounter / lineFullyRendered)
// for a given line of text. It does not touch ts.text directly; callers are expected to feed the
// resulting typedLen into wrapText() or their own rendering logic.
func StepTypewriter(fullLine string, typedLen *int, charDelayCounter *int32,
	lineFullyRendered *bool, delay float32) {

	// Empty line: trivially "done".
	if fullLine == "" {
		*typedLen = 0
		*lineFullyRendered = true
		*charDelayCounter = 0
		return
	}

	totalRunes := utf8.RuneCountInString(fullLine)

	// textdelay <= 0 means "show everything immediately"
	if delay <= 0 {
		*typedLen = totalRunes
		*charDelayCounter = 0
		*lineFullyRendered = true
		return
	}

	if *typedLen > totalRunes {
		*typedLen = totalRunes
	}
	if *lineFullyRendered {
		return
	}
	if *charDelayCounter <= 0 {
		*typedLen++
		d := int32(delay)
		if d <= 0 {
			d = 1
		}
		*charDelayCounter = d - 1
	} else {
		*charDelayCounter--
	}
	if *typedLen >= totalRunes {
		*typedLen = totalRunes
		*lineFullyRendered = true
	}
}

func (ts *TextSprite) updateVel() {
	// candidate new displacement
	nx := ts.vel[0] + ts.xvel
	ny := ts.vel[1] + ts.yvel

	// clamp to maxDist per axis, if set (non-zero)
	if ts.maxDist[0] != 0 {
		lim := ts.maxDist[0]
		if (lim > 0 && nx >= lim) || (lim < 0 && nx <= lim) {
			nx = lim
			ts.xvel = 0
		}
	}
	if ts.maxDist[1] != 0 {
		lim := ts.maxDist[1]
		if (lim > 0 && ny >= lim) || (lim < 0 && ny <= lim) {
			ny = lim
			ts.yvel = 0
		}
	}

	ts.vel[0] = nx
	ts.vel[1] = ny

	// apply friction/accel only while we're within the maxDist on that axis
	if ts.maxDist[0] == 0 ||
		math.Abs(float64(ts.vel[0])) < math.Abs(float64(ts.maxDist[0])) {
		ts.xvel *= ts.friction[0]
		ts.xvel += ts.accel[0]
		if math.Abs(float64(ts.xvel)) < 0.1 && math.Abs(float64(ts.friction[0])) < 1 {
			ts.xvel = 0
		}
	} else {
		ts.xvel = 0
	}

	if ts.maxDist[1] == 0 ||
		math.Abs(float64(ts.vel[1])) < math.Abs(float64(ts.maxDist[1])) {
		ts.yvel *= ts.friction[1]
		ts.yvel += ts.accel[1]
		if math.Abs(float64(ts.yvel)) < 0.1 && math.Abs(float64(ts.friction[1])) < 1 {
			ts.yvel = 0
		}
	} else {
		ts.yvel = 0
	}
}

func (ts *TextSprite) Update() {
	ts.elapsedTicks++
	ts.updateVel()
	if ts.palfx != nil {
		ts.palfx.step()
	}

	// Shader time and animation
	if ts.customShader.time > 0 {
		ts.customShader.time--
		if ts.customShader.time == 0 {
			ts.customShader.clear()
		}
	}
	if ts.customShader.name != "" {
		ts.customShader.sTime++
		ts.customShader.tex1.step()
		ts.customShader.tex2.step()
	}
}

func (ts *TextSprite) Draw(ln int16) {
	ts.draw(ln, nil)
}

func (ts *TextSprite) draw(ln int16, clip *[4]int32) {
	if sys.frameSkip || ts.layerno != ln || ts.fnt == nil || len(ts.text) == 0 {
		return
	}

	if ts.hidewithbars && sys.shouldHideWithBars() {
		return
	}

	window := ts.drawWindow()
	if clip != nil {
		window = intersectRect(window, *clip)
	}

	ts.drawGlyphText(ts.displayText(), window)
}

// A piece of text, or a single inline glyph sprite.
type glyphRun struct {
	text  string
	anim  *Animation
	color glyphColor
}

type glyphColor struct {
	rgba     [4]float32
	active   bool
	hasAlpha bool // RRGGBBAA. Otherwise the text keeps its own alpha.
}

// Text color with the tag's color applied.
func (c glyphColor) apply(frgba [4]float32) [4]float32 {
	if c.active {
		copy(frgba[:3], c.rgba[:3])
		if c.hasAlpha {
			frgba[3] = c.rgba[3]
		}
	}
	return frgba
}

// Input names refer directly to [Glyphs]. A glyph pack overrides only the group
// and the image numbers that differ from the base keyboard or gamepad artwork.
func (ts *TextSprite) bindingGlyph(token string, keyboard bool) []glyphRun {
	m := &sys.motif
	// Gamepad artwork shows the label printed on the button. The pack's layout wins,
	// so picking a pack also fixes the labels of a pad SDL doesn't recognize.
	if device := sys.glyphDevice(ts.glyphDevice); !keyboard && device != nil && device.Joy >= 0 {
		style := ""
		if variant := m.ControllerGlyphs.Controller[input.GlyphPack(device, &m.ControllerGlyphs)]; variant != nil {
			style = variant.Face
		}
		if style == "" {
			style = input.FaceStyle(device.Joy)
		}
		token = FaceLabel(strings.ToLower(style), token)
	}
	name := "gamepad." + token
	kind := "gamepad"
	if keyboard {
		name = "keyboard." + token
		kind = "keyboard"
	}
	if base := m.glyph(name); base != nil {
		device := sys.glyphDevice(ts.glyphDevice)
		set := input.GlyphPack(device, &m.ControllerGlyphs)
		if device != nil && glyphDeviceType(device) != kind {
			// Text naming the other kind's tokens never borrows this device's pack.
			set = ""
		}
		fallback := "generic"
		if keyboard {
			fallback = "keyboard"
		}
		for _, id := range []string{set, fallback} {
			variant := m.ControllerGlyphs.Controller[id]
			if variant == nil || !strings.EqualFold(variant.Type, kind) {
				continue
			}
			group, index := base.Spr[0], base.Spr[1]
			if variant.Group >= 0 {
				group = variant.Group
			}
			tokens := variant.Gamepad
			if keyboard {
				tokens = variant.Key
			}
			if value, ok := tokens[token]; ok {
				index = value
			}
			if a := m.glyphAnimation(group, index); a != nil {
				return []glyphRun{{anim: a}}
			}
		}
	}
	if a := m.namedGlyph(name); a != nil {
		return []glyphRun{{anim: a}}
	}
	return []glyphRun{{text: token}}
}

// Glyph of the physical input behind a virtual control, found through the device's Controller Mapping.
// Remote players and raw joysticks, whose inputs have no artwork, get the standard controller artwork.
func (ts *TextSprite) virtualGlyph(vc VirtualControl) []glyphRun {
	device := sys.glyphDevice(ts.glyphDevice)
	if device == nil || !device.Connected || device.Raw {
		return ts.bindingGlyph(vc.String(), false)
	}
	token := sys.inputCfg.mapping(device)[vc]
	if token == "" || token == "-" {
		return nil
	}
	if device.Joy >= 0 && isRawControl(token) {
		token = vc.String()
	}
	return ts.bindingGlyph(token, device.Joy < 0)
}

// Glyph of an engine button. Keyboards show the bound key, gamepads go Button Setup ->
// virtual control -> physical input.
func (ts *TextSprite) inputGlyph(key string) []glyphRun {
	field := map[string]string{"U": "up", "D": "down", "L": "left", "B": "left",
		"R": "right", "F": "right", "s": "start", "m": "menu"}[key]
	if field == "" {
		field = key
	}
	setup := sys.participantSetup(0)
	if sys.netplay() && sys.menuPlayer > 0 {
		setup = sys.channelSetup(sys.uiControllerKey(sys.menuPlayer - 1))
	} else if device := sys.glyphDevice(ts.glyphDevice); device != nil {
		setup = sys.deviceSetup(device)
	}
	for i, name := range engineButtonNames {
		if name != field {
			continue
		}
		if setup.keyboard {
			if len(setup.keys[i]) == 0 {
				return nil
			}
			return ts.bindingGlyph(KeyToString(setup.keys[i][0]), true)
		}
		if len(setup.controls[i]) == 0 {
			return nil
		}
		return ts.virtualGlyph(setup.controls[i][0])
	}
	return []glyphRun{{text: key}}
}

// Reads a motif action, preferring the screen this text belongs to.
func (ts *TextSprite) glyphAction(path string) ([]string, error) {
	if strings.HasPrefix(path, "player.") {
		side := TS_Left
		if device := sys.glyphDevice(ts.glyphDevice); device != nil {
			if owner := sys.inputs.owner(device.ID); owner >= 0 && sys.inputs.Participants[owner].Side != TS_None {
				side = sys.inputs.Participants[owner].Side
			}
		}
		if nc := sys.inputConnection(); nc != nil {
			side = TeamSide(nc.locIn%2 + 1)
		}
		path = fmt.Sprintf("p%d.%s", side, strings.TrimPrefix(path, "player."))
	}
	lookup := func(obj interface{}, query string) ([]string, bool) {
		value, err := GetValue(obj, query)
		action, ok := value.([]string)
		return action, err == nil && ok
	}
	if ts.glyphStoryboard != nil {
		if action, ok := lookup(ts.glyphStoryboard, "scenedef."+path+".action"); ok {
			return action, nil
		}
	}
	for scope := ts.glyphSection; scope != ""; {
		if action, ok := lookup(&sys.motif, scope+"."+path+".action"); ok {
			return action, nil
		}
		if i := strings.LastIndex(scope, "."); i >= 0 {
			scope = scope[:i]
		} else {
			break
		}
	}
	if action, ok := lookup(&sys.motif, path+".action"); ok {
		return action, nil
	}
	return nil, fmt.Errorf("%s is not an action", path)
}

// Turns one <...> tag into a glyph or its text fallback. Unknown tags stay in the text as written.
func (ts *TextSprite) resolveGlyph(tag string) ([]glyphRun, bool) {
	// Nothing to look up before a motif is loaded.
	if sys.motif.IniFile == nil {
		return nil, false
	}
	tag = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(tag, "&lt;", "<"), "&gt;", ">"), "&amp;", "&")
	if strings.HasPrefix(tag, "input:") {
		return ts.inputGlyph(strings.TrimPrefix(tag, "input:")), true
	}
	if strings.HasPrefix(tag, "key:") {
		return ts.bindingGlyph(strings.TrimPrefix(tag, "key:"), true), true
	}
	// <control:A> names action tokens directly, as an action would list them.
	if strings.HasPrefix(tag, "control:") {
		tokens := strings.Split(strings.TrimPrefix(tag, "control:"), ",")
		for i := range tokens {
			tokens[i] = strings.TrimSpace(tokens[i])
		}
		return ts.actionGlyphs(tokens), true
	}
	if strings.HasPrefix(tag, "virtual:") {
		token := strings.TrimSpace(strings.TrimPrefix(tag, "virtual:"))
		// Raw joystick inputs have no artwork.
		if isRawControl(token) {
			return []glyphRun{{text: token}}, true
		}
		return ts.bindingGlyph(parseVirtualControl(token).String(), false), true
	}
	// <controllericon> draws the icon of this device's glyph pack; <controllericon:name> a given pack.
	if tag == "controllericon" || strings.HasPrefix(tag, "controllericon:") {
		set := strings.TrimPrefix(strings.TrimPrefix(tag, "controllericon"), ":")
		if set == "" {
			device := sys.glyphDevice(ts.glyphDevice)
			set = input.GlyphPack(device, &sys.motif.ControllerGlyphs)
		}
		if a := sys.motif.glyphPackIcon(strings.ToLower(set)); a != nil {
			return []glyphRun{{anim: a}}, true
		}
		return nil, true
	}
	if strings.HasPrefix(tag, "action:") {
		var tokens []string
		paths := strings.Split(strings.TrimPrefix(tag, "action:"), ",")
		for _, path := range paths {
			action, err := ts.glyphAction(strings.TrimSpace(path))
			if err != nil {
				return nil, false
			}
			tokens = append(tokens, action...)
		}
		// Several actions show their directions in one order: up, down, left, right.
		if len(paths) > 1 {
			order := map[VirtualControl]int{
				VC_DP_U: 0, VC_LS_YN: 0, VC_RS_YN: 0, VC_DP_D: 1, VC_LS_YP: 1, VC_RS_YP: 1,
				VC_DP_L: 2, VC_LS_XN: 2, VC_RS_XN: 2, VC_DP_R: 3, VC_LS_XP: 3, VC_RS_XP: 3,
			}
			sort.SliceStable(tokens, func(i, j int) bool {
				a, aok := order[parseVirtualControl(tokens[i])]
				b, bok := order[parseVirtualControl(tokens[j])]
				return aok && (!bok || a < b)
			})
		}
		return ts.actionGlyphs(tokens), true
	}
	// <glyph:NAME> draws a [Glyphs] entry as it is, without Command Display.
	if strings.HasPrefix(tag, "glyph:") {
		if a := sys.motif.namedGlyph(strings.TrimPrefix(tag, "glyph:")); a != nil {
			return []glyphRun{{anim: a}}, true
		}
		return nil, true
	}
	// Command Display set to Mapping shows the key or button bound to the engine button.
	if button, ok := sys.motif.ControllerGlyphs.Command[tag]; ok && sys.cfg.Input.CommandMapping {
		if device := sys.glyphDevice(ts.glyphDevice); device != nil && device.Connected {
			if runs := ts.inputGlyph(button); len(runs) == 1 && runs[0].anim != nil {
				return runs, true
			}
		}
	}
	if a := sys.motif.namedGlyph(tag); a != nil {
		return []glyphRun{{anim: a}}, true
	}
	return nil, false
}

// The glyphs of an action's tokens. A keyboard shows its KEY: tokens and the mouse its
// MOUSE: tokens, and an action with only those shows them on every device.
func (ts *TextSprite) actionGlyphs(tokens []string) []glyphRun {
	// The left stick usually repeats the d-pad in an action; show the d-pad only.
	listed := make(map[VirtualControl]bool)
	for _, token := range tokens {
		listed[parseVirtualControl(token)] = true
	}
	dpad := map[VirtualControl]VirtualControl{VC_LS_YN: VC_DP_U, VC_LS_YP: VC_DP_D, VC_LS_XN: VC_DP_L, VC_LS_XP: VC_DP_R}
	device := sys.glyphDevice(ts.glyphDevice)
	hasKey, hasMouse, hasVirtual := false, false, false
	for _, token := range tokens {
		if _, ok := actionKey(token); ok {
			hasKey = true
		} else if _, ok := actionMouse(token); ok {
			hasMouse = true
		} else if _, ok := actionButton(token); ok || parseVirtualControl(token) != VC_None {
			hasVirtual = true
		}
	}
	mouseOnly := hasMouse && (sys.hintGlyphPack(device) == "mouse" || !hasKey && !hasVirtual)
	keysOnly := !mouseOnly && hasKey && (device == nil || device.Joy < 0 || !hasVirtual)
	var runs []glyphRun
	for _, token := range tokens {
		if button, ok := actionMouse(token); ok {
			if mouseOnly {
				runs = append(runs, ts.mouseGlyph(button)...)
			}
		} else if mouseOnly {
			continue
		} else if key, ok := actionKey(token); ok {
			if keysOnly {
				runs = append(runs, ts.bindingGlyph(KeyToString(key), true)...)
			}
		} else if keysOnly {
			continue
		} else if button, ok := actionButton(token); ok {
			runs = append(runs, ts.inputGlyph(engineButtonNames[button])...)
		} else if vc := parseVirtualControl(token); vc != VC_None {
			if d, ok := dpad[vc]; ok && listed[d] {
				continue
			}
			runs = append(runs, ts.virtualGlyph(vc)...)
		} else if len(tokens) == 1 {
			runs = append(runs, glyphRun{text: token})
		}
	}
	return runs
}

// A mouse button from [Glyphs] <mouse.LEFT> and so on, or its name.
func (ts *TextSprite) mouseGlyph(button int) []glyphRun {
	if a := sys.motif.namedGlyph("mouse." + mouseButtonNames[button]); a != nil {
		return []glyphRun{{anim: a}}
	}
	return []glyphRun{{text: mouseButtonNames[button]}}
}

// Splits text into colored runs and inline glyphs.
func (ts *TextSprite) glyphRuns(text string) []glyphRun {
	color := glyphColor{}
	return ts.glyphRunsColored(text, &color)
}

// Parses <color:RRGGBB> and <color:RRGGBBAA>. Legacy <#...> tags are read leniently, as in 1.0.
func colorTag(tag string) (glyphColor, bool) {
	channel := func(hex string, i int) (float32, bool) {
		v, err := strconv.ParseUint(hex[min(i, len(hex)):min(i+2, len(hex))], 16, 8)
		return float32(v) / 255, err == nil
	}
	c := glyphColor{active: true}
	if hex, ok := strings.CutPrefix(tag, "color:"); ok {
		if len(hex) != 6 && len(hex) != 8 {
			return glyphColor{}, false
		}
		for i := 0; i < len(hex); i += 2 {
			v, ok := channel(hex, i)
			if !ok {
				return glyphColor{}, false
			}
			c.rgba[i/2] = v
		}
		c.hasAlpha = len(hex) == 8
		return c, true
	}
	hex, ok := strings.CutPrefix(tag, "#")
	if !ok || hex == "" {
		return glyphColor{}, false
	}
	for _, r := range hex {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return glyphColor{}, false
		}
	}
	// A missing or invalid channel is 255.
	hex = strings.TrimPrefix(hex, "0x")
	for i := 0; i < 4; i++ {
		v, ok := channel(hex, i*2)
		if !ok {
			v = 1
		}
		c.rgba[i] = v
	}
	c.hasAlpha = len(hex) > 6
	return c, true
}

func (ts *TextSprite) glyphRunsColored(text string, color *glyphColor) []glyphRun {
	var runs []glyphRun
	appendRuns := func(parts ...glyphRun) {
		for _, part := range parts {
			if part.anim == nil && part.text == "" {
				continue
			}
			part.color = *color
			if n := len(runs); n > 0 && runs[n-1].anim == nil && part.anim == nil && runs[n-1].color == part.color {
				runs[n-1].text += part.text
			} else {
				runs = append(runs, part)
			}
		}
	}
	for len(text) > 0 {
		start := strings.IndexByte(text, '<')
		if start < 0 {
			appendRuns(glyphRun{text: text})
			break
		}
		end := strings.IndexByte(text[start:], '>')
		if end < 0 {
			appendRuns(glyphRun{text: text})
			break
		}
		end += start
		if start > 0 {
			appendRuns(glyphRun{text: text[:start]})
		}
		tag := text[start+1 : end]
		if tag == "/" {
			*color = glyphColor{}
		} else if c, ok := colorTag(tag); ok {
			*color = c
		} else if g, ok := ts.resolveGlyph(tag); ok {
			appendRuns(g...)
		} else {
			appendRuns(glyphRun{text: text[start : end+1]})
		}
		text = text[end+1:]
	}
	return runs
}

// Width of a glyph scaled to the font height, in text units.
func (ts *TextSprite) glyphWidth(a *Animation) float32 {
	if a == nil || a.spr == nil || a.spr.Size[1] == 0 || ts.xscl == 0 {
		return 0
	}
	return float32(ts.fnt.Size[1]) * float32(a.spr.Size[0]) / float32(a.spr.Size[1]) * ts.fnt.glyphScale[0] * Abs(ts.yscl/ts.xscl)
}

// Apply configured glyph spacing once at any text/glyph or glyph/glyph boundary.
// Like the font's own spacing it is in font pixels, so it follows the text scale.
func (ts *TextSprite) glyphRunSpacing(run, next glyphRun) float32 {
	if run.anim != nil || next.anim != nil {
		return ts.fnt.glyphSpacing
	}
	spacing := float32(math.Round(float64(ts.textSpacing[0])))
	if ts.fnt.Type != "truetype" {
		spacing += float32(ts.fnt.Spacing[0])
	}
	return spacing
}

func (ts *TextSprite) glyphTextWidth(runs []glyphRun) float32 {
	var width float32
	spacing := int32(math.Round(float64(ts.textSpacing[0])))
	for i, run := range runs {
		if i > 0 {
			width += ts.glyphRunSpacing(runs[i-1], run)
		}
		width += ts.glyphWidth(run.anim) + ts.fnt.lineWidth(run.text, ts.bank, spacing, ts.yscl)
	}
	return width
}

// How far glyphs reach below the bottom of the text line.
func (ts *TextSprite) glyphDescent() float32 {
	if ts.fnt.Type != "truetype" || ts.fnt.ttf == nil {
		return 0
	}
	metrics := ts.fnt.ttf.Metrics()
	if height := metrics.Ascent + metrics.Descent; height > 0 {
		// TrueType glyphs sit partly below the baseline, like the font's letters.
		return float32(ts.fnt.Size[1]) * float32(metrics.Descent) / float32(height) * ts.yscl
	}
	return 0
}

// Top and bottom of a text line, made taller to fit its glyphs.
// Measured from the top of the line, so top is negative if a glyph sticks out above.
func (ts *TextSprite) glyphLineExtent(line string, height float32) (top, bottom float32) {
	bottom = height
	if ts.literal || !strings.Contains(line, "<") {
		return
	}
	for _, run := range ts.glyphRuns(line) {
		if run.anim == nil || run.anim.spr == nil || run.anim.spr.Size[1] == 0 {
			continue
		}
		// All glyphs have the same height, so checking one is enough.
		glyphBottom := height + ts.glyphDescent() + ts.fnt.glyphOffset[1]*ts.localScale
		glyphTop := glyphBottom - float32(ts.fnt.Size[1])*ts.yscl*ts.fnt.glyphScale[1]
		return min(0, glyphTop), max(height, glyphBottom)
	}
	return
}

// Draws text with inline glyphs. Glyph anims are copied first, because the same glyph
// can appear on several rows with different alpha.
func (ts *TextSprite) drawGlyphText(text string, window [4]int32) {
	if ts.xscl == 0 || ts.yscl == 0 {
		return
	}
	f := ts.fnt
	fLength := ts.focalLength()
	// Bottom of a line and its rotation point below y, as DrawText places a bitmap cell.
	bottom := float32(f.offset[1]+1) * ts.yscl
	yOffset := sys.gameHeight - 240
	pivotY := float32(f.offset[1]-int32(f.Size[1])+1)*ts.yscl + yOffset
	if f.Type == "truetype" {
		// TrueType y is a baseline, and DrawTtf has no bitmap screen offset.
		bottom, yOffset, pivotY = ts.glyphDescent(), 0, 0
	}
	// "phantom pixel" adjustment to match mugen flipping behavior (extra pixel)
	var phantomX float32
	if ts.align == -1 {
		phantomX = ts.localScale
	}
	// Number of characters still to draw, for the typewriter effect.
	remaining := math.MaxInt
	if ts.textDelay > 0 {
		remaining = int((ts.elapsedTicks + ts.textDelay) / ts.textDelay)
	}
	spacing := int32(math.Round(float64(ts.textSpacing[0])))
	color := glyphColor{}
	for i, line := range strings.Split(text, "\n") {
		runs := []glyphRun{{text: line}}
		if !ts.literal && strings.Contains(line, "<") {
			runs = ts.glyphRunsColored(line, &color)
		} else {
			runs[0].color = color
		}
		x := ts.x + ts.vel[0] + phantomX
		y := ts.y + ts.vel[1] + float32(i)*(float32(f.Size[1])+float32(f.Spacing[1])+ts.textSpacing[1])*ts.yscl
		// Every run is drawn from the same line start and rotation point, moved along the
		// line by advance (font pixels). Alignment uses the width of the whole line.
		var advance float32
		if ts.align == 0 {
			advance = -ts.glyphTextWidth(runs) / 2
		} else if ts.align == -1 {
			advance = -ts.glyphTextWidth(runs)
		}
		for n, run := range runs {
			if remaining <= 0 {
				return
			}
			if n > 0 {
				advance += ts.glyphRunSpacing(runs[n-1], run)
			}
			if run.anim != nil && run.anim.spr != nil {
				ts.drawGlyph(*run.anim, run.color, x, y, advance, bottom, pivotY, float32(yOffset), window)
				advance += ts.glyphWidth(run.anim)
				remaining--
			}
			if run.text != "" && remaining > 0 {
				visible := run.text
				if ts.textDelay > 0 {
					for i := range visible {
						if remaining == 0 {
							visible = visible[:i]
							break
						}
						remaining--
					}
				}
				xpos := x + ts.xshear*float32(f.offset[1])*ts.yscl
				frgba := run.color.apply(ts.frgba)
				if f.Type == "truetype" {
					f.DrawTtf(visible, xpos, y, ts.xscl, ts.yscl, -ts.xshear, ts.rot, ts.projection, fLength, 1, true, &window, frgba, ts.trans, ts.alpha, ts.palfx, float32(spacing), advance, ts.customShader.renderData(true))
				} else {
					f.DrawText(visible, xpos, y, ts.xscl, ts.yscl, -ts.xshear, ts.rot, ts.projection, fLength, ts.bank, 1, &window, frgba, ts.trans, ts.alpha, ts.palfx, spacing, advance, ts.customShader.renderData(true))
				}
				if n+1 < len(runs) && remaining > 0 {
					advance += f.lineWidth(visible, ts.bank, spacing, ts.yscl)
				}
			}
		}
	}
}

// Focal length in drawing units. Like position and scale, it's given in localcoord units
func (ts *TextSprite) focalLength() float32 {
	fLength := ts.fLength
	if fLength <= 0 {
		// Default focal length, scaled to the localcoord
		if ts.localcoordW > 0 {
			// Char texts scale like chars
			fLength = 512 * float32(ts.localcoordW) / 320
		} else {
			// Text localScale converts the other way from anim localScale, hence the division
			fLength = 512 / ts.localScale
		}
	}
	return fLength * ts.localScale
}

// Draws one inline glyph advance font pixels along the line that starts at x, y.
func (ts *TextSprite) drawGlyph(a Animation, color glyphColor, x, y, advance, bottom, pivotY, yOffset float32, window [4]int32) {
	f := ts.fnt
	// Flipped text mirrors its glyphs too.
	scale := float32(f.Size[1]) * Abs(ts.yscl) / float32(a.spr.Size[1])
	xs, ys := scale*f.glyphScale[0]*Sign(ts.xscl), scale*f.glyphScale[1]*Sign(ts.yscl)
	// Glyphs take the color of the text around them, like sprite font characters.
	rgba := color.apply(ts.frgba)
	a.transType = TT_add
	a.srcAlpha = int16(255 * Clamp(rgba[3], float32(0), float32(1)))
	a.dstAlpha = 255 - a.srcAlpha
	if ts.trans != TT_default {
		a.transType = ts.trans
		a.srcAlpha, a.dstAlpha = int16(ts.alpha[0]), int16(ts.alpha[1])
	}
	// Unrotated bitmap text is mirrored around its start, so a flipped line still runs to the right.
	step := ts.xscl
	if f.Type != "truetype" && ts.rot.IsZero() {
		step = Abs(ts.xscl)
	}
	lineX := x + float32(f.offset[0])*ts.xscl + (sys.gameWidth-320)/2
	// Align the glyph's bottom independently of its SFF axes.
	xpos := lineX + advance*step + float32(a.spr.Offset[0])*xs + f.glyphOffset[0]*ts.localScale
	ypos := y + bottom + float32(int32(a.spr.Offset[1])-int32(a.spr.Size[1]))*ys + f.glyphOffset[1]*ts.localScale + yOffset
	xpos += ts.xshear * float32(a.spr.Offset[1]) * ys
	// Rotated glyphs turn around the line's rotation point, like the text.
	var pivot [2]float32
	if !ts.rot.IsZero() {
		pivot = [2]float32{lineX - xpos, y + pivotY - ypos}
	}
	pfx := ts.palfx.withStackedColor(rgba[0], rgba[1], rgba[2])
	a.Draw(&window, xpos, ypos, 1, 1, xs, xs, ys, -ts.xshear, ts.rot, 0, pivot, pfx, 1, [2]float32{1, 1}, ts.projection, ts.focalLength(), false, CustomShaderRenderData{})
}

func (ts *TextSprite) Reset() {
	ts.glyphDevice = 0
	ts.trans, ts.alpha = ts.transInit, ts.alphaInit
	ts.SetPos(ts.offsetInit[0], ts.offsetInit[1])
	ts.SetScale(ts.scaleInit[0], ts.scaleInit[1])
	ts.SetWindow(ts.windowInit)
	ts.SetVelocity(ts.velocityInit[0], ts.velocityInit[1])
	ts.text = ts.textInit
	if ts.palfx != nil {
		ts.palfx.clear()
	}
	ts.elapsedTicks = 0
}
