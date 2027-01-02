package main

import (
	"math"
)

type Fade struct {
	active        bool
	time          int32
	totalTime     int32
	overlayDelay  int32
	col           [3]int32
	colEncoded    uint32
	animData      *Anim
	isFadeIn      bool
	timeRemaining int32
	snd           [2]int32
	sndSource     *Snd
}

func newFade() *Fade {
	return &Fade{
		time: 30,
		snd:  [2]int32{-1, 0},
	}
}

func (fa *Fade) reset() {
	if fa == nil {
		return
	}
	fa.active = false
	fa.timeRemaining = 0
	fa.totalTime = 0
	fa.overlayDelay = 0
	if fa.animData != nil {
		fa.animData.Reset()
	}
}

func (fa *Fade) animLength() int32 {
	if fa == nil || fa.animData == nil || fa.animData.anim == nil {
		return 0
	}
	return fa.animData.GetLength()
}

func (fa *Fade) colorFadeTime(animLen int32) int32 {
	if fa == nil || animLen > 0 {
		return 0
	}
	t := fa.time
	if t < 0 {
		return 0
	}
	return t
}

func (fa *Fade) duration() int32 {
	if fa == nil {
		return 0
	}
	animLen := fa.animLength()
	total := fa.colorFadeTime(animLen)
	if animLen > total {
		total = animLen
	}
	return total
}

func (fa *Fade) init(dest *Fade, isFadeIn bool) int32 {
	if fa == nil || dest == nil {
		return 0
	}
	animLen := fa.animLength()
	overlayTime := fa.colorFadeTime(animLen)
	totalTime := overlayTime
	if animLen > totalTime {
		totalTime = animLen
	}
	if totalTime <= 0 {
		dest.reset()
		return 0
	}
	*dest = *fa
	dest.time = overlayTime
	dest.totalTime = totalTime
	dest.overlayDelay = 0
	if !isFadeIn && overlayTime > 0 && animLen > overlayTime {
		// Let fadeout anim finish on the same frame as the color fade.
		dest.overlayDelay = animLen - overlayTime
	}
	dest.colEncoded = uint32(dest.col[0]&0xff<<16 | dest.col[1]&0xff<<8 | dest.col[2]&0xff)
	dest.isFadeIn = isFadeIn
	dest.active = true
	dest.timeRemaining = dest.totalTime
	if dest.animData != nil {
		dest.animData.Reset()
		dest.animData.Update(false)
	}
	return totalTime
}

func (fa *Fade) step() {
	if !fa.active || (sys.gameRunning && !sys.tickFrame() && !sys.motif.me.active) {
		return
	}
	if fa.timeRemaining == fa.totalTime && fa.snd[0] != -1 && fa.snd[1] != -1 {
		snd := fa.sndSource
		if snd == nil {
			snd = sys.motif.Snd
		}
		if snd != nil {
			snd.play(fa.snd, 100, 0, 0, 0, 0)
		}
	}

	if fa.animData != nil {
		fa.animData.Update(false)
	}
	fa.timeRemaining--
	if fa.timeRemaining < 0 {
		fa.reset()
	}
}

func (fa *Fade) drawRect(rect [4]int32, color uint32, alpha int32) {
	alpha = int32(Clamp(alpha, int32(0), int32(255)))
	src := alpha>>uint(Btoi(sys.clsnDisplay)) + Btoi(sys.clsnDisplay)*128
	dst := int32(255) - src
	FillRect(rect, color, [2]int32{src, dst}, nil)
}

func (fa *Fade) draw() {
	fa.drawWithOverlay(false)
}

// Like draw, but the fade color covers the whole screen instead of only the fight.
func (fa *Fade) drawFullScreen() {
	fa.drawWithOverlay(true)
}

func (fa *Fade) drawWithOverlay(fullScreen bool) {
	if !fa.active || fa.timeRemaining < 0 || fa.totalTime <= 0 {
		return
	}
	if fa.animData != nil && fa.animData.anim != nil {
		fa.animData.Draw(fa.animData.layerno)
	}
	if fa.time <= 0 {
		return
	}
	elapsed := fa.totalTime - fa.timeRemaining - fa.overlayDelay
	if elapsed < 0 || elapsed > fa.time {
		return
	}
	alpha := int32(math.Floor(255 * float64(elapsed) / float64(fa.time)))
	if fa.isFadeIn {
		alpha = int32(math.Floor(float64(255) - 255*float64(elapsed-1)/float64(fa.time)))
	}
	draw := func() { fa.drawRect(sys.scrrect, fa.colEncoded, alpha) }
	if fullScreen {
		sys.withFullViewport(sys.motif.Bezel.Fade, draw)
	} else {
		draw()
	}
}

func (fa *Fade) isFading() bool {
	return fa != nil && fa.isActive() && fa.timeRemaining > 0
}

func (fa *Fade) isActive() bool {
	return fa != nil && fa.active && fa.timeRemaining >= 0 && fa.totalTime > 0
}

// Policies for starting a new fade when a fade-in might be active.
//   - Continue  : start now, preserving the current visual darkness.
//   - Replace   : start now from full length, cancelling any fade-in immediately.
//   - Wait      : start after the current fade-in completes (no overlap, full length).
//   - Stop      : interrupt both current fade-in and skip fade-out.
type FadeStartPolicy int

const (
	FadeReplace FadeStartPolicy = iota
	FadeContinue
	FadeWait
	FadeStop
)

// Starts an outgoing fade using the given policy.
// - overrideBlack: treat caller as a user interruption and force immediate cut for FadeStop.
// - policy: controls how an in-progress fade-in is handled.
func startFadeOut(tmpl *Fade, dest *Fade, overrideBlack bool, policy FadeStartPolicy) {
	startFadeOutFrom(tmpl, dest, sys.motif.fadeIn, overrideBlack, policy)
}

func startFadeOutFrom(tmpl, dest, fi *Fade, overrideBlack bool, policy FadeStartPolicy) {
	if tmpl == nil || dest == nil {
		return
	}

	// Never mutate the template fade (important for rollback and for re-use across screens).
	use := tmpl
	var tmp Fade
	// On user interruption, force black/no-anim fade request.
	if overrideBlack {
		tmp = *tmpl
		tmp.col = [3]int32{0, 0, 0}
		tmp.animData = nil
		use = &tmp
	}

	// FadeStop semantics:
	// If this is an explicit user interruption OR a fade-in is active, cut immediately.
	if policy == FadeStop && (overrideBlack || (fi != nil && fi.isFading())) {
		if fi != nil {
			fi.reset()
		}
		if dest != nil {
			dest.reset()
			dest.timeRemaining = 0
		}
		return
	}

	// Helper to (re)start a full-length fade-out.
	startFresh := func() {
		use.init(dest, false)
	}

	// If no fade-in is active, all policies behave the same here: start now.
	if fi == nil || !fi.isFading() {
		startFresh()
		return
	}

	switch policy {
	case FadeReplace:
		fi.reset()
		startFresh()
	case FadeWait:
		// Defer: caller should call again after fade-in completes.
	case FadeContinue, FadeStop:
		startFresh()
		// Match current darkness, then cancel fade-in.
		trfi := fi.timeRemaining
		if trfi < 0 {
			trfi = 0
		}
		if dest.isFading() && fi.time > 0 && dest.time > 0 {
			dest.timeRemaining = dest.time - (dest.time*trfi)/fi.time
			if dest.timeRemaining < 0 {
				dest.timeRemaining = 0
			}
			if dest.timeRemaining > dest.time {
				dest.timeRemaining = dest.time
			}
		}
		fi.reset()
	}
}

type rectPulse struct {
	mid, amp    float32
	phase, step float32
}

type Rect struct {
	window      [4]int32
	col         uint32
	trans       TransType
	alpha       [2]int32
	time        int32
	layerno     int16
	localScale  float32
	offsetX     float32
	borderWidth [4]int32
	borderCol   uint32
	borderAlpha [2]int32
	pulse       rectPulse
	borderPulse rectPulse
	//palfx          *PalFX
	windowDefault bool // The clip follows sys.scrrect if no window was authored.
	// initial, unscaled values
	windowInit [4]float32
}

func NewRect() *Rect {
	return &Rect{window: sys.scrrect, windowDefault: true, trans: TT_default, alpha: [2]int32{255, 0}, localScale: 1}
}

func packAlpha(src, dst int32) [2]int32 {
	return [2]int32{Clamp(src, 0, 255), Clamp(dst, 0, 255)}
}

func (p *rectPulse) set(mid, amp, period int32) {
	p.mid = float32(Clamp(mid, 0, 255))
	p.amp = float32(Clamp(amp, 0, 255))
	p.step = 0
	if period > 0 && p.amp > 0 {
		p.step = float32(2 * math.Pi / float64(period))
	}
}

func (p *rectPulse) update(alpha *[2]int32) {
	if p.step == 0 {
		return
	}
	p.phase += p.step
	v := p.mid + p.amp*float32(math.Sin(float64(p.phase)))
	src := Clamp(int32(math.Round(float64(v))), 0, 255)
	*alpha = [2]int32{src, 255 - src}
}

func (r *Rect) Draw(ln int16) {
	if r == nil || r.layerno != ln {
		return
	}
	draw := func() {
		window := r.drawWindow()
		if r.borderWidth != [4]int32{} {
			window = r.drawBorder(window)
			if window[2] <= 0 || window[3] <= 0 {
				return
			}
		}
		alpha := r.alpha
		// None is opaque, as in transBlend. Pulse would otherwise override it.
		if r.trans == TT_none {
			alpha = [2]int32{255, 0}
		}
		FillRectTrans(window, r.col, r.trans, alpha, nil)
	}
	if r.windowDefault && sys.drawMotif {
		// Menu overlays without a window (e.g. pause-menu darkening) cover the whole screen.
		sys.withFullViewport(true, draw)
	} else {
		draw()
	}
}

// Draw the border in screen pixels and return the remaining fill area.
func (r *Rect) drawBorder(window [4]int32) [4]int32 {
	x, y, w, h := window[0], window[1], window[2], window[3]
	if w <= 0 || h <= 0 {
		return window
	}
	pixels := func(width int32, scale float32, limit int32) int32 {
		if width <= 0 || limit <= 0 {
			return 0
		}
		size := math.Round(float64(float32(width) / r.localScale * scale))
		return int32(Clamp(size, 1, float64(limit)))
	}
	left := pixels(r.borderWidth[0], sys.widthScale, w)
	top := pixels(r.borderWidth[1], sys.heightScale, h)
	right := pixels(r.borderWidth[2], sys.widthScale, w-left)
	bottom := pixels(r.borderWidth[3], sys.heightScale, h-top)

	// The horizontal strips own the corners so alpha is applied only once.
	if top > 0 {
		FillRect([4]int32{x, y, w, top}, r.borderCol, r.borderAlpha, nil)
	}
	if bottom > 0 {
		FillRect([4]int32{x, y + h - bottom, w, bottom}, r.borderCol, r.borderAlpha, nil)
	}
	y += top
	h -= top + bottom
	if left > 0 && h > 0 {
		FillRect([4]int32{x, y, left, h}, r.borderCol, r.borderAlpha, nil)
	}
	if right > 0 && h > 0 {
		FillRect([4]int32{x + w - right, y, right, h}, r.borderCol, r.borderAlpha, nil)
	}
	return [4]int32{x + left, y, w - left - right, h}
}

func (r *Rect) Reset() {
	r.SetWindow(r.windowInit)
}

func rectColor(col [3]int32) uint32 {
	return uint32(col[2]&0xff | col[1]&0xff<<8 | col[0]&0xff<<16)
}

func (r *Rect) SetColor(col [3]int32) {
	r.col = rectColor(col)
}

func (r *Rect) SetBorder(width [4]int32, col [3]int32, alpha [2]int32) {
	r.borderWidth = width
	r.borderCol = rectColor(col)
	r.borderAlpha = packAlpha(alpha[0], alpha[1])
}

func (r *Rect) SetAlpha(alpha [2]int32) {
	r.alpha = packAlpha(alpha[0], alpha[1])
	r.pulse.step = 0
}

// Sets the blending type. Alpha keeps supplying the factors, because
// rectangles have no factors of their own.
func (r *Rect) SetTrans(tt TransType) {
	r.trans = tt
}

func (r *Rect) SetAlphaPulse(sMid, sAmp, sPeriod int32) {
	r.pulse.set(sMid, sAmp, sPeriod)
}

func (r *Rect) SetLocalcoord(lx, ly float32) {
	if lx <= 0 || ly <= 0 {
		return
	}
	v := lx
	if lx*3 > ly*4 {
		v = ly * 4 / 3
	}
	r.localScale = float32(v / 320)
	r.offsetX = localcoordOffsetX(float64(lx), float64(v))
}

func (r *Rect) SetWindow(window [4]float32) {
	if window == [4]float32{0, 0, 0, 0} {
		return
	}
	r.windowInit = window
	r.windowDefault = false
	r.window = r.drawWindow()
}

func (r *Rect) drawWindow() [4]int32 {
	if r.windowDefault {
		return sys.scrrect
	}
	if r.windowInit == [4]float32{0, 0, 0, 0} {
		return r.window
	}
	// Pixel bounds depend on the aspect state selected for this draw pass.
	window := r.windowInit
	x := window[0]/r.localScale + r.offsetX
	y := window[1] / r.localScale
	w := (window[2] - window[0]) / r.localScale
	h := (window[3] - window[1]) / r.localScale
	return screenRect(x+(sys.gameWidth-320)/2, y+sys.gameHeight-240, w, h)
}

func (r *Rect) Update() {
	if r != nil {
		r.pulse.update(&r.alpha)
		r.borderPulse.update(&r.borderAlpha)
		//if r.palfx != nil {
		//	r.palfx.step()
		//}
	}
}

//func (r *Rect) SetPalFx(p *PalFX) {
//	r.palfx = p
//	if r.palfx != nil && r.palfx.time == 0 {
//		r.palfx.time = -1
//	}
//}
