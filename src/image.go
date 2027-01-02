package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"maps"
	"math"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type TransType int32

const (
	TT_none TransType = iota
	TT_add
	TT_sub
	TT_subadd
	TT_default
)

// Reads a trans name with its default alpha. In Mugen, addalpha defaults to 255,0 before the alpha is read.
func parseTrans(s string) (TransType, [2]int32, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "default":
		return TT_default, [2]int32{255, 0}, true
	case "none":
		return TT_none, [2]int32{255, 0}, true
	case "add":
		return TT_add, [2]int32{255, 255}, true
	case "add1":
		return TT_add, [2]int32{255, 128}, true
	case "addalpha":
		return TT_add, [2]int32{255, 0}, true
	case "sub":
		return TT_sub, [2]int32{255, 255}, true
	case "subadd":
		return TT_subadd, [2]int32{255, 255}, true
	}
	return TT_default, [2]int32{255, 0}, false
}

type PalFXDef struct {
	time        int32
	color       float32
	add         [3]int32
	mul         [3]int32
	sinadd      [3]int32
	sinmul      [3]int32
	sincolor    int32
	sinhue      int32
	sinscroll   int32
	waveform    int32
	cycletime   [5]int32
	invertall   bool
	invertblend int32
	hue         float32
	scroll      float32
	interpolate bool
	iadd        [6]int32
	imul        [6]int32
	icolor      [2]float32
	ihue        [2]float32
	iscroll     [2]float32
	itime       int32
}

func newPalFXDef() *PalFXDef {
	return &PalFXDef{
		color:  1,
		icolor: [...]float32{1, 1},
		mul:    [...]int32{256, 256, 256},
		imul:   [...]int32{256, 256, 256, 256, 256, 256},
	}
}

type PalFX struct {
	PalFXDef
	allowNeg       bool // Can use negative color math
	sintime        [5]int32
	enable         bool
	ignoreAllPalFX bool // TODO: Probably expose this as a parameter
	eAllowNeg      bool
	eInvertall     bool
	eInvertblend   int32
	eAdd           [3]int32
	eMul           [3]int32
	eColor         float32
	eHue           float32
	eScroll        float32
	eInterpolate   bool
	eiTime         int32
	remap          []int // TODO: This isn't color math so it probably should be in a different struct
}

func newPalFX() *PalFX {
	return &PalFX{}
}

func (pf *PalFX) clearWithNeg(neg bool) {
	pf.PalFXDef = *newPalFXDef()
	pf.allowNeg = neg
	for i := 0; i < len(pf.sintime); i++ {
		pf.sintime[i] = 0
	}
}

func (pf *PalFX) clear() {
	pf.clearWithNeg(false)
}

// The identity transform. Leaves colors untouched
func identityPalFX() PalFX {
	p := PalFX{PalFXDef: *newPalFXDef()}
	p.enable = true
	p.eMul = p.mul
	p.eColor = p.color
	return p
}

// Returns the effect as a plain value, ready to compose
func (pf *PalFX) sample() PalFX {
	// An effect that isn't running samples as the identity, so its stale effective values can never escape
	if pf == nil || !pf.enable {
		return identityPalFX()
	}
	return *pf
}

// Dead code. Both call sites are commented out
/*
func (pf *PalFX) getFxPal(blendMode TransType, pal []uint32, neg bool) []uint32 {
	p := pf.getSynFx(blendMode, [2]int32{0, 0})
	if !p.enable {
		return pal
	}
	if !p.eAllowNeg {
		neg = false
	}
	var m [3]int32
	if neg {
		for i := range m {
			m[i] = (p.eMul[(i+1)%3] + p.eMul[(i+2)%3]) >> 1
		}
	} else {
		m = p.eMul
	}
	a, sub := p.eAdd, uint32(0)
	for i := range a {
		if neg {
			a[i] *= -1
		}
		su := uint32(0)
		if a[i] < 0 {
			su = uint32(-Max(-255, a[i]))
			a[i] = 0
		}
		m[i] = Clamp(m[i], 0, 255*256)
		a[i] = Min(255*256*256/Max(1, m[i]), a[i])
		sub |= su << uint(i*8)
	}
	for i, c := range pal {
		alpha := c & 0xff000000
		if p.eInvertall {
			c = ^c
		}
		ac := float32(c&0xff+c>>8&0xff+c>>16&0xff) / 3
		c = uint32(float32(c&0xff)+(ac-float32(c&0xff))*(1-p.eColor)) |
			uint32(float32(c>>8&0xff)+(ac-float32(c>>8&0xff))*(1-p.eColor))<<8 |
			uint32(float32(c>>16&0xff)+(ac-float32(c>>16&0xff))*(1-p.eColor))<<16
		tmp := ((^c&sub)<<1 + (^c^sub)&0xfefefefe) & 0x01010100
		c = (c - sub + tmp) & ^(tmp - tmp>>8)
		tmp = (c&0xff + uint32(a[0])) * uint32(m[0]) >> 8
		tmp = (tmp|uint32(-Btoi(tmp&0xff00 != 0)))&0xff |
			(((c>>8&0xff)+uint32(a[1]))*uint32(m[1])>>8)<<8
		tmp = (tmp|uint32(-Btoi(tmp&0xff0000 != 0)<<8))&0xffff |
			(((c>>16&0xff)+uint32(a[2]))*uint32(m[2])>>8)<<16
		sys.workpal[i] = tmp | uint32(-Btoi(tmp&0xff000000 != 0)<<16) |
			alpha
	}
	return sys.workpal
}
*/

// Evaluates the effect, and AllPalFX on top of it, into the transform the renderer consumes
func (pf *PalFX) getFinalPalFx(blendMode TransType, alpha [2]int32) ShaderPalFX {
	own := pf.sample()

	if pf != nil && pf.ignoreAllPalFX {
		return own.toShader(blendMode)
	}

	// With no effect of our own, AllPalFX applies directly
	// TODO: Sub composes instead, which differs in invblend. Looks accidental
	if (pf == nil || !pf.enable) && blendMode != TT_sub {
		all := sys.allPalFX.sample()
		return all.toShader(blendMode)
	}

	// Only needed because stacked() isn't a no-op under Sub. See its TODO
	if !sys.allPalFX.enable {
		return own.toShader(blendMode)
	}

	all := sys.allPalFX.sample()
	combined := own.stacked(all, blendMode, alpha)
	return combined.toShader(blendMode)
}

// Converts the effective values into shader uniforms
func (pf PalFX) toShader(blendMode TransType) (state ShaderPalFX) {
	state.neg = pf.eInvertall
	state.gray = 1 - pf.eColor
	state.invblend = pf.eInvertblend
	state.hue = pf.eHue
	state.scroll = pf.eScroll

	// Determine if we use negative color math based on blendMode
	useNeg := blendMode == TT_sub && pf.eAllowNeg

	for i, v := range pf.eAdd {
		state.add[i] = float32(v) / 255
		if useNeg {
			state.mult[i] = float32(pf.eMul[(i+1)%3]+pf.eMul[(i+2)%3]) / 512
		} else {
			state.mult[i] = float32(pf.eMul[i]) / 256
		}
	}
	return
}

// Wave shapes of the sin parameters, set by the waveform keyword
const (
	palFXWave_sine int32 = iota
	palFXWave_saw
	palFXWave_triangle
	palFXWave_square
)

// Converts a waveform keyword. Unknown keywords return sine and false
func palFXWaveform(s string) (int32, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "sine":
		return palFXWave_sine, true
	case "saw":
		return palFXWave_saw, true
	case "triangle":
		return palFXWave_triangle, true
	case "square":
		return palFXWave_square, true
	}
	return palFXWave_sine, false
}

// Returns the wave value for a frame of the cycle, from -1 to 1
// Like sine, every shape is positive in the first half of the cycle and negative in the second
func palFXWave(waveform, time, cycle int32) float64 {
	t := float64(time) / float64(cycle)
	switch waveform {
	case palFXWave_saw:
		// Rises to 1 at mid cycle, then drops to -1 and rises back to 0
		f := t + 0.5
		if f >= 1 {
			f -= 1
		}
		return 2*f - 1
	case palFXWave_triangle:
		// Rises to 1 at a quarter cycle, falls to -1 at three quarters, then rises back to 0
		switch {
		case t < 0.25:
			return 4 * t
		case t < 0.75:
			return 2 - 4*t
		default:
			return 4*t - 4
		}
	case palFXWave_square:
		if t < 0.5 {
			return 1
		}
		return -1
	default:
		st := 2 * math.Pi * float64(time)
		if cycle == 2 {
			st += math.Pi / 2
		}
		return math.Sin(st / float64(cycle))
	}
}

func (pf *PalFX) sinAdd(color *[3]int32) {
	if pf.cycletime[0] > 1 {
		wave := palFXWave(pf.waveform, pf.sintime[0], pf.cycletime[0])
		for i := range *color {
			(*color)[i] += int32(wave * float64(pf.sinadd[i]))
		}
	}
}

func (pf *PalFX) sinMul(color *[3]int32) {
	if pf.cycletime[1] > 1 {
		wave := palFXWave(pf.waveform, pf.sintime[1], pf.cycletime[1])
		for i := range *color {
			(*color)[i] += int32(wave * float64(pf.sinmul[i]))
		}
	}
}

func (pf *PalFX) sinColor(color *float32) {
	if pf.cycletime[2] > 1 {
		wave := palFXWave(pf.waveform, pf.sintime[2], pf.cycletime[2])

		(*color) += float32(wave * (float64(pf.sincolor) / 256.0))

	}
}

func (pf *PalFX) sinHueshift(color *float32) {
	if pf.cycletime[3] > 1 {
		wave := palFXWave(pf.waveform, pf.sintime[3], pf.cycletime[3])

		(*color) += float32(wave * (float64(pf.sinhue) / 512.0))

	}
}

func (pf *PalFX) sinScroll(value *float32) {
	if pf.cycletime[4] > 1 {
		wave := palFXWave(pf.waveform, pf.sintime[4], pf.cycletime[4])

		(*value) += float32(wave * (float64(pf.sinscroll) / 256.0))
	}
}

// Dead code. Never called, and duplicated the interpolate branch of refresh()
// Note the ei* scratch fields it used no longer exist, so this won't compile as-is
/*
func (pf *PalFX) interpolationUpdate() {
	if pf.eiTime < pf.itime {
		pf.eiTime++
	}
	t := float32(pf.eiTime) / float32(pf.itime)
	for i := 0; i < 3; i++ {
		pf.eiMul[i] = int32(Lerp(float32(pf.imul[i+3]), float32(pf.imul[i]), t))
		pf.eMul[i] = int32(float32(pf.eiMul[i]) * float32(pf.mul[i]) / 256)
		pf.eiAdd[i] = int32(Lerp(float32(pf.iadd[i+3]), float32(pf.iadd[i]), t))
		pf.eAdd[i] = pf.eiAdd[i] + pf.add[i]
	}
	pf.eiColor = Lerp(pf.icolor[1], pf.icolor[0], t)
	pf.eColor = pf.eiColor * pf.color
	pf.eiHue = Lerp(pf.ihue[1], pf.ihue[0], t)
	pf.eHue = pf.eiHue + pf.hue
}
*/

// Updates the effective values. Does not step timers
// Explods need this separation because they appear at tickFrame() but their PalFX only updates at tickNextFrame()
func (pf *PalFX) refresh() {
	pf.enable = pf.time != 0
	if !pf.enable {
		return
	}

	pf.eInterpolate = pf.interpolate

	if pf.eInterpolate {
		// Calculate interpolated values
		pf.eMul, pf.eAdd, pf.eColor, pf.eHue, pf.eScroll = pf.interpolatedValues()
	} else {
		// Static values
		pf.eMul = pf.mul
		pf.eAdd = pf.add
		pf.eColor = pf.color
		pf.eHue = pf.hue
		pf.eScroll = pf.scroll
	}

	pf.eAllowNeg = pf.allowNeg
	pf.eInvertall = pf.invertall
	if pf.invertblend <= -2 && pf.eInvertall {
		pf.eInvertblend = 3
	} else {
		pf.eInvertblend = pf.invertblend
	}

	// Sin effects
	pf.sinAdd(&pf.eAdd)
	pf.sinMul(&pf.eMul)
	pf.sinColor(&pf.eColor)
	pf.sinHueshift(&pf.eHue)
	pf.sinScroll(&pf.eScroll)
}

// Interpolated values at the current time, before sin effects. Explods also use it to bake their interpolation
func (pf *PalFX) interpolatedValues() (mul, add [3]int32, color, hue, scroll float32) {
	t := float32(0)
	if pf.itime > 0 {
		t = float32(pf.eiTime) / float32(pf.itime)
	}
	for i := 0; i < 3; i++ {
		iMul := int32(Lerp(float32(pf.imul[i+3]), float32(pf.imul[i]), t))
		mul[i] = int32(float32(iMul) * float32(pf.mul[i]) / 256)
		add[i] = int32(Lerp(float32(pf.iadd[i+3]), float32(pf.iadd[i]), t)) + pf.add[i]
	}
	color = Lerp(pf.icolor[1], pf.icolor[0], t) * pf.color
	hue = Lerp(pf.ihue[1], pf.ihue[0], t) + pf.hue
	scroll = Lerp(pf.iscroll[1], pf.iscroll[0], t) + pf.scroll
	return
}

// Only responsible for stepping the timers
func (pf *PalFX) tickTimers() {
	// The caller decides if tickFrame is correct or not
	//if !pf.enable || !sys.tickFrame() {
	if !pf.enable {
		return
	}
	for i := 0; i < len(pf.cycletime); i++ {
		if pf.cycletime[i] > 0 {
			pf.sintime[i] = (pf.sintime[i] + 1) % pf.cycletime[i]
		}
	}
	if pf.eInterpolate && pf.eiTime < pf.itime {
		pf.eiTime++
	}
	if pf.time > 0 {
		pf.time--
	}
}

// The main PalFX update call
func (pf *PalFX) step() {
	pf.refresh()
	pf.tickTimers()
}

// Composes two effects. The receiver is applied first
// TODO: Stacking the identity should be a no-op, but isn't under Sub, which forces callers to guard
func (base PalFX) stacked(extra PalFX, blendMode TransType, alpha [2]int32) PalFX {
	pf, pfx := base, extra
	if blendMode == TT_sub {
		for i, a := range pfx.eAdd {
			pf.eAdd[i] = Clamp(pf.eAdd[i]-Abs(a), 0, 255)
			pf.eMul[i] = Clamp(pf.eMul[i]-a, 0, 255)
		}
	} else {
		for i, a := range pfx.eAdd {
			pf.eAdd[i] += a
		}
	}
	for i, m := range pfx.eMul {
		pf.eMul[i] = pf.eMul[i] * m / 256
	}

	pf.eHue += pfx.eHue
	pf.eScroll += pfx.eScroll
	pf.eColor *= pfx.eColor
	pf.eInvertall = pf.eInvertall != pfx.eInvertall

	if pfx.invertall {
		// Char blend inverse
		if pfx.invertblend == 1 {
			if alpha != [2]int32{0, 0} && pf.invertblend > -3 {
				pf.eInvertall = pf.invertall
			}
			switch {
			case pf.invertblend == 0:
				pf.eInvertblend = 1
			case pf.invertblend == 1:
				pf.eInvertblend = 0
			case pf.invertblend == -2:
				if pf.eInvertall {
					pf.eInvertall = false
					pf.eInvertblend = -2
				} else {
					pf.eInvertblend = 3
				}
			case pf.invertblend == 2:
				pf.eInvertall = pf.invertall
				pf.eInvertblend = -1
			case pf.invertblend == -1:
				pf.eInvertall = pf.invertall
				pf.eInvertblend = 2
			}
		}

		// Bg blend inverse
		if pf.invertblend == -3 {
			if pf.eInvertall {
				pf.eInvertblend = 3
			} else {
				pf.eInvertall = false
				pf.eInvertblend = -3
			}
		}
	}

	return pf
}

// Returns a copy of the PalFX with another one stacked on top
// Used so a BG's own PalFX and a global BGPalFX can stack
func (pf *PalFX) withStacked(extra *PalFX, blendMode TransType, alpha [2]int32) *PalFX {
	// No extra. Do nothing
	// Only needed because stacked() isn't a no-op under Sub. See its TODO
	if extra == nil || !extra.enable {
		return pf
	}
	if pf == nil || !pf.enable {
		out := *extra
		return &out
	}

	base := pf.sample()
	top := extra.sample()
	out := base.stacked(top, blendMode, alpha)

	return &out
}

// Returns a copy of the PalFX with a base color stacked on top
// To do this perfectly correctly we'd need more shader uniforms
// However, this should still be better than making font color parameter overwrite PalFX like before
func (pf *PalFX) withStackedColor(r, g, b float32) *PalFX {
	if r == 1.0 && g == 1.0 && b == 1.0 {
		return pf
	}

	// Check current state
	out := pf.sample()
	// Palette remapping applies even when the original color effect is disabled
	if pf != nil {
		out.remap = pf.remap
	}
	// Stack RGB on top of eMul
	out.eMul[0] = int32(float32(out.eMul[0]) * r)
	out.eMul[1] = int32(float32(out.eMul[1]) * g)
	out.eMul[2] = int32(float32(out.eMul[2]) * b)

	return &out
}

type Palette struct {
	palList PaletteList
}

func newPaldata() (p *Palette) {
	p = &Palette{}
	p.palList.init()
	// Pre-allocation creates false positives when checking if a palette exists
	//for i := uint16(1); i <= uint16(sys.cfg.Config.PaletteMax); i++ {
	//	p.palList.PalTable[[...]uint16{1, i}], _ = p.palList.NewPal()
	//}
	return
}

type PaletteList struct {
	palettes      [][]uint32        // The actual (unordered) palettes
	paletteMap    []int             // Logical index to actual index mapping. For remapping
	PalTable      map[[2]uint16]int // Group/index key to original index value
	numcols       map[[2]uint16]int
	PalTex        []Texture
	duplicatePals map[int][]int

	selectableKeys map[int][2]uint16
	selectableACTs map[int]int
}

func (pl *PaletteList) init() {
	pl.palettes = nil
	pl.paletteMap = nil
	pl.PalTable = make(map[[2]uint16]int)
	pl.numcols = make(map[[2]uint16]int)
	pl.PalTex = nil
	pl.duplicatePals = make(map[int][]int)
	pl.selectableKeys = nil
	pl.selectableACTs = nil
}

// Shares palette data but gives the copy its own remapping
func (pl *PaletteList) copyMap() PaletteList {
	result := *pl
	result.paletteMap = slices.Clone(pl.paletteMap)
	return result
}

type paletteCopyKey struct {
	first *uint32
	count int
}

// Preserves linked palettes in the copy without retaining source buffers
type paletteCopier map[paletteCopyKey][]uint32

func (plc paletteCopier) copy(colors []uint32) []uint32 {
	if len(colors) == 0 {
		return slices.Clone(colors)
	}
	key := paletteCopyKey{&colors[0], len(colors)}
	if colors, ok := plc[key]; ok {
		return colors
	}
	result := slices.Clone(colors)
	plc[key] = result
	return result
}

// Keeps physical indices and links, with private colors and caches
func (pl *PaletteList) copyPalettes(plc paletteCopier) PaletteList {
	result := pl.copyMap()
	if pl.palettes != nil {
		result.palettes = make([][]uint32, len(pl.palettes))
		for i, colors := range pl.palettes {
			result.palettes[i] = plc.copy(colors)
		}
	}
	result.PalTable = maps.Clone(pl.PalTable)
	result.numcols = maps.Clone(pl.numcols)
	result.selectableKeys = maps.Clone(pl.selectableKeys)
	result.selectableACTs = maps.Clone(pl.selectableACTs)
	result.duplicatePals = maps.Clone(pl.duplicatePals)
	for i, duplicates := range result.duplicatePals {
		result.duplicatePals[i] = slices.Clone(duplicates)
	}
	// The renderer creates private palette textures lazily. Image textures remain shared
	result.PalTex = make([]Texture, max(len(pl.PalTex), len(pl.palettes)))
	return result
}

func (pl *PaletteList) SetSource(i int, p []uint32) {
	if i < 0 {
		return
	}

	// Allocate capacity everywhere
	for len(pl.palettes) <= i {
		pl.palettes = append(pl.palettes, nil)
	}
	for len(pl.paletteMap) <= i {
		pl.paletteMap = append(pl.paletteMap, len(pl.paletteMap))
	}
	for len(pl.PalTex) <= i {
		pl.PalTex = append(pl.PalTex, nil)
	}

	// Now that all three are guaranteed, assign the data
	pl.palettes[i] = p
	pl.paletteMap[i] = i
}

func (pl *PaletteList) NewPal() (i int, p []uint32) {
	i, p = len(pl.palettes), make([]uint32, 256)
	pl.SetSource(i, p)
	return
}

func (pl *PaletteList) Get(i int) []uint32 {
	if len(pl.paletteMap) == 0 {
		return nil
	}
	if i < 0 || i >= len(pl.paletteMap) {
		i = 0
	}
	return pl.palettes[pl.paletteMap[i]]
}

func (pl *PaletteList) Remap(source int, destination int) {
	pl.paletteMap[source] = destination
}

func (pl *PaletteList) ResetRemap() {
	for i := range pl.paletteMap {
		pl.paletteMap[i] = i
	}
}

// Copies a palette mapping, returning a non-nil empty slice for a nil source
func clonePalMap(palMap []int) []int {
	if palMap == nil {
		return []int{}
	}
	return slices.Clone(palMap)
}

func (pl *PaletteList) GetPalMap() []int {
	return clonePalMap(pl.paletteMap)
}

func (pl *PaletteList) SwapPalMap(palMap *[]int) bool {
	if len(*palMap) != len(pl.paletteMap) {
		return false
	}
	*palMap, pl.paletteMap = pl.paletteMap, *palMap
	return true
}

func (pl *PaletteList) selectablePalKey(palNum int) [2]uint16 {
	if key, ok := pl.selectableKeys[palNum]; ok {
		return key
	}
	return [2]uint16{1, uint16(palNum)}
}

func (pl *PaletteList) findSelectablePalIndex(palNum int) (int, bool) {
	if idx, ok := pl.selectableACTs[palNum]; ok {
		return idx, true
	}
	idx, ok := pl.PalTable[pl.selectablePalKey(palNum)]
	return idx, ok && idx >= 0
}

// Returns the real index of a selectable palette
func (pl *PaletteList) SelectablePalIndex(palNum int) int {
	if palNum >= 1 && palNum <= sys.cfg.Config.PaletteMax {
		if idx, ok := pl.findSelectablePalIndex(palNum); ok {
			return idx
		}
	}
	if len(pl.selectableKeys) > 0 {
		for slot := 1; slot <= sys.cfg.Config.PaletteMax; slot++ {
			if idx, ok := pl.findSelectablePalIndex(slot); ok {
				return idx
			}
		}
	}
	return 0
}

func (pl *PaletteList) setSffv2ACT(slot int, colors []uint32) int {
	idx := len(pl.palettes)
	if len(pl.selectableKeys) > 0 {
		// An internal slot can point at the original SFF palette associated with this ACT slot
		if pl.selectableACTs == nil {
			pl.selectableACTs = make(map[int]int)
		}
		if previous, ok := pl.selectableACTs[slot]; ok {
			idx = previous
		}
		pl.selectableACTs[slot] = idx
	} else {
		key := [2]uint16{1, uint16(slot)}
		if previous, ok := pl.PalTable[key]; ok && previous >= 0 {
			idx = previous
		}
		pl.PalTable[key] = idx
		pl.numcols[key] = 256
	}
	pl.SetSource(idx, colors)
	pl.PalTex[idx] = nil
	return idx
}

// Convert palette color slice into the format used in textures
func Pal32ToBytes(pal []uint32) []byte {
	if len(pal) == 0 {
		return nil
	}

	// Fast path if palette is already 256 colors
	if len(pal) == 256 {
		return unsafe.Slice((*byte)(unsafe.Pointer(&pal[0])), 1024)
	}

	// Otherwise add padding because the GPU expects 256 colors
	// Extra colors will just be invisible because of the 0 alpha
	padded := make([]uint32, 256)
	copy(padded, pal)

	return unsafe.Slice((*byte)(unsafe.Pointer(&padded[0])), 1024)
}

func NewTextureFromPalette(pal []uint32) Texture {
	tx := NewPaletteTexture()

	// Safely handle invalid palettes
	if len(pal) == 0 {
		LogMessage("Invalid palette texture. Defaulting to none")
		tx.SetData(nil)
	} else {
		tx.SetSubData(Pal32ToBytes(pal))
	}

	return tx
}

func readActPalette(filename string) ([]uint32, error) {
	f, err := OpenFile(filename)
	if err != nil {
		return nil, err
	}
	defer func() {
		chk(f.Close())
	}()

	// Standard size is 256 colors * 3 bytes = 768 bytes
	const actSize = 768
	data := make([]byte, actSize)

	// Read as much as possible
	// If file is smaller, we just process what we got
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}

	// Always return a 256-color palette
	pal := make([]uint32, 256)

	// Process bytes sequentially, but assign them in reverse order
	count := n / 3
	for i := 0; i < count; i++ {
		offset := i * 3
		r := data[offset]
		g := data[offset+1]
		b := data[offset+2]

		// Calculate reverse index
		destIdx := 255 - i
		if destIdx < 0 {
			break
		}

		var alpha byte = 255
		if destIdx == 0 {
			alpha = 0 // Index 0 is transparent
		}

		pal[destIdx] = uint32(alpha)<<24 | uint32(b)<<16 | uint32(g)<<8 | uint32(r)
	}

	return pal, nil
}

type Sprite struct {
	Pal          []uint32
	Tex          Texture
	Group        uint16 // Group index: valid range 0–65535
	Number       uint16 // Sprite index: valid range 0–65535
	Size         [2]uint16
	Offset       [2]int16
	palidx       int
	rle          int
	coldepth     byte
	paltemp      []uint32
	PalTex       Texture
	sffv1BasePal bool // SFFv1 sprite palette duplicates the base palette
	textureAtlas *SpriteTextureAtlas
	hitPixels    []byte    // Palette indices, or one bit per visible pixel for true color or a hit mask
	hitMaskSize  [2]uint16 // Size of a reduced hit mask, zero when hitPixels has every pixel
	noHitPixels  bool      // Match sprites never get mouse hits, so they keep no pixels for them
}

func (s *Sprite) isBlank() bool {
	return s.Tex == nil || s.Size[0] == 0 || s.Size[1] == 0
}

func newSprite() *Sprite {
	return &Sprite{palidx: -1}
}

/*
	func loadFromSff(filename string, g, n int16) (*Sprite, error) {
		s := newSprite()
		f, err := os.Open(filename)
		if err != nil {
			return nil, err
		}
		defer func() { chk(f.Close()) }()
		h := &SffHeader{}
		var lofs, tofs uint32
		if err := h.Read(f, &lofs, &tofs); err != nil {
			return nil, err
		}
		var shofs, xofs, size uint32 = h.FirstSpriteHeaderOffset, 0, 0
		var indexOfPrevious uint16
		pl := &PaletteList{}
		pl.init()
		foo := func() error {
			switch h.Version[0] {
			case 1:
				if err := s.readHeader(f, &xofs, &size, &indexOfPrevious); err != nil {
					return err
				}
			case 2:
				if err := s.readHeaderV2(f, &xofs, &size,
					lofs, tofs, &indexOfPrevious); err != nil {
					return err
				}
			}
			return nil
		}
		var dummy *Sprite
		var newSubHeaderOffset []uint32
		newSubHeaderOffset = append(newSubHeaderOffset, shofs)
		i := 0
		for ; i < int(h.NumberOfSprites); i++ {
			newSubHeaderOffset = append(newSubHeaderOffset, shofs)
			f.Seek(int64(shofs), 0)
			if err := foo(); err != nil {
				return nil, err
			}
			if s.palidx < 0 || s.Group == g && s.Number == n {
				ip := len(newSubHeaderOffset)
				for size == 0 {
					if int(indexOfPrevious) >= ip {
						return nil, Error("link is invalid")
					}
					ip = int(indexOfPrevious)
					if h.Version[0] == 1 {
						shofs = newSubHeaderOffset[ip]
					} else {
						shofs = h.FirstSpriteHeaderOffset + uint32(ip)*28
					}
					f.Seek(int64(shofs), 0)
					if err := foo(); err != nil {
						return nil, err
					}
				}
				switch h.Version[0] {
				case 1:
					if err := s.read(f, h, int64(shofs+32), size, xofs, dummy,
						pl, false); err != nil {
						return nil, err
					}
				case 2:
					if err := s.readV2(f, int64(xofs), size); err != nil {
						return nil, err
					}
				}
				if s.Group == g && s.Number == n {
					break
				}
				dummy = &Sprite{palidx: s.palidx}
			}
			if h.Version[0] == 1 {
				shofs = xofs
			} else {
				shofs += 28
			}
		}
		if i == int(h.NumberOfSprites) {
			return nil, Error(fmt.Sprintf("Sprite not found: %v, %v", g, n))
		}
		if h.Version[0] == 1 {
			s.Pal = pl.Get(s.palidx)
			s.palidx = -1
			return s, nil
		}
		if s.coldepth <= 8 {
			read := func(x interface{}) error {
				return binary.Read(f, binary.LittleEndian, x)
			}
			size = 0
			indexOfPrevious = uint16(s.palidx)
			ip := indexOfPrevious + 1
			for size == 0 && ip != indexOfPrevious {
				ip = indexOfPrevious
				shofs = h.FirstPaletteHeaderOffset + uint32(ip)*16
				f.Seek(int64(shofs)+6, 0)
				if err := read(&indexOfPrevious); err != nil {
					return nil, err
				}
				if err := read(&xofs); err != nil {
					return nil, err
				}
				if err := read(&size); err != nil {
					return nil, err
				}
			}
			f.Seek(int64(lofs+xofs), 0)
			s.Pal = make([]uint32, 256)
			var rgba [4]byte
			for i := 0; i < int(size)/4 && i < len(s.Pal); i++ {
				if err := read(rgba[:]); err != nil {
					return nil, err
				}
				if h.Version[2] == 0 {
					rgba[3] = 255
				}
				s.Pal[i] = uint32(rgba[3])<<24 | uint32(rgba[2])<<16 | uint32(rgba[1])<<8 | uint32(rgba[0])
			}
			s.palidx = -1
		}
		return s, nil
	}
*/

func (s *Sprite) shareCopy(src *Sprite) {
	s.Pal = src.Pal
	s.Size = src.Size

	// Copy palette index if it's not defined yet
	if s.palidx < 0 {
		s.palidx = src.palidx
	}
	s.coldepth = src.coldepth
	s.hitPixels, s.hitMaskSize = src.hitPixels, src.hitMaskSize

	// We must defer copying the texture during the main thread
	// Otherwise we can end up copying a nil texture over the good one or other race condition bugs
	sys.mainThreadTask <- func() {
		s.Tex = src.Tex
	}

	//s.paltemp = src.paltemp
	//s.PalTex = src.PalTex
}

// Returns the raw palette colors
func (s *Sprite) GetPal(pl *PaletteList) []uint32 {
	if len(s.Pal) > 0 || s.coldepth > 8 {
		// Use the sprite's own palette
		return s.Pal
	}
	// Fetch from the global palette list
	return pl.Get(int(s.palidx))
}

// Returns the sprite's original palette texture from the global list
func (s *Sprite) GetPalTex(pl *PaletteList) Texture {
	// Sprites with unique palettes must use textures cached from those palettes
	// Selectable ACT slots may reuse the same numeric palette index
	if len(s.Pal) > 0 {
		return nil
	}
	// If true color or no palettes exist, return nothing
	if s.coldepth > 8 || len(pl.paletteMap) == 0 {
		return nil
	}

	// Determine which logical palette index to use
	idx := int(s.palidx)

	// Fallback to first palette if out of bounds
	if idx < 0 || idx >= len(pl.paletteMap) {
		idx = 0
	}

	// Get the internal index into the texture array
	mapIdx := pl.paletteMap[idx]

	// Check if the texture actually exists
	if mapIdx < 0 || mapIdx >= len(pl.PalTex) {
		return nil
	}

	// Cache on first use so sprites sharing a palette also share its atlas slot.
	if pl.PalTex[mapIdx] == nil && mapIdx < len(pl.palettes) && len(pl.palettes[mapIdx]) > 0 {
		pl.PalTex[mapIdx] = NewTextureFromPalette(pl.palettes[mapIdx])
	}

	return pl.PalTex[mapIdx]
}

// Decoding pauses while too many sprites wait for upload. The limit follows the measured upload speed
const (
	minPendingSpriteUploadBytes = 64 << 20
	maxPendingSpriteUploadBytes = 256 << 20
)

var (
	pendingSpriteUploadBytes atomic.Int64 // Decoded, not uploaded yet
	pendingSpriteUploadLimit atomic.Int64 // The minimum applies until the first frame is measured
	uploadedSpriteBytes      atomic.Int64 // Total so far, to measure the upload speed
	spriteUploadsPerFrame    int64        // Average, main thread only
)

func spriteUploaded(n int64) {
	pendingSpriteUploadBytes.Add(-n)
	uploadedSpriteBytes.Add(n)
}

// Sets the limit to about 8 frames of uploads, so the main thread doesn't run out of work
func updateSpriteUploadLimit(n int64) {
	// A frame that ran out of uploads underrates the speed, so it only counts if it raises the average
	if n == 0 || pendingSpriteUploadBytes.Load() == 0 && n <= spriteUploadsPerFrame {
		return
	}
	if spriteUploadsPerFrame == 0 {
		spriteUploadsPerFrame = n
	} else {
		spriteUploadsPerFrame += (n - spriteUploadsPerFrame) / 8
	}
	pendingSpriteUploadLimit.Store(min(max(8*spriteUploadsPerFrame, minPendingSpriteUploadBytes), maxPendingSpriteUploadBytes))
}

// Waits while too many decoded sprites wait for upload. Not for the main thread, as it does the uploads
func waitForSpriteUploads(stop func() bool) {
	for !stop() {
		limit := max(pendingSpriteUploadLimit.Load(), minPendingSpriteUploadBytes)
		if pendingSpriteUploadBytes.Load() <= limit {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (s *Sprite) SetPxl(px []byte) {
	if len(px) == 0 {
		return
	}
	if int64(len(px)) != int64(s.Size[0])*int64(s.Size[1]) {
		return
	}
	// Desktop mouse hits need the pixels with the current palette.
	if mouseSupported && !s.noHitPixels {
		s.hitPixels = px
	}
	pending := int64(len(px))
	pendingSpriteUploadBytes.Add(pending)
	sys.mainThreadTask <- func() {
		defer spriteUploaded(pending)
		if s.textureAtlas != nil && int32(s.Size[0]) < s.textureAtlas.textureSize/2 && int32(s.Size[1]) < s.textureAtlas.textureSize/2 {
			// Pack into texture atlas
			textureIndex := -1
			var uv [4]float32
			for ok := false; !ok; {
				textureIndex += 1
				if textureIndex >= len(s.textureAtlas.textures8) {
					s.textureAtlas.textures8 = append(s.textureAtlas.textures8, CreateTextureAtlas(s.textureAtlas.textureSize, s.textureAtlas.textureSize, 8, false))
				}
				uv, ok = s.textureAtlas.textures8[textureIndex].AddImage(int32(s.Size[0]), int32(s.Size[1]), int32(s.Size[0]), px)
			}
			s.Tex = gfx.newSubTexture(s.textureAtlas.textures8[textureIndex].texture, int32(s.Size[0]), int32(s.Size[1]), uv)
		} else {
			tex, err := gfx.newTexture(int32(s.Size[0]), int32(s.Size[1]), 8, false)
			s.Tex = tex
			if err != nil {
				LogMessage("[VRAM] SetPxl newTexture failed: %v", err)
				return
			}
			s.Tex.SetData(px)
		}
	}
}

func (s *Sprite) SetRaw(data []byte, sprWidth int32, sprHeight int32, sprDepth int32) {
	s.hitPixels = nil
	if sprDepth == 32 {
		if mouseSupported && !s.noHitPixels {
			s.hitPixels = make([]byte, (len(data)/4+7)/8)
		}
		// Convert straight RGBA to premultiplied, which the renderer expects
		// This also lets bilinear filtering blend sprite edges correctly
		// Fully transparent pixels are zeroed so their RGB can't bleed into visible pixels
		for i := 0; i+3 < len(data); i += 4 {
			a := data[i+3]
			if s.hitPixels != nil && a != 0 {
				s.hitPixels[i/32] |= 1 << uint(i/4%8)
			}
			if a == 255 {
				continue
			}
			if a == 0 {
				data[i], data[i+1], data[i+2] = 0, 0, 0
				continue
			}
			// Matches Go's color.NRGBA to color.RGBA conversion
			data[i] = uint8((uint32(data[i]) * 0x101 * uint32(a) / 0xff) >> 8)
			data[i+1] = uint8((uint32(data[i+1]) * 0x101 * uint32(a) / 0xff) >> 8)
			data[i+2] = uint8((uint32(data[i+2]) * 0x101 * uint32(a) / 0xff) >> 8)
		}
	}
	pending := int64(len(data))
	pendingSpriteUploadBytes.Add(pending)
	sys.mainThreadTask <- func() {
		defer spriteUploaded(pending)
		if s.textureAtlas != nil && int32(sprWidth) < s.textureAtlas.textureSize/2 && int32(sprHeight) < s.textureAtlas.textureSize/2 {
			// Pack into texture atlas
			var data32 []byte
			if sprDepth == 24 {
				data32 = make([]byte, 0, sprWidth*sprHeight*4)
				for i, val := range data {
					data32 = append(data32, val)
					if (i+1)%3 == 0 {
						data32 = append(data32, 255)
					}
				}
			} else {
				data32 = data
			}
			textureIndex := -1
			var uv [4]float32
			for ok := false; !ok; {
				textureIndex += 1
				if textureIndex >= len(s.textureAtlas.textures32) {
					s.textureAtlas.textures32 = append(s.textureAtlas.textures32, CreateTextureAtlas(s.textureAtlas.textureSize, s.textureAtlas.textureSize, 32, sys.cfg.Video.RGBSpriteBilinearFilter))
				}
				uv, ok = s.textureAtlas.textures32[textureIndex].AddImage(sprWidth, sprHeight, 4*sprWidth, data32)
			}
			s.Tex = gfx.newSubTexture(s.textureAtlas.textures32[textureIndex].texture, sprWidth, sprHeight, uv)
		} else {
			tex, err := gfx.newTexture(sprWidth, sprHeight, sprDepth, sys.cfg.Video.RGBSpriteBilinearFilter)
			if err != nil {
				LogMessage("[VRAM] SetRaw newTexture failed: %v", err)
				return
			}
			s.Tex = tex
			s.Tex.SetData(data)
		}
	}

}

// Whether the sprite has a visible pixel at this texture position.
// Sprites without pixel data count as solid.
func (s *Sprite) opaqueAt(u, v float32, pal []uint32) bool {
	if len(s.hitPixels) == 0 {
		return true
	}
	w, h := int(s.Tex.GetWidth()), int(s.Tex.GetHeight())
	mask := s.hitMaskSize != [2]uint16{}
	if mask {
		w, h = int(s.hitMaskSize[0]), int(s.hitMaskSize[1])
	}
	sample := func(x, y int) bool {
		x, y = Max(0, Min(w-1, x)), Max(0, Min(h-1, y))
		i := y*w + x
		if s.coldepth <= 8 && !mask {
			index := int(s.hitPixels[i])
			return index < len(pal) && pal[index]>>24 != 0
		}
		return s.hitPixels[i/8]&(1<<uint(i%8)) != 0
	}
	x, y := float64(u)*float64(w), float64(v)*float64(h)
	if !s.Tex.GetFilter() {
		return sample(int(math.Floor(x)), int(math.Floor(y)))
	}
	// Smoothed sprites blend each pixel with its neighbors, so a visible neighbor counts.
	x, y = x-0.5, y-0.5
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	return sample(x0, y0) ||
		(fx > 0 && sample(x0+1, y0)) ||
		(fy > 0 && sample(x0, y0+1)) ||
		(fx > 0 && fy > 0 && sample(x0+1, y0+1))
}

// Select screen sprites keep a mouse hit mask of at most this many pixels per side
const hitMaskMaxSize = 128

// Turns the pixels kept for mouse hits into a 1-bit mask of at most hitMaskMaxSize pixels per side,
// so a large roster's portraits take little memory. 8-bit pixels follow the sprite's own palette
func (s *Sprite) shrinkHitPixels() {
	w, h := int(s.Size[0]), int(s.Size[1])
	paletted := s.coldepth <= 8
	if s.hitMaskSize != [2]uint16{} || w == 0 || h == 0 ||
		paletted && len(s.hitPixels) < w*h || !paletted && len(s.hitPixels) < (w*h+7)/8 {
		return
	}
	visible := func(x, y int) bool {
		i := y*w + x
		if !paletted {
			return s.hitPixels[i/8]&(1<<uint(i%8)) != 0
		}
		index := int(s.hitPixels[i])
		if len(s.Pal) == 0 {
			return index != 0
		}
		return index < len(s.Pal) && s.Pal[index]>>24 != 0
	}
	mw, mh := min(w, hitMaskMaxSize), min(h, hitMaskMaxSize)
	mask := make([]byte, (mw*mh+7)/8)
	for my := 0; my < mh; my++ {
		for mx := 0; mx < mw; mx++ {
			// A mask pixel is visible if any sprite pixel it covers is
			hit := false
			for y := my * h / mh; y < max((my+1)*h/mh, my*h/mh+1) && !hit; y++ {
				for x := mx * w / mw; x < max((mx+1)*w/mw, mx*w/mw+1) && !hit; x++ {
					hit = visible(x, y)
				}
			}
			if hit {
				i := my*mw + mx
				mask[i/8] |= 1 << uint(i%8)
			}
		}
	}
	s.hitPixels, s.hitMaskSize = mask, [2]uint16{uint16(mw), uint16(mh)}
}

func (s *Sprite) readHeader(r io.Reader, ofs, size *uint32, link *uint16) error {
	// One 18-byte read instead of six small ones (same bytes, same final position)
	var b [18]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	le := binary.LittleEndian
	*ofs = le.Uint32(b[0:])
	*size = le.Uint32(b[4:])
	s.Offset[0] = int16(le.Uint16(b[8:]))
	s.Offset[1] = int16(le.Uint16(b[10:]))
	s.Group = le.Uint16(b[12:])
	s.Number = le.Uint16(b[14:])
	*link = le.Uint16(b[16:])
	return nil
}

func (s *Sprite) readPcxHeader(r io.ReadSeeker, offset int64) error {
	if _, err := r.Seek(offset, io.SeekStart); err != nil {
		return fmt.Errorf("readPcxHeader seek error: %w", err)
	}
	read := func(rd io.Reader, x interface{}) error { // Helper takes io.Reader
		return binary.Read(rd, binary.LittleEndian, x)
	}
	var dummy uint16
	if err := read(r, &dummy); err != nil {
		return err
	}
	var encoding, bpp byte
	if err := read(r, &encoding); err != nil {
		return err
	}
	if err := read(r, &bpp); err != nil {
		return err
	}
	if bpp != 8 {
		return Error(fmt.Sprintf("Invalid PCX color depth: expected 8-bit, got %v", bpp))
	}
	var rect [4]uint16
	if err := read(r, rect[:]); err != nil {
		return err
	}
	if _, err := r.Seek(offset+66, io.SeekStart); err != nil { // Use r.Seek
		return fmt.Errorf("readPcxHeader seek to bpl error: %w", err)
	}
	var bpl uint16
	if err := read(r, &bpl); err != nil {
		return err
	}
	s.Size[0] = rect[2] - rect[0] + 1
	s.Size[1] = rect[3] - rect[1] + 1
	if encoding == 1 {
		s.rle = int(bpl)
	} else {
		s.rle = 0
	}
	return nil
}

func (s *Sprite) RlePcxDecode(rle []byte) (p []byte) {
	if len(rle) == 0 || s.rle <= 0 {
		return rle
	}
	p = make([]byte, int(s.Size[0])*int(s.Size[1]))
	i, j, k, w := 0, 0, 0, int(s.Size[0])
	for j < len(p) {
		n, d := 1, rle[i]
		if i < len(rle)-1 {
			i++
		}
		if d >= 0xc0 {
			n = int(d & 0x3f)
			d = rle[i]
			if i < len(rle)-1 {
				i++
			}
		}
		for ; n > 0; n-- {
			if k < w && j < len(p) {
				p[j] = d
				j++
			}
			k++
			if k == s.rle {
				k = 0
				n = 1
			}
		}
	}
	s.rle = 0
	return
}

func (s *Sprite) read(f io.ReadSeeker, sh *SffHeader, offset int64, datasize uint32,
	nextSubheader uint32, prev *Sprite, pl *PaletteList, isCharFirstSprite bool) error {
	px, err := s.readV1Data(f, sh, offset, datasize, nextSubheader, prev, pl, isCharFirstSprite)
	if err != nil {
		return err
	}
	s.SetPxl(s.RlePcxDecode(px))
	return nil
}

// Reads an SFFv1 sprite but leaves its pixels for later, so they can be decoded in parallel
func (s *Sprite) readV1Data(f io.ReadSeeker, sh *SffHeader, offset int64, datasize uint32,
	nextSubheader uint32, prev *Sprite, pl *PaletteList, isCharFirstSprite bool) ([]byte, error) {

	read := func(x interface{}) error {
		return binary.Read(f, binary.LittleEndian, x)
	}
	var ps byte
	if err := read(&ps); err != nil {
		return nil, err
	}
	paletteSame := ps != 0 && prev != nil
	if err := s.readPcxHeader(f, offset); err != nil {
		return nil, err
	}
	pcxDataStart := offset + 128

	var px []byte
	var paletteOffset int64

	if isCharFirstSprite {
		// Preserve legacy SFFv1 handling for the character's 0,0 sprite
		if int64(nextSubheader) > offset {
			datasize = nextSubheader - uint32(offset)
		}

		rleSize := int64(datasize) - 128
		if rleSize < 0 {
			rleSize = 0
		}

		px = make([]byte, rleSize)
		f.Seek(pcxDataStart, io.SeekStart)

		if _, err := io.ReadFull(f, px); err != nil {
			return nil, err
		}

		paletteOffset = offset + int64(datasize) - 768
	} else {
		// Use the padding-safe handling for regular SFFv1 sprites
		var blockEnd int64
		if int64(nextSubheader) > offset {
			blockEnd = int64(nextSubheader)
		} else {
			blockEnd = offset + int64(datasize)
		}

		if paletteSame {
			paletteOffset = blockEnd
		} else {
			var b [1]byte
			paletteOffset = -1

			for pos := blockEnd - 769; pos >= pcxDataStart; pos-- {
				f.Seek(pos, io.SeekStart)

				if _, err := f.Read(b[:]); err != nil {
					return nil, err
				}

				if b[0] == 0x0C {
					paletteOffset = pos
					break
				}
			}

			if paletteOffset < 0 {
				paletteOffset = blockEnd - 769
			}
		}

		rleSize := paletteOffset - pcxDataStart
		if rleSize < 0 {
			rleSize = 0
		}

		px = make([]byte, rleSize)
		f.Seek(pcxDataStart, io.SeekStart)

		if _, err := io.ReadFull(f, px); err != nil {
			return nil, err
		}
	}

	if paletteSame {
		s.palidx = prev.palidx
		if s.palidx < 0 {
			s.palidx, _ = pl.NewPal()
		}
	} else {
		var pal []uint32
		s.palidx, pal = pl.NewPal()
		f.Seek(paletteOffset, io.SeekStart)
		// The regular path finds the 0x0C marker, while the legacy
		// character path points directly at the palette
		if !isCharFirstSprite {
			f.Seek(1, io.SeekCurrent)
		}
		if err := readPcxPalette(f, pal); err != nil {
			return nil, err
		}
	}
	return px, nil
}

func (s *Sprite) readHeaderV2(r io.Reader, ofs *uint32, size *uint32,
	lofs uint32, tofs uint32, link *uint16) error {
	// One 28-byte read instead of eleven small ones (same bytes, same final position)
	var b [28]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	le := binary.LittleEndian
	s.Group = le.Uint16(b[0:])
	s.Number = le.Uint16(b[2:])
	s.Size[0] = le.Uint16(b[4:])
	s.Size[1] = le.Uint16(b[6:])
	s.Offset[0] = int16(le.Uint16(b[8:]))
	s.Offset[1] = int16(le.Uint16(b[10:]))
	*link = le.Uint16(b[12:])
	s.rle = -int(b[14])
	s.coldepth = b[15]
	*ofs = le.Uint32(b[16:])
	*size = le.Uint32(b[20:])
	s.palidx = int(le.Uint16(b[24:]))
	tmp := le.Uint16(b[26:])
	if tmp&1 == 0 {
		*ofs += lofs
	} else {
		*ofs += tofs
	}
	return nil
}

func (s *Sprite) Rle8Decode(rle []byte) (p []byte) {
	if len(rle) == 0 {
		return rle
	}
	p = make([]byte, int(s.Size[0])*int(s.Size[1]))
	i, j := 0, 0
	for j < len(p) {
		n, d := 1, rle[i]
		if i < len(rle)-1 {
			i++
		}
		if d&0xc0 == 0x40 {
			n = int(d & 0x3f)
			d = rle[i]
			if i < len(rle)-1 {
				i++
			}
		}
		for ; n > 0; n-- {
			if j < len(p) {
				p[j] = d
				j++
			}
		}
	}
	return
}

func (s *Sprite) Rle5Decode(rle []byte) (p []byte) {
	if len(rle) == 0 {
		return rle
	}
	p = make([]byte, int(s.Size[0])*int(s.Size[1]))
	i, j := 0, 0
	for j < len(p) {
		rl := int(rle[i])
		if i < len(rle)-1 {
			i++
		}
		dl := int(rle[i] & 0x7f)
		c := byte(0)
		if rle[i]>>7 != 0 {
			if i < len(rle)-1 {
				i++
			}
			c = rle[i]
		}
		if i < len(rle)-1 {
			i++
		}
		for {
			if j < len(p) {
				p[j] = c
				j++
			}
			rl--
			if rl < 0 {
				dl--
				if dl < 0 {
					break
				}
				c = rle[i] & 0x1f
				rl = int(rle[i] >> 5)
				if i < len(rle)-1 {
					i++
				}
			}
		}
	}
	return
}

func (s *Sprite) Lz5Decode(rle []byte) (p []byte) {
	if len(rle) == 0 {
		return rle
	}
	p = make([]byte, int(s.Size[0])*int(s.Size[1]))
	i, j, n := 0, 0, 0
	ct, cts, rb, rbc := rle[i], uint(0), byte(0), uint(0)
	if i < len(rle)-1 {
		i++
	}
	for j < len(p) {
		d := int(rle[i])
		if i < len(rle)-1 {
			i++
		}
		if ct&byte(1<<cts) != 0 {
			if d&0x3f == 0 {
				d = (d<<2 | int(rle[i])) + 1
				if i < len(rle)-1 {
					i++
				}
				n = int(rle[i]) + 2
				if i < len(rle)-1 {
					i++
				}
			} else {
				rb |= byte(d & 0xc0 >> rbc)
				rbc += 2
				n = int(d & 0x3f)
				if rbc < 8 {
					d = int(rle[i]) + 1
					if i < len(rle)-1 {
						i++
					}
				} else {
					d = int(rb) + 1
					rb, rbc = 0, 0
				}
			}
			for {
				if j < len(p) {
					p[j] = p[j-d]
					j++
				}
				n--
				if n < 0 {
					break
				}
			}
		} else {
			if d&0xe0 == 0 {
				n = int(rle[i]) + 8
				if i < len(rle)-1 {
					i++
				}
			} else {
				n = d >> 5
				d &= 0x1f
			}
			for ; n > 0; n-- {
				if j < len(p) {
					p[j] = byte(d)
					j++
				}
			}
		}
		cts++
		if cts >= 8 {
			ct, cts = rle[i], 0
			if i < len(rle)-1 {
				i++
			}
		}
	}
	return
}

func (s *Sprite) readV2(f io.ReadSeeker, offset int64, datasize uint32) error {
	if -s.rle >= 10 && -s.rle <= 12 {
		// PNG sprites are decoded straight from the file, which works even if the stored size is wrong
		f.Seek(offset+4, 0)
		return s.decodePngV2(f)
	}
	data, err := s.readV2Data(f, offset, datasize)
	if err != nil {
		return err
	}
	return s.decodeV2(data)
}

// Reads an SFFv2 sprite's data without decoding it, so it can be decoded later in parallel
func (s *Sprite) readV2Data(f io.ReadSeeker, offset int64, datasize uint32) ([]byte, error) {
	if s.rle > 0 {
		return nil, nil
	}
	if s.rle == 0 {
		f.Seek(offset, 0)
		px := make([]uint8, datasize)
		if _, err := io.ReadFull(f, px); err != nil {
			// Keep truncated raw sprites blank instead of uploading partial pixels.
			clear(px)
		}
		return px, nil
	}
	f.Seek(offset+4, 0)
	if datasize < 4 {
		datasize = 4
	}
	data := make([]byte, datasize-4)
	if _, err := io.ReadFull(f, data); err != nil {
		format := -s.rle
		if 2 <= format && format <= 4 {
			panic(err)
		}
		return nil, err
	}
	return data, nil
}

// Decodes the data read by readV2Data and queues the texture upload
func (s *Sprite) decodeV2(data []byte) error {
	if s.rle > 0 {
		return nil
	}
	if s.rle == 0 {
		switch s.coldepth {
		case 8:
			s.SetPxl(data)
		case 24, 32:
			s.SetRaw(data, int32(s.Size[0]), int32(s.Size[1]), int32(s.coldepth))
		default:
			return Error("Unknown color depth")
		}
		return nil
	}
	switch -s.rle {
	case 2:
		s.SetPxl(s.Rle8Decode(data))
	case 3:
		s.SetPxl(s.Rle5Decode(data))
	case 4:
		s.SetPxl(s.Lz5Decode(data))
	case 10, 11, 12:
		return s.decodePngV2(bytes.NewReader(data))
	default:
		return Error("Unknown format")
	}
	return nil
}

func (s *Sprite) decodePngV2(r io.Reader) error {
	img, err := png.Decode(r)
	if err != nil {
		return err
	}
	if -s.rle == 10 {
		var px []byte
		if pi, ok := img.(*image.Paletted); ok {
			px = pi.Pix
		}
		s.SetPxl(px)
		return nil
	}
	// SetRaw premultiplies in place. Reuse the decoder's pixels when they're straight RGBA or opaque
	rect := img.Bounds()
	var pixels []byte
	switch dst := img.(type) {
	case *image.NRGBA:
		pixels = dst.Pix
	case *image.RGBA:
		if dst.Opaque() {
			pixels = dst.Pix
		}
	}
	if pixels == nil {
		nrgba := image.NewNRGBA(rect)
		draw.Draw(nrgba, rect, img, rect.Min, draw.Src)
		pixels = nrgba.Pix
	}
	s.SetRaw(pixels, int32(rect.Dx()), int32(rect.Dy()), 32)
	return nil
}

// Update the cached palette for the sprite then return it
// Next time the sprite is drawn, it will only need a new texture if the reference changed
// This should always be called when updating a PalTex
func (s *Sprite) CachePalTex(pal []uint32) Texture {
	// If cached texture doesn't match, update or replace it
	if s.PalTex == nil || !slices.Equal(pal, s.paltemp) {
		// Previously we were always generating a new texture in this branch
		if s.PalTex == nil {
			s.PalTex = NewTextureFromPalette(pal)
		} else {
			s.PalTex.SetSubData(Pal32ToBytes(pal))
		}
		// Update cache reference for the next comparison
		s.paltemp = append([]uint32{}, pal...)
	}
	return s.PalTex
}

func (s *Sprite) Draw(x, y, xscale, yscale float32, rxadd float32, rot Rotation, projectionMode int32, fLength float32, fx *PalFX, window *[4]int32) {
	if s.Tex == nil {
		return
	}

	x += float32(sys.gameWidth-320)/2 - xscale*float32(s.Offset[0])
	y += float32(sys.gameHeight-240) - yscale*float32(s.Offset[1])
	var rcx, rcy float32

	if rot.IsZero() {
		if xscale < 0 {
			x *= -1
		}
		if yscale < 0 {
			y *= -1
		}
		rcx, rcy = rcx*sys.widthScale, 0
	} else {
		rcx, rcy = (x+rcx)*sys.widthScale, y*sys.heightScale
		x, y = Abs(xscale)*float32(s.Offset[0]), Abs(yscale)*float32(s.Offset[1])
	}

	rp := RenderParams{
		tex:            s.Tex,
		paltex:         s.PalTex,
		size:           s.Size,
		x:              -x * sys.widthScale,
		y:              -y * sys.heightScale,
		tile:           notiling,
		xts:            xscale * sys.widthScale,
		xbs:            xscale * sys.widthScale,
		ys:             yscale * sys.heightScale,
		vs:             1,
		rxadd:          rxadd,
		xas:            1,
		yas:            1,
		rot:            rot,
		tint:           0,
		blendMode:      TT_add,
		blendAlpha:     [2]int32{int32(255 * sys.brightness), 0},
		mask:           0,
		pfx:            fx,
		window:         window,
		rcx:            rcx,
		rcy:            rcy,
		projectionMode: projectionMode,
		fLength:        fLength * sys.heightScale,
		xOffset:        -xscale * float32(s.Offset[0]),
		yOffset:        -yscale * float32(s.Offset[1]),
	}
	RenderSprite(rp)
}

type SffHeader struct {
	Version                  [4]byte // verhi, verlo1, verlo2, verlo3
	FirstSpriteHeaderOffset  uint32
	FirstPaletteHeaderOffset uint32
	NumberOfSprites          uint32
	NumberOfPalettes         uint32
}

func (sh *SffHeader) Read(r io.Reader, lofs *uint32, tofs *uint32) error {
	buf := make([]byte, 12)
	n, err := r.Read(buf)
	if err != nil {
		return err
	}
	// Read signature
	if string(buf[:n]) != "ElecbyteSpr\x00" {
		return Error("Unrecognized SFF file, invalid header")
	}

	read := func(x interface{}) error {
		return binary.Read(r, binary.LittleEndian, x)
	}

	// Read verlo3
	if err := read(&sh.Version[3]); err != nil {
		return err
	}
	// Read verlo2
	if err := read(&sh.Version[2]); err != nil {
		return err
	}
	// Read verlo1
	if err := read(&sh.Version[1]); err != nil {
		return err
	}
	// Read verhi
	if err := read(&sh.Version[0]); err != nil {
		return err
	}

	var dummy uint32
	if err := read(&dummy); err != nil {
		return err
	}

	switch sh.Version[0] {
	case 1:
		sh.FirstPaletteHeaderOffset, sh.NumberOfPalettes = 0, 0
		if err := read(&sh.NumberOfSprites); err != nil {
			return err
		}
		if err := read(&sh.FirstSpriteHeaderOffset); err != nil {
			return err
		}
		if err := read(&dummy); err != nil {
			return err
		}
	case 2:
		for i := 0; i < 4; i++ {
			if err := read(&dummy); err != nil {
				return err
			}
		}
		if err := read(&sh.FirstSpriteHeaderOffset); err != nil {
			return err
		}
		if err := read(&sh.NumberOfSprites); err != nil {
			return err
		}
		if err := read(&sh.FirstPaletteHeaderOffset); err != nil {
			return err
		}
		if err := read(&sh.NumberOfPalettes); err != nil {
			return err
		}
		if err := read(lofs); err != nil {
			return err
		}
		if err := read(&dummy); err != nil {
			return err
		}
		if err := read(tofs); err != nil {
			return err
		}
	default:
		return Error("Unrecognized SFF version")
	}

	return nil
}

type Sff struct {
	header       SffHeader
	sprites      map[[2]uint16]*Sprite
	palList      PaletteList
	filename     string
	debugMissing map[[2]uint16]bool // Sprites not found by animations
	SpriteTextureAtlas
	actPaletteData map[string][]uint32
	actPaletteRefs map[int]int
}

type SffType int

const (
	SffTypeChar = SffType(iota)
	SffTypeLifeBar
	SffTypeFont
	SffTypeStage
	SffTypeOther
)

func newSff(sffType SffType) (s *Sff) {
	s = &Sff{sprites: make(map[[2]uint16]*Sprite)}
	s.palList.init()
	switch sffType {
	case SffTypeLifeBar:
		s.SpriteTextureAtlas.textureSize = sys.cfg.Video.LifeBarTextureAtlasSize
	case SffTypeStage:
		s.SpriteTextureAtlas.textureSize = sys.cfg.Video.StageTextureAtlasSize
	case SffTypeChar:
		s.SpriteTextureAtlas.textureSize = sys.cfg.Video.CharacterTextureAtlasSize
	case SffTypeFont:
		s.SpriteTextureAtlas.textureSize = sys.cfg.Video.FontTextureAtlasSize
	default:
		s.SpriteTextureAtlas.textureSize = sys.cfg.Video.TextureAtlasSize
	}
	// Pre-allocation creates false positives when checking if a palette exists
	//for i := uint16(1); i <= uint16(sys.cfg.Config.PaletteMax); i++ {
	//	s.palList.PalTable[[...]uint16{1, i}], _ = s.palList.NewPal()
	//}
	return
}

// Find an already loaded SFF we can borrow. Replaces SFF caching
func findActiveSff(filename string) *Sff {
	// This would be clean, but it'd make multiple instances of the same character all do a full SFF reload
	//if sys.reloadFlg {
	//	return nil
	//}

	// Scan characters
	for i := range sys.cgi {
		if sys.cgi[i].sff != nil && sys.cgi[i].sff.filename == filename {
			return sys.cgi[i].sff
		}
	}

	// Scan stage
	if sys.stage != nil && sys.stage.sff != nil && sys.stage.sff.filename == filename {
		return sys.stage.sff
	}

	// Scan common FX
	for _, ffx := range sys.ffx {
		if ffx != nil && ffx.sff != nil && ffx.sff.filename == filename {
			return ffx.sff
		}
	}

	return nil
}

// Deep loaders should be able to abort quickly when pre-match load is canceled.
func loadingCanceled() bool {
	return sys.loader.cancelRequested() || sys.gameEnd || sys.loader.state == LS_Cancel
}

// bufReadSeeker adds a small read buffer to a ReadSeeker. SFF loading does many tiny reads and
// short jumps (sprite headers, palette flags); on an unbuffered file each one is a system call.
// Seeks only move the logical position; reads inside the buffered window cost no system call.
// Reads at least as large as the buffer bypass it.
type bufReadSeeker struct {
	r        io.ReadSeeker
	buf      []byte
	bufStart int64 // file offset of buf[0]
	bufLen   int   // valid bytes in buf
	pos      int64 // logical position
	size     int64 // file size, -1 until needed
}

func newBufReadSeeker(r io.ReadSeeker) *bufReadSeeker {
	return &bufReadSeeker{r: r, buf: make([]byte, 4096), size: -1}
}

// A positional read avoids a separate seek for each refill. Not on Windows, where ReadAt seeks to save and restore the file position
func (b *bufReadSeeker) readAt(p []byte, offset int64) (int, error) {
	if r, ok := b.r.(io.ReaderAt); ok && runtime.GOOS != "windows" {
		return r.ReadAt(p, offset)
	}
	if _, err := b.r.Seek(offset, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(b.r, p)
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	return n, err
}

func (b *bufReadSeeker) fill(start int64, size int) error {
	var err error
	b.bufStart = start
	b.bufLen, err = b.readAt(b.buf[:size], start)
	return err
}

func (b *bufReadSeeker) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.pos >= b.bufStart && b.pos < b.bufStart+int64(b.bufLen) {
		n := copy(p, b.buf[b.pos-b.bufStart:b.bufLen])
		b.pos += int64(n)
		return n, nil
	}
	if len(p) >= len(b.buf) {
		n, err := b.readAt(p, b.pos)
		b.pos += int64(n)
		return n, err
	}
	start := b.pos
	if b.bufLen > 0 && b.pos < b.bufStart {
		// Moving backwards (e.g. the SFFv1 palette marker scan): fill the window so it ends at the
		// requested bytes, otherwise every step back would refill the whole buffer
		start = max(0, b.pos+int64(len(p))-int64(len(b.buf)))
	}
	err := b.fill(start, len(b.buf))
	if b.pos >= start+int64(b.bufLen) {
		if err == io.ErrUnexpectedEOF || err == nil {
			err = io.EOF
		}
		return 0, err
	}
	m := copy(p, b.buf[b.pos-start:b.bufLen])
	b.pos += int64(m)
	return m, nil
}

func (b *bufReadSeeker) Seek(offset int64, origin int) (int64, error) {
	var np int64
	switch origin {
	case io.SeekStart:
		np = offset
	case io.SeekCurrent:
		np = b.pos + offset
	case io.SeekEnd:
		if b.size < 0 {
			sz, err := b.r.Seek(0, io.SeekEnd)
			if err != nil {
				return b.pos, err
			}
			b.size = sz
		}
		np = b.size + offset
	default:
		return b.pos, fmt.Errorf("bufReadSeeker: bad origin %d", origin)
	}
	if np < 0 {
		return b.pos, fmt.Errorf("bufReadSeeker: negative position")
	}
	b.pos = np
	return np, nil
}

// Loads the full SFF file
func loadSff(filename string, sffType SffType, isMainThread bool, isActPal bool) (*Sff, error) {
	if loadingCanceled() {
		return nil, ErrLoadingCanceled
	}
	// Borrow an existing SFF if possible
	if s := findActiveSff(filename); s != nil {
		return s, nil
	}
	// The match loader may have started reading it already
	if sffType == SffTypeChar && !isMainThread && !isActPal {
		if s, ok, err := takeSffReadAhead(filename); ok {
			return s, err
		}
	}
	return readSff(filename, sffType, isMainThread, isActPal, loadingCanceled)
}

// Character SFFs the match loader reads on other threads, while the stage and the other characters load
var sffReadAhead struct {
	sync.Mutex
	reads map[string]*sffRead
	wg    sync.WaitGroup
	stop  atomic.Bool
}

type sffRead struct {
	done chan struct{}
	sff  *Sff
	err  error
}

// Starts reading a character SFF on another thread, for the loadSff that will need it
func readSffAhead(filename string) {
	r := &sffReadAhead
	r.Lock()
	defer r.Unlock()
	if r.reads[filename] != nil {
		return
	}
	if r.reads == nil {
		r.reads = make(map[string]*sffRead)
	}
	read := &sffRead{done: make(chan struct{})}
	r.reads[filename] = read
	r.wg.Add(1)
	SafeGo(func() {
		defer r.wg.Done()
		defer close(read.done)
		read.sff, read.err = readSff(filename, SffTypeChar, false, false, func() bool { return loadingCanceled() || r.stop.Load() })
	})
}

// Hands over an SFF read ahead, waiting until it's done
func takeSffReadAhead(filename string) (*Sff, bool, error) {
	r := &sffReadAhead
	r.Lock()
	read := r.reads[filename]
	delete(r.reads, filename)
	r.Unlock()
	if read == nil {
		return nil, false, nil
	}
	<-read.done
	return read.sff, true, read.err
}

// Stops the reads no character used once the load ends
func finishSffReadAhead() {
	r := &sffReadAhead
	r.stop.Store(true)
	r.wg.Wait()
	r.stop.Store(false)
	r.Lock()
	r.reads = nil
	r.Unlock()
}

func readSff(filename string, sffType SffType, isMainThread bool, isActPal bool, stop func() bool) (*Sff, error) {
	s := newSff(sffType)
	s.filename = filename

	fh, err := OpenFile(filename)
	if err != nil {
		return nil, err
	}

	defer func() {
		chk(fh.Close())
	}()
	// SFF loading does many tiny reads and short seeks; buffer them
	f := newBufReadSeeker(fh)

	var lofs, tofs uint32
	if err := s.header.Read(f, &lofs, &tofs); err != nil {
		return nil, err
	}

	// Load SFFv2 palettes
	if _, err := s.loadPalettes(f, lofs, true); err != nil {
		return nil, err
	}

	// SFFv2 keeps the headers together, far from the pixels. Give them a separate buffer.
	headers := f
	if s.header.Version[0] == 2 {
		headers = newBufReadSeeker(fh)
	}
	// Load sprites
	spriteList := make([]*Sprite, int(s.header.NumberOfSprites))
	var prev *Sprite
	shofs := int64(s.header.FirstSpriteHeaderOffset)
	// Sprites decode on other threads while the file is read. Links are set up after, to get the finished textures
	// Characters and stages of a match load off the main thread, so their decoding can wait for uploads
	matchSprites := !isMainThread && (sffType == SffTypeChar || sffType == SffTypeStage)
	dec := newSffDecoder(isMainThread, matchSprites, stop)
	defer dec.finish()
	var decodeJobs []*sffDecodeJob
	var links [][2]int
	for i := range spriteList {
		if stop() {
			return nil, ErrLoadingCanceled
		}
		headers.Seek(shofs, io.SeekStart)
		spr := newSprite()
		spriteList[i] = spr
		spr.textureAtlas = &s.SpriteTextureAtlas
		spr.noHitPixels = matchSprites
		var xofs, size uint32
		var indexOfPrevious uint16
		switch s.header.Version[0] {
		case 1:
			err = spr.readHeader(headers, &xofs, &size, &indexOfPrevious)
		case 2:
			err = spr.readHeaderV2(headers, &xofs, &size, lofs, tofs, &indexOfPrevious)
		}
		if err != nil {
			return nil, err
		}
		if size == 0 {
			if int(indexOfPrevious) < i {
				if stop() {
					return nil, ErrLoadingCanceled
				}
				links = append(links, [2]int{i, int(indexOfPrevious)})
			} else {
				spr.palidx = 0 // index out of range
			}
		} else {
			switch s.header.Version[0] {
			case 1:
				isCharFirstSprite := (sffType == SffTypeChar || isActPal) && (prev == nil || spr.Group == 0 && spr.Number == 0)
				data, err := spr.readV1Data(f, &s.header, shofs+32, size,
					xofs, prev, &s.palList, isCharFirstSprite)
				if err != nil {
					return nil, err
				}
				if isActPal && spr.Group == 0 && spr.Number == 0 {
					spr.Pal = nil
					spr.palidx = 0
				}
				dec.add(&sffDecodeJob{spr: spr, data: data, v1: true})
			case 2:
				data, err := spr.readV2Data(f, int64(xofs), size)
				j := &sffDecodeJob{spr: spr, data: data, xofs: xofs, size: size, failed: err != nil}
				decodeJobs = append(decodeJobs, j)
				// Data that couldn't be read is decoded from the file again below
				if !j.failed {
					dec.add(j)
				}
			}
			prev = spr
		}
		key := [2]uint16{spr.Group, spr.Number}
		if s.sprites[key] != nil {
			LogMessage("WARNING: Duplicate sprite key in %v: %v,%v (index %v ignored)", filename, spr.Group, spr.Number, i)
		} else {
			s.sprites[key] = spr
		}
		if s.header.Version[0] == 1 {
			shofs = int64(xofs)
		} else {
			shofs += 28
		}
		if isMainThread {
			if stop() {
				return nil, ErrLoadingCanceled
			}
			sys.runMainThreadTask()
		}
	}
	if err := dec.finish(); err != nil {
		return nil, err
	}
	// Sprites whose stored data didn't decode are read again straight from the file
	for _, j := range decodeJobs {
		if j.failed {
			if err := j.spr.readV2(f, int64(j.xofs), j.size); err != nil {
				return nil, err
			}
		}
	}
	for _, l := range links {
		spriteList[l[0]].shareCopy(spriteList[l[1]])
	}
	if isMainThread {
		sys.runMainThreadTask()
	}
	if stop() {
		return nil, ErrLoadingCanceled
	}

	return s, nil
}

type sffDecodeJob struct {
	spr        *Sprite
	data       []byte
	xofs, size uint32
	v1         bool
	failed     bool
}

// Decodes SFF sprites on several threads while the file is read, keeping only a few in memory
type sffDecoder struct {
	jobs         chan *sffDecodeJob
	wg           sync.WaitGroup
	canceled     atomic.Bool
	isMainThread bool
	throttle     bool // waits while too many decoded sprites wait for upload
	finishOnce   sync.Once
}

func newSffDecoder(isMainThread, throttle bool, stop func() bool) *sffDecoder {
	workers := loadWorkerCount()
	if isMainThread {
		// The main thread only reads the file, so all the other threads can decode
		workers = decodeThreadCount()
	}
	d := &sffDecoder{jobs: make(chan *sffDecodeJob, 4*workers), isMainThread: isMainThread, throttle: throttle}
	for w := 0; w < workers; w++ {
		d.wg.Add(1)
		SafeGo(func() {
			defer d.wg.Done()
			for j := range d.jobs {
				if d.throttle {
					waitForSpriteUploads(stop)
				}
				if stop() {
					d.canceled.Store(true)
				}
				if !d.canceled.Load() {
					withDecodeSlot(func() {
						if j.v1 {
							j.spr.SetPxl(j.spr.RlePcxDecode(j.data))
						} else {
							j.failed = j.spr.decodeV2(j.data) != nil
						}
					})
				}
				// A canceled decoder only empties the queue
				j.data = nil
			}
		})
	}
	return d
}

// Queues a sprite for decoding. On the main thread, it keeps running queued tasks while it waits
func (d *sffDecoder) add(j *sffDecodeJob) {
	if !d.isMainThread {
		d.jobs <- j
		return
	}
	for {
		select {
		case d.jobs <- j:
			return
		case task := <-sys.mainThreadTask:
			task()
		}
	}
}

// Waits until every queued sprite is decoded. Safe to call more than once
func (d *sffDecoder) finish() error {
	d.finishOnce.Do(func() {
		close(d.jobs)
		if d.isMainThread {
			waitOnMainThread(&d.wg)
		} else {
			d.wg.Wait()
		}
	})
	if d.canceled.Load() {
		return ErrLoadingCanceled
	}
	return nil
}

// Tracks SFFv1 palette sharing while reading sprite headers
type sffv1PalState struct {
	state           int
	current         int
	location        int64
	initialLocation int64
}

// Updates the current palette state based on the sprite header
func (p *sffv1PalState) update(sprite *Sprite, ps byte, xofs uint32) {
	if sprite.Group == 0 && sprite.Number == 0 {
		p.state = 2
		p.location = p.initialLocation
	} else if ps == 0 && p.state == 2 {
		p.state = 3
		p.current++
		p.location = int64(xofs - 768)
	} else if ps == 0 {
		if p.current == 0 {
			p.state = 1
		}
		p.current++
		p.location = int64(xofs - 768)
	}
}

func readPcxPalette(r io.Reader, pal []uint32) error {
	var data [256 * 3]byte
	if _, err := io.ReadFull(r, data[:]); err != nil {
		return err
	}
	for i := range pal {
		rgb := data[i*3:]
		pal[i] = 0xff000000 | uint32(rgb[2])<<16 | uint32(rgb[1])<<8 | uint32(rgb[0])
	}
	pal[0] &= 0xffffff
	return nil
}

// Reads an SFFv1 palette from the specified file offset
func readSffv1Palette(f io.ReadSeeker, offset int64) ([]uint32, error) {
	if offset <= 0 {
		return nil, nil
	}
	if _, err := f.Seek(offset, 0); err != nil {
		return nil, err
	}
	pal := make([]uint32, 256)
	if err := readPcxPalette(f, pal); err != nil {
		return nil, err
	}
	return pal, nil
}

// Reads a sprite's physical SFFv2 palette, following palette links in the file
func (s *Sff) readSffv2Palette(f io.ReadSeeker, lofs uint32, index uint16) ([]uint32, error) {
	read := func(x interface{}) error {
		return binary.Read(f, binary.LittleEndian, x)
	}

	var offset, size uint32
	previous := index + 1
	for size == 0 && previous != index {
		previous = index
		headerOffset := s.header.FirstPaletteHeaderOffset + uint32(index)*16
		f.Seek(int64(headerOffset)+6, io.SeekStart)
		if err := read(&index); err != nil {
			return nil, err
		}
		if err := read(&offset); err != nil {
			return nil, err
		}
		if err := read(&size); err != nil {
			return nil, err
		}
	}

	return s.ReadPalette(f, int64(lofs+offset), size)
}

func (s *Sff) readSffv2BaseSpritePalette(f io.ReadSeeker, lofs, tofs uint32) ([]uint32, error) {
	var spr Sprite
	var ofs, size uint32
	var link uint16
	readHeader := func(i uint32) error {
		offset := int64(s.header.FirstSpriteHeaderOffset) + int64(i)*28
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
		return spr.readHeaderV2(f, &ofs, &size, lofs, tofs, &link)
	}
	for i := uint32(0); i < s.header.NumberOfSprites; i++ {
		if err := readHeader(i); err != nil {
			return nil, err
		}
		if spr.Group != 0 || spr.Number != 0 {
			continue
		}
		palIndex := spr.palidx
		if palIndex >= len(s.palList.palettes) {
			break
		}
		// Linked sprites keep their own palette index but inherit the pixel format
		for size == 0 && uint32(link) < i {
			i = uint32(link)
			if err := readHeader(i); err != nil {
				return nil, err
			}
		}
		if size > 0 && spr.coldepth <= 8 {
			return s.palList.palettes[palIndex], nil
		}
		break
	}
	return nil, nil
}

// Loads a SFF with only specific sprites
func preloadSff(filename string, sffType SffType, preloadSpr map[[2]uint16]bool, selectableKeys map[int][2]uint16) (*Sff, []int32, error) {
	sff := newSff(sffType)
	sff.filename = filename

	fh, err := OpenFile(filename)
	if err != nil {
		return nil, nil, err
	}

	defer func() {
		chk(fh.Close())
	}()
	// SFF loading does many tiny reads and short seeks; buffer them
	f := newBufReadSeeker(fh)

	// Read SFF header
	var lofs, tofs uint32
	if err := sff.header.Read(f, &lofs, &tofs); err != nil {
		return nil, nil, err
	}
	if sff.header.Version[0] == 2 && sffType == SffTypeChar {
		sff.palList.selectableKeys = selectableKeys
	}

	read := func(x interface{}) error {
		return binary.Read(f, binary.LittleEndian, x)
	}

	// Load SFFv2 palettes
	palKeys, err := sff.loadPalettes(f, lofs, false)
	if err != nil {
		return nil, nil, err
	}

	// Prepare sprite reading
	var shofs, xofs, size uint32 = sff.header.FirstSpriteHeaderOffset, 0, 0
	var indexOfPrevious uint16
	pl := &PaletteList{}
	pl.init()
	spriteList := make([]*Sprite, int(sff.header.NumberOfSprites))
	var prev *Sprite
	preloadSprNum := len(preloadSpr)
	preloadRef := make(map[int]bool)
	headerXofs := make([]uint32, len(spriteList))
	headerSize := make([]uint32, len(spriteList))
	headerShofs32 := make([]int64, len(spriteList)) // only used with Version[0] == 1
	var palState sffv1PalState
	// Find the physical index of the character's colored palette, keeping the last duplicate
	coloredPalette := -1
	for i, key := range slices.Backward(palKeys) {
		if key == [2]uint16{1, 1} {
			coloredPalette = i
			break
		}
	}
	var fallbackPalette []uint32
	if coloredPalette < 0 && len(palKeys) > 0 && sffType == SffTypeChar && sff.header.Version[0] == 2 {
		fallbackPalette, err = sff.readSffv2BaseSpritePalette(f, lofs, tofs)
		if err != nil {
			return nil, nil, err
		}
	}
	setFallbackPalette := func(spr *Sprite) {
		if spr.coldepth > 8 {
			return
		}
		palIndex := spr.palidx
		spr.palidx, spr.Pal = 1, nil
		if palIndex < len(sff.palList.palettes) {
			spr.Pal = sff.palList.palettes[palIndex]
			// Palette links share the same data as the source palette
			if len(spr.Pal) > 0 && &spr.Pal[0] == &fallbackPalette[0] {
				spr.palidx = 0
			}
		}
	}

	for i := range spriteList {
		spr := newSprite()
		spriteList[i] = spr
		spr.textureAtlas = &sys.SpriteTextureAtlas
		f.Seek(int64(shofs), io.SeekStart)
		switch sff.header.Version[0] {
		case 1:
			// After a large sprite, fetch only the 18-byte header and the palette flag
			if size >= uint32(len(f.buf)) && int64(shofs) >= f.bufStart+int64(f.bufLen) {
				if err := f.fill(int64(shofs), 19); err != nil {
					return nil, nil, err
				}
			}
			if err := spr.readHeader(f, &xofs, &size, &indexOfPrevious); err != nil {
				return nil, nil, err
			}
			//Check if the sprite uses a shared palette or not, in this format every sprite needs to be checked.
			if i > 0 {
				var ps byte
				if err := read(&ps); err != nil {
					return nil, nil, err
				}
				palState.update(spr, ps, xofs)
			} else {
				palState.location = int64(xofs - 768)
				palState.initialLocation = palState.location
			}
			f.Seek(-1, io.SeekCurrent) //Return to where it was.
			headerShofs32[i] = int64(shofs + 32)
		case 2:
			if err := spr.readHeaderV2(f, &xofs, &size,
				lofs, tofs, &indexOfPrevious); err != nil {
				return nil, nil, err
			}
		}
		headerXofs[i] = xofs
		headerSize[i] = size
		key := [2]uint16{spr.Group, spr.Number}
		if _, ok := preloadSpr[key]; ok || (prev == nil && spr.palidx < 0) {
			if ok {
				ok = sff.sprites[key] == nil
			}
			// sprite
			if size == 0 {
				base := int(indexOfPrevious)
				copyPal := func(srcIdx int) {
					src := spriteList[srcIdx]
					spr.shareCopy(src)
					if len(fallbackPalette) > 0 {
						setFallbackPalette(spr)
						return
					}
					if src.palidx < 0 || int(src.palidx) >= len(pl.paletteMap) {
						spr.palidx = 0
					} else {
						spr.palidx = src.palidx
					}
				}
				switch {
				case preloadRef[base]:
					copyPal(base)
				case base < i:
					bxofs, bsize := headerXofs[base], headerSize[base]
					if bsize > 0 {
						var err error
						switch sff.header.Version[0] {
						case 1:
							isCharFirstSprite := (sffType == SffTypeChar) && (prev == nil || spriteList[base].Group == 0 && spriteList[base].Number == 0)
							err = spriteList[base].read(f, &sff.header, headerShofs32[base], bsize,
								bxofs, prev, pl, isCharFirstSprite)
						case 2:
							err = spriteList[base].readV2(f, int64(bxofs), bsize)
						}
						if err != nil {
							return nil, nil, err
						}
						preloadRef[base] = true
						copyPal(base)
					} else {
						spr.palidx = 0
					}
				default:
					spr.palidx = 0 // index out of range
				}
			} else {
				switch sff.header.Version[0] {
				case 1:
					isCharFirstSprite := (sffType == SffTypeChar) && (prev == nil || spr.Group == 0 && spr.Number == 0)
					if err := spr.read(f, &sff.header, int64(shofs+32), size,
						xofs, prev, pl, isCharFirstSprite); err != nil {
						return nil, nil, err
					}
				case 2:
					if err := spr.readV2(f, int64(xofs), size); err != nil {
						return nil, nil, err
					}
				}
				if ok {
					// palette
					if sff.header.Version[0] == 1 {
						// Try palette from list
						spr.Pal = pl.Get(spr.palidx)
						if spr.palidx >= sys.cfg.Config.PaletteMax || spr.palidx < 0 {
							spr.palidx = 0
						}
						if spr.Pal == nil {
							spr.palidx = 0
						}
						// Base or shared sprites, force palette read from file (keeps shared ones in sync)
						if spr.Group == 0 && spr.Number == 0 || palState.state%2 == 0 {
							if pal, err := readSffv1Palette(f, palState.location); err != nil {
								return nil, nil, err
							} else if pal != nil {
								spr.Pal = pal
								spr.palidx = 0 // shared
							}
							f.Seek(int64(xofs), io.SeekStart) // reset pointer to sprite data
						} else {
							// Unique palette, keep as is
							spr.palidx = 1
						}
						// Detect SFFv1 sprites that have their own entry but
						// physically use the same palette as the base palette.
						if pal := spr.Pal; pal != nil {
							if basePal := pl.Get(0); basePal != nil && slices.Equal(pal, basePal) {
								spr.sffv1BasePal = true
							}
						}
					} else if len(fallbackPalette) > 0 {
						setFallbackPalette(spr)
					} else if spr.coldepth <= 8 {
						var err error
						spr.Pal, err = sff.readSffv2Palette(f, lofs, uint16(spr.palidx))
						if err != nil {
							return nil, nil, err
						}

						//Uses palidx as if it were a boolean, used later to know if sprite's palette should be removed in favor of character's selected palette
						if spr.palidx != coloredPalette {
							spr.palidx = 1
						} else {
							spr.palidx = 0
						}
					}
				}
				if prev == nil {
					prev = spr
				}
			}
			preloadRef[i] = true
			if ok {
				sff.sprites[key] = spr
				spr.shrinkHitPixels()
				preloadSprNum--
				if preloadSprNum == 0 {
					break
				}
			}
		}
		if sff.header.Version[0] == 1 {
			shofs = xofs
		} else {
			shofs += 28
		}
	}

	// Build selectable palette list
	var selPal []int32
	if sff.header.Version[0] != 1 && sffType == SffTypeChar {
		for palNum := 1; palNum <= sys.cfg.Config.PaletteMax; palNum++ {
			if _, ok := sff.palList.findSelectablePalIndex(palNum); ok {
				selPal = append(selPal, int32(palNum))
			}
		}
	}
	// Keep the SFFv1 palettes loaded during preload available to animations using this SFF
	if sff.header.Version[0] == 1 {
		sff.palList = *pl
	}
	return sff, selPal, nil
}

// Loads all of a v2 SFF's palettes
// Returns palette keys in physical header order, including duplicates
// We also load all of them when preloading to avoid issues
// https://github.com/ikemen-engine/Ikemen-GO/issues/3460
func (s *Sff) loadPalettes(f io.ReadSeeker, lofs uint32, log bool) ([][2]uint16, error) {
	if s.header.Version[0] == 1 {
		return nil, nil
	}

	uniquePals := make(map[[2]uint16]int)
	var keys [][2]uint16

	// Read all 16-byte palette headers at once (was a seek and four small reads per palette)
	numPals := int(s.header.NumberOfPalettes)
	if numPals > 0 {
		// The count comes from the file; check it fits before allocating so a corrupt header
		// fails like a short read instead of requesting gigabytes
		fileSize, err := f.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		if int64(s.header.FirstPaletteHeaderOffset)+int64(numPals)*16 > fileSize {
			return nil, io.ErrUnexpectedEOF
		}
	}
	hdrs := make([]byte, numPals*16)
	if numPals > 0 {
		if _, err := f.Seek(int64(s.header.FirstPaletteHeaderOffset), io.SeekStart); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(f, hdrs); err != nil {
			return nil, err
		}
	}

	for i := 0; i < numPals; i++ {
		if loadingCanceled() {
			return nil, ErrLoadingCanceled
		}
		h := hdrs[i*16 : i*16+16]
		gn := [3]uint16{binary.LittleEndian.Uint16(h[0:]), binary.LittleEndian.Uint16(h[2:]), binary.LittleEndian.Uint16(h[4:])}
		link := binary.LittleEndian.Uint16(h[6:])
		ofs := binary.LittleEndian.Uint32(h[8:])
		plSize := binary.LittleEndian.Uint32(h[12:])
		key := [2]uint16{gn[0], gn[1]}
		var pal []uint32
		var idx int
		if old, ok := uniquePals[key]; ok {
			// Duplicate key
			idx = old
			pal = s.palList.Get(old)
			if log {
				LogMessage("WARNING: Duplicate palette key in %v: %v,%v (%v/%v)", s.filename, gn[0], gn[1], i+1, s.header.NumberOfPalettes)
			}
		} else if plSize == 0 {
			// Linked palette
			idx = int(link)
			pal = s.palList.Get(idx)
		} else {
			// Unique palette
			var err error
			pal, err = s.ReadPalette(f, int64(lofs+ofs), plSize)
			if err != nil {
				return nil, err
			}
			idx = i
		}
		uniquePals[key] = idx
		s.palList.SetSource(i, pal)
		s.palList.PalTable[key] = idx
		keys = append(keys, key)

		// Track SFFv2 palette entries that share the same physical palette.
		if idx != i {
			s.palList.duplicatePals[idx] = append(s.palList.duplicatePals[idx], i)
		}
		// Number of colors as specified in the SFF
		// We'll use a length check later instead because that's more reliable
		s.palList.numcols[key] = int(gn[2])

		// This no longer seems necessary after merging select screen and ingame palette codes
		// Clear conflicting selectable palette mapping
		//if i <= sys.cfg.Config.PaletteMax &&
		//	s.palList.PalTable[[2]uint16{1, uint16(i+1)}] == s.palList.PalTable[[2]uint16{gn[0], gn[1]}] &&
		//	(gn[0] != 1 || gn[1] != uint16(i+1)) {
		//	s.palList.PalTable[[2]uint16{1, uint16(i+1)}] = -1
		//}
	}

	return keys, nil
}

// Read one SFFv2 palette
func (s *Sff) ReadPalette(f io.ReadSeeker, offset int64, size uint32) ([]uint32, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}

	// Check how many colors are actually in the palette
	rawCount := int(size) / 4

	// Calculate necessary color depth in powers of 2 (optional)
	depth := 1
	for depth < rawCount {
		depth *= 2
	}

	// Clamp to hard limits
	if depth < 16 {
		depth = 16
	}
	if depth > 256 {
		depth = 256
	}

	// Allocate only what we need
	// Previously Ikemen always allocated 256 colors, but because of RemapPal we must respect the original color count
	pal := make([]uint32, depth)

	// Read all colors present in the file at once (was one 4-byte read per color)
	nRead := min(rawCount, len(pal))
	raw := make([]byte, nRead*4)
	if _, err := io.ReadFull(f, raw); err != nil {
		return nil, err
	}

	// Loop through the entire allocated palette, not just the colors found in the file
	for i := 0; i < len(pal); i++ {
		var rgba [4]byte

		// Only read from file while within bounds
		// If len(pal) > rawCount the rest will default to 0's
		if i < nRead {
			copy(rgba[:], raw[i*4:i*4+4])
		}

		// Fill in the alpha values
		if s.header.Version[2] == 0 { // Version 2.0.0.0 only? i.e. exclude 1.0.1.0 and 2.0.1.0?
			if i == 0 {
				rgba[3] = 0 // Index 0 forced transparent
			} else {
				rgba[3] = 255 // All others forced opaque
			}
		}

		pal[i] = uint32(rgba[3])<<24 | uint32(rgba[2])<<16 | uint32(rgba[1])<<8 | uint32(rgba[0])
	}

	return pal, nil
}

// Cache ACT reads by resolved path so slots and portraits can reuse the same file
func (s *Sff) cachedActPalette(filename string, dirs []string) []uint32 {
	path := SearchFile(filename, dirs)
	if pal, ok := s.actPaletteData[path]; ok {
		return pal
	}
	pal, err := readActPalette(path)
	if err != nil {
		LogMessage("Error reading %s", path)
	}
	if s.actPaletteData == nil {
		s.actPaletteData = make(map[string][]uint32)
	}
	s.actPaletteData[path] = pal
	return pal
}

// A zero slot loads every declared ACT for Lua callers that request the full palette list
func (s *Sff) loadActPalettes(ref, slot int) {
	if ref < 0 || ref >= len(sys.sel.charlist) {
		return
	}
	c := &sys.sel.charlist[ref]
	if c.sff == nil {
		return
	}
	maxPal := int(sys.cfg.Config.PaletteMax)
	searchDirs := []string{c.def, "", "data/"}
	detached := false

	for _, p := range c.pal {
		palSlot := int(p)
		filename := c.pal_sources[palSlot]
		_, internal := c.sff.palList.selectableKeys[palSlot]
		if filename == "" || internal || palSlot < 1 || palSlot > maxPal || (slot != 0 && palSlot != slot) {
			continue
		}
		if prevRef, ok := s.actPaletteRefs[palSlot]; ok && prevRef == ref {
			continue
		}
		pal := c.sff.cachedActPalette(filename, searchDirs)
		if pal == nil {
			continue
		}
		if !detached {
			// A portrait copy can still share the original palette table and storage
			s.palList.PalTable = maps.Clone(s.palList.PalTable)
			s.palList.numcols = maps.Clone(s.palList.numcols)
			s.palList.selectableACTs = maps.Clone(s.palList.selectableACTs)
			s.palList.palettes = slices.Clone(s.palList.palettes)
			s.palList.PalTex = slices.Clone(s.palList.PalTex)
			s.actPaletteRefs = maps.Clone(s.actPaletteRefs)
			if s.actPaletteRefs == nil {
				s.actPaletteRefs = make(map[int]int)
			}
			detached = true
		}

		if s.header.Version[0] == 2 {
			s.palList.setSffv2ACT(palSlot, slices.Clone(pal))
		} else {
			key := [2]uint16{1, uint16(palSlot)}
			targetIdx := palSlot - 1
			s.palList.SetSource(targetIdx, slices.Clone(pal))
			s.palList.PalTable[key] = targetIdx
			s.palList.PalTex[targetIdx] = nil
			s.palList.numcols[key] = 256 // ACT files are always 256 colors
		}
		s.actPaletteRefs[palSlot] = ref
	}
}

func (s *Sff) GetSprite(g, n uint16) *Sprite {
	if g == 0xFFFF {
		return nil
	}
	return s.sprites[[2]uint16{g, n}]
}

// Creates a copy of the sprite and its palette and returns a pointer to it
func (s *Sff) cloneSpriteWithPal(g, n uint16, pl *PaletteList) *Sprite {
	sys.runMainThreadTask() // Generate texture
	sp := s.GetSprite(g, n)
	if sp == nil {
		return nil
	}
	osp, pal := *sp, sp.GetPal(pl)
	osp.Pal = make([]uint32, len(pal))
	copy(osp.Pal, pal)
	return &osp
}

func requestScreenshot() {
	var size [2]int
	size[0], size[1] = sys.window.GetSize()

	// Sanitize WindowTitle for use in filenames
	re := regexp.MustCompile(`[<>:"/\\|?*]`)
	safeTitle := re.ReplaceAllString(sys.cfg.Config.WindowTitle, "_")
	safeTitle = strings.TrimSpace(safeTitle)
	safeTitle = strings.ReplaceAll(safeTitle, " ", "_")
	if safeTitle == "" {
		safeTitle = "ikemen"
	}

	filename := ""
	for i := sys.captureNum; i < 999; i++ {
		candidate := fmt.Sprintf("%s%s%03d.png", sys.cfg.Config.ScreenshotFolder, safeTitle, i)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			sys.captureNum = i + 1
			filename = candidate
			break
		}
	}
	if filename == "" {
		return
	}

	sys.screenshotSize = size
	sys.screenshotFile = filename
	gfx.BeginScreenshot(size[0], size[1])
}

// Worker goroutine. No GL calls, no sys.captureNum access.
func saveScreenshot(data []uint8, width, height int, filename string) {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))

	// GL returns rows bottom-up; Go images are top-down
	// Vulkan hands back top-down already, so it doesn't need the flip
	rowBytes := width * 4
	if gfx.GetName() == "Vulkan 1.3.239" {
		copy(img.Pix, data)
	} else {
		for y := 0; y < height; y++ {
			src := data[(height-1-y)*rowBytes : (height-y)*rowBytes]
			dst := img.Pix[y*rowBytes : (y+1)*rowBytes]
			copy(dst, src)
		}
	}

	// Force the alpha channel opaque in a single linear pass
	// Previously this loop ran for each pixel on screen
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}

	file, err := os.Create(filename)
	if err != nil {
		LogMessage("Screenshot save failed: %v", err)
		return
	}
	if err := png.Encode(file, img); err != nil {
		LogMessage("Screenshot encode failed: %v", err)
	}
	file.Close()
}
