package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// AnimFrame holds frame data, used in animation tables.
type AnimFrame struct {
	Time      int32
	Group     int32
	Number    int32
	Xoffset   int32
	Yoffset   int32
	TransType TransType
	SrcAlpha  byte
	DstAlpha  byte
	Hscale    int8
	Vscale    int8
	Xscale    float32
	Yscale    float32
	Angle     float32
	Clsn1     [][4]float32
	Clsn2     [][4]float32
}

func newAnimFrame() *AnimFrame {
	return &AnimFrame{
		Time:      -1,
		Group:     -1,
		TransType: TT_none,
		SrcAlpha:  255,
		DstAlpha:  0,
		Hscale:    1, // These two are technically flags but are coded like scale for simplicity
		Vscale:    1,
		Xscale:    1,
		Yscale:    1,
		Angle:     0,
	}
}

func ReadAnimFrame(line string) (*AnimFrame, error) {
	// Valid lines must start with a number or '-'
	if len(line) == 0 || (line[0] < '0' || '9' < line[0]) && line[0] != '-' {
		return nil, nil
	}

	// Split by commas then trim spaces
	raw := strings.SplitN(line, ",", 10)
	ary := make([]string, len(raw))
	for i, s := range raw {
		ary[i] = strings.TrimSpace(s)
	}

	if len(ary) < 5 {
		return nil, Error("Invalid animation element definition")
	}

	var err error

	// Read required parameters
	af := newAnimFrame()
	af.Group = int32(Atoi(ary[0]))
	af.Number = int32(Atoi(ary[1]))
	af.Xoffset = int32(Atoi(ary[2]))
	af.Yoffset = int32(Atoi(ary[3]))
	af.Time = Atoi(ary[4])

	// Read H and V flags
	if len(ary) >= 6 && ary[5] != "" {
		for _, ch := range ary[5] {
			switch ch {
			case 'H', 'h':
				af.Hscale = -1
				af.Xoffset *= -1
			case 'V', 'v':
				af.Vscale = -1
				af.Yoffset *= -1
			default:
				err = Error(fmt.Sprintf("Invalid animation element flip flag: %c", ch))
			}
		}
	}

	// Read alpha
	if len(ary) >= 7 && ary[6] != "" {
		// Helper to read source and destination
		parseAlphaNumbers := func(a string, start int, defSrc, defDst byte) (src, dst byte) {
			src, dst = defSrc, defDst
			i, alp := start, 0
			// Parse source alpha
			for ; i < len(a) && a[i] >= '0' && a[i] <= '9'; i++ {
				alp = alp*10 + int(a[i]-'0')
			}
			alp &= 0x3fff // Kind of redundant with the next step, but harmless
			if alp > 255 {
				alp = 255
			}
			src = byte(alp)
			// Parse destination alpha
			if i < len(a) && a[i] == 'd' {
				i++
				if i < len(a) && a[i] >= '0' && a[i] <= '9' {
					alp = 0
					for ; i < len(a) && a[i] >= '0' && a[i] <= '9'; i++ {
						alp = alp*10 + int(a[i]-'0')
					}
					alp &= 0x3fff
					if alp > 255 {
						alp = 255
					}
					dst = byte(alp)
				}
			}
			return
		}

		// Helper for the repetitive error
		transErr := func(s string) {
			err = Error(fmt.Sprintf("Invalid animation element transparency: %v", s))
		}

		ia := strings.IndexAny(ary[6], "ASas")
		if ia >= 0 {
			ary[6] = ary[6][ia:]
		}
		a := strings.ToLower(ary[6])
		switch {
		case a == "a1":
			af.TransType = TT_add
			af.SrcAlpha = 255
			af.DstAlpha = 128

		case len(a) >= 3 && a[:3] == "sas": // SubAdd with alpha
			af.TransType = TT_subadd
			af.SrcAlpha, af.DstAlpha = parseAlphaNumbers(a, 3, 255, 255)

		case len(a) >= 2 && a[:2] == "sa": // Plain SubAdd
			af.TransType = TT_subadd
			af.SrcAlpha = 255
			af.DstAlpha = 255
			if len(a) > 2 {
				transErr(a)
			}

		case len(a) >= 2 && a[:2] == "as": // Add with alpha
			af.TransType = TT_add
			af.SrcAlpha, af.DstAlpha = parseAlphaNumbers(a, 2, 255, 0) // Mugen defaults to 0 here

		case len(a) >= 2 && a[:2] == "ss": // Sub with alpha
			af.TransType = TT_sub
			af.SrcAlpha, af.DstAlpha = parseAlphaNumbers(a, 2, 255, 255) // This is new so we can default properly

		case len(a) >= 1 && a[0] == 'a': // Plain Add
			af.TransType = TT_add
			af.SrcAlpha = 255
			af.DstAlpha = 255
			// The first letter is enough in Mugen, but we will warn to encourage proper syntax
			// https://github.com/ikemen-engine/Ikemen-GO/issues/3717
			if len(a) > 1 {
				transErr(a)
			}

		case len(a) >= 1 && a[0] == 's': // Plain Sub
			af.TransType = TT_sub
			af.SrcAlpha = 255
			af.DstAlpha = 255
			if len(a) > 1 {
				transErr(a)
			}

		default:
			transErr(a)
		}
	}

	// Read X scale
	// In Mugen 1.1 a blank parameter means 0
	// In Ikemen it means no change, like the other optional parameters
	if len(ary) >= 8 && ary[7] != "" {
		if IsNumeric(ary[7]) {
			af.Xscale = float32(Atof(ary[7]))
		} else {
			err = Error(fmt.Sprintf("Invalid animation element x-scale: %v", ary[7]))
		}
	}

	// Read Y scale
	if len(ary) >= 9 && ary[8] != "" {
		if IsNumeric(ary[8]) {
			af.Yscale = float32(Atof(ary[8]))
		} else {
			err = Error(fmt.Sprintf("Invalid animation element y-scale: %v", ary[8]))
		}
	}

	// Read angle
	if len(ary) >= 10 && ary[9] != "" {
		if IsNumeric(ary[9]) {
			af.Angle = float32(Atof(ary[9]))
		} else {
			err = Error(fmt.Sprintf("Invalid animation element angle: %v", ary[9]))
		}
	}

	return af, err
}

type Animation struct {
	sff                        *Sff
	palettedata                *PaletteList
	spr                        *Sprite
	frames                     []AnimFrame
	tile                       Tiling
	loopstart                  int32
	interpolate_offset         []int32
	interpolate_scale          []int32
	interpolate_angle          []int32
	interpolate_blend          []int32
	curtime                    int32
	curelem                    int32
	curelemtime                int32
	lastActionFrame            int32
	drawidx                    int32
	totaltime                  int32
	looptime                   int32
	prelooptime                int32
	mask                       int16
	transType                  TransType
	srcAlpha                   int16
	dstAlpha                   int16
	newframe                   bool
	loopend                    bool
	interpolate_offset_x       float32
	interpolate_offset_y       float32
	scale_x                    float32
	scale_y                    float32
	rot                        Rotation
	curtrans                   TransType
	interpolate_blend_srcalpha float32
	interpolate_blend_dstalpha float32
	remap                      RemapPreset
	start_scale                [2]float32
	isParallax                 bool
	parallaxRot                bool
	isVideo                    bool // Because videos are rendered through Animation.Draw()
	phantomPixel               bool
	copyAction                 int32
	warnMissing                bool
	loopcount                  int32
	filename                   string
	actionNumber               int32
	param                      string // motif parameter name, shown in warnings
}

func newAnimation(sff *Sff, pal *PaletteList) *Animation {
	return &Animation{
		sff:                        sff,
		palettedata:                pal,
		mask:                       -1,
		transType:                  TT_default,
		srcAlpha:                   255,
		dstAlpha:                   0,
		curtrans:                   TT_none,
		interpolate_blend_srcalpha: 255,
		interpolate_blend_dstalpha: 0,
		newframe:                   true,
		remap:                      make(RemapPreset),
		start_scale:                [...]float32{1, 1},
		lastActionFrame:            -1,
		copyAction:                 -1,
		warnMissing:                true,
	}
}

type AnimCompiler struct {
	sff       *Sff
	pal       *PaletteList
	at        AnimationTable
	seen      map[int32]bool // Actions found in the file being compiled, for duplicate checks
	lines     []string
	i         int // Line index
	filename  string
	mainFile  string // First file compiled, in case common animations are used
	animNo    int32
	log       bool
	finalized bool
}

func newAnimCompiler(sff *Sff, pal *PaletteList, log bool) *AnimCompiler {
	return &AnimCompiler{
		sff:  sff,
		pal:  pal,
		at:   NewAnimationTable(),
		seen: make(map[int32]bool),
		log:  log,
	}
}

func (ac *AnimCompiler) warnf(format string, args ...interface{}) {
	if !ac.log {
		return
	}
	LogMessage("WARNING: %v, action %v: %v", ac.filename, ac.animNo, fmt.Sprintf(format, args...))
}

func (ac *AnimCompiler) errorf(line int, format string, args ...interface{}) error {
	return Error(fmt.Sprintf("%v, action %v, line %v: %v",
		ac.filename, ac.animNo, line, fmt.Sprintf(format, args...)))
}

// Parses every action in one source
func (ac *AnimCompiler) compileText(filename, text string) {
	// The resolved table shares its map with the caller, so compiling again would mutate it
	if ac.finalized {
		LogMessage("WARNING: %v compiled after the table was resolved (ignored)", filename)
		return
	}
	ac.filename = filename
	if ac.mainFile == "" {
		ac.mainFile = filename
	}
	ac.seen = make(map[int32]bool)
	ac.lines, ac.i = SplitAndTrim(text, "\n"), 0
	for ac.compileAction() != nil {
	}
}

// Finalizes the table, resolving Copy Action across every compiled file
// The compiler is spent afterwards and must not compile anything else
func (ac *AnimCompiler) finalize() AnimationTable {
	ac.at.resolveCopyAction()
	ac.at.filename = ac.mainFile
	ac.finalized = true
	return ac.at
}

func (ac *AnimCompiler) readAnimation() (*Animation, error) {
	a := newAnimation(ac.sff, ac.pal)
	a.filename = ac.filename
	a.actionNumber = ac.animNo

	a.mask = 0
	ols := int32(0)
	var err error
	var clsn1, clsn1d, clsn2, clsn2d [][4]float32
	def1, def2 := true, true

	for ; ac.i < len(ac.lines); ac.i++ {
		if len(ac.lines[ac.i]) > 0 && ac.lines[ac.i][0] == '[' {
			break
		}
		line := strings.ToLower(strings.TrimSpace(
			strings.SplitN(ac.lines[ac.i], ";", 2)[0]))

		// Copy Action
		if len(line) >= 12 && line[:12] == "copy action " { // Trailing space here
			numStr := strings.TrimSpace(line[12:])
			id, err := strconv.ParseInt(numStr, 10, 32)
			if err != nil || numStr == "" {
				// Mark for deletion if number is invalid
				a.copyAction = -1
			} else {
				a.copyAction = int32(id)
			}
			return a, nil
		}

		var af *AnimFrame
		af, lerr := ReadAnimFrame(line)

		// Use a local error to prevent overwriting the outer one with nil.
		// Tag with file/action/line so callers don't have to.
		if lerr != nil {
			err = ac.errorf(ac.i+1, "%v", lerr.Error())
		}

		switch {
		case af != nil:
			ols = a.loopstart
			if def1 {
				clsn1 = clsn1d
			}
			if def2 {
				clsn2 = clsn2d
			}
			af.Clsn1 = clsn1
			af.Clsn2 = clsn2

			a.frames = append(a.frames, *af)
			def1, def2 = true, true
		case len(line) >= 9 && line[:9] == "loopstart":
			a.loopstart = int32(len(a.frames))
		case len(line) >= 18 && line[:18] == "interpolate offset":
			a.interpolate_offset = append(a.interpolate_offset, int32(len(a.frames)))
		case len(line) >= 17 && line[:17] == "interpolate scale":
			a.interpolate_scale = append(a.interpolate_scale, int32(len(a.frames)))
		case len(line) >= 17 && line[:17] == "interpolate angle":
			a.interpolate_angle = append(a.interpolate_angle, int32(len(a.frames)))
		case len(line) >= 17 && line[:17] == "interpolate blend":
			a.interpolate_blend = append(a.interpolate_blend, int32(len(a.frames)))
		case len(line) >= 5 && line[:4] == "clsn":
			// Read Clsn boxes
			ii := strings.Index(line, ":")
			if ii < 0 {
				break
			}
			size := Atoi(line[ii+1:]) // Number of expected boxes
			if size < 0 {
				break
			}
			clsnType := line[4]
			isDefault := len(line) >= 12 && line[5:12] == "default"
			switch clsnType {
			case '1':
				clsn1, lerr = ac.readClsn(clsnType, size)
				if lerr != nil {
					err = lerr
				}
				if isDefault {
					clsn1d = clsn1
				}
				def1 = false
			case '2':
				clsn2, lerr = ac.readClsn(clsnType, size)
				if lerr != nil {
					err = lerr
				}
				if isDefault {
					clsn2d = clsn2
				}
				def2 = false
			}
		}
	}

	if int(a.loopstart) >= len(a.frames) {
		a.loopstart = ols
	}
	if len(a.frames) == 0 {
	} else if a.frames[len(a.frames)-1].Time == -1 {
		a.totaltime = -1
	} else {
		tmp := int32(0)
		for i, f := range a.frames {
			if f.Time == -1 {
				a.totaltime = 0
				a.looptime = -tmp
				a.prelooptime = 0
			}
			a.totaltime += f.Time
			if i < int(a.loopstart) {
				a.prelooptime += f.Time
				tmp += f.Time
			} else {
				a.looptime += f.Time
			}
		}
		if a.totaltime == -1 {
			a.prelooptime = 0
		}
	}
	return a, err
}

func (ac *AnimCompiler) readClsn(clsnType byte, size int32) ([][4]float32, error) {
	clsn := make([][4]float32, size)
	if size == 0 {
		return clsn, nil
	}
	filled := make([]bool, size)

	// 1-based line number of the "Clsn1:" / "Clsn2:" header
	lineNo := ac.i + 1

	// Move past the "Clsn:" line to the first rectangle line
	ac.i++

	// Read exactly 'size' number rectangle lines
	count := int32(0)
	for count < size && ac.i < len(ac.lines) {
		rline := strings.ToLower(strings.TrimSpace(
			strings.SplitN(ac.lines[ac.i], ";", 2)[0]))
		if len(rline) == 0 {
			ac.i++
			continue // Skip blank lines
		}
		// Stop if we encounter a line that doesn't start with "clsn"
		if len(rline) < 4 || rline[:4] != "clsn" {
			break
		}
		// Find the coordinate assignment
		eqIdx := strings.Index(rline, "=")
		if eqIdx < 0 {
			break
		}
		// Optional [n] between the type and "="
		boxIdx := int32(-1)
		if brStart := strings.Index(rline, "["); brStart >= 0 && brStart < eqIdx {
			if brEnd := strings.Index(rline[brStart:], "]"); brEnd > 0 {
				idxStr := strings.TrimSpace(rline[brStart+1 : brStart+brEnd])
				valid := idxStr != ""
				for k := 0; valid && k < len(idxStr); k++ {
					if idxStr[k] < '0' || idxStr[k] > '9' {
						valid = false
					}
				}
				if valid {
					boxIdx = int32(Atoi(idxStr))
				}
			}
		}
		// If the index couldn't be honored (absent, out-of-range, or repeated),
		// fall back to the first free slot so the box isn't silently lost.
		if boxIdx < 0 || boxIdx >= size || filled[boxIdx] {
			requested := boxIdx
			boxIdx = -1
			for k := int32(0); k < size; k++ {
				if !filled[k] {
					boxIdx = k
					break
				}
			}
			if boxIdx < 0 {
				// Impossible to reach, but kept as a safety net
				ac.warnf("line %v: Clsn%v no free slot (size %v); box dropped",
					lineNo, string(clsnType), size)
				ac.i++
				continue
			}
			if requested >= 0 {
				ac.warnf("line %v: Clsn%v[%v] index is duplicate or out of range; placed in slot [%v]",
					lineNo, string(clsnType), requested, boxIdx)
			}
		}
		// Extract the coordinates after "="
		ary := strings.Split(rline[eqIdx+1:], ",")
		if len(ary) < 4 {
			break
		}
		clsn[boxIdx] = NormalizeRect([4]float32{
			float32(Atoi(ary[0])),
			float32(Atoi(ary[1])),
			float32(Atoi(ary[2])),
			float32(Atoi(ary[3])),
		})
		filled[boxIdx] = true
		count++
		ac.i++
	}

	// Back up one step to avoid skipping the line after the last rectangle
	ac.i--

	// Warn if size doesn't match found boxes
	// Mugen crashes here
	if count != size {
		return clsn, ac.errorf(lineNo, "Clsn%v: declared %v boxes but only %v found",
			string(clsnType), size, count)
	}

	return clsn, nil
}

func (ac *AnimCompiler) readAction() (no int32, a *Animation, err error) {
	var name, subname string
	for ; ac.i < len(ac.lines); ac.i++ {
		name, subname = SectionName(ac.lines[ac.i])
		if len(name) > 0 {
			break
		}
	}
	no, ok := actionHeaderNumber(name, subname)
	if !ok {
		return
	}
	ac.i++

	ac.animNo = no
	a, err = ac.readAnimation()

	return
}

func actionHeaderNumber(name, subname string) (int32, bool) {
	keyword, number, ok := strings.Cut(subname, " ")
	if name != "begin " || !ok || !strings.EqualFold(keyword, "action") {
		return 0, false
	}
	return Atoi(number), true
}

func (a *Animation) Reset() {
	a.curelem, a.drawidx = 0, 0
	a.curelemtime, a.curtime = 0, 0
	a.newframe = true
	a.loopend = false
	a.loopcount = 0
	a.spr = nil
}

func (a *Animation) isBlank() bool {
	return a.scale_x == 0 || a.scale_y == 0 || a.spr == nil || a.spr.isBlank()
}

func (a *Animation) isCommonFX() bool {
	for _, fx := range sys.ffx {
		if fx.sff == a.sff { // TODO: This may be a problem in the very unlikely scenario that the same SFF is used in a char and in common FX
			return true
		}
	}
	return false
}

func (a *Animation) AnimTime() int32 {
	return a.curtime - a.totaltime
}

func (a *Animation) AnimElemTime(elem int32) int32 {
	if int(elem) > len(a.frames) {
		t := a.AnimTime()
		if t > 0 {
			t = 0
		}
		return t
	}
	e, t := Max(0, elem)-1, a.curtime
	for i := int32(0); i < e; i++ {
		t -= Max(0, a.frames[i].Time)
	}
	return t
}

func (a *Animation) AnimElemNo(time int32) int32 {
	if len(a.frames) > 0 {
		i, oldt := a.curelem, int32(0)
		if time <= 0 {
			time += a.curelemtime
			loop := false
			for {
				if time >= 0 {
					return i + 1
				}
				i--
				if i < 0 || a.curelem >= a.loopstart && i < a.loopstart {
					if time == oldt {
						break
					}
					oldt = time
					loop = true
					i = int32(len(a.frames)) - 1
				}
				time += Max(0, a.frames[i].Time)
				if loop && i == int32(len(a.frames))-1 && a.frames[i].Time == -1 {
					return i + 1
				}
			}
		} else {
			time += a.curelemtime
			for {
				time -= Max(0, a.frames[i].Time)
				if time < 0 || i == int32(len(a.frames))-1 && a.frames[i].Time == -1 {
					return i + 1
				}
				i++
				if i >= int32(len(a.frames)) {
					if time == oldt {
						break
					}
					oldt = time
					i = a.loopstart
				}
			}
		}
	}
	return int32(len(a.frames))
}

func (a *Animation) GetLength() int32 {
	if a == nil || len(a.frames) == 0 {
		return 0
	}
	var length int32
	for _, f := range a.frames {
		var t int32
		switch {
		case f.Time == -1: // Special case: infinite frame, count as 1 tick
			t = 1
		case f.Time > 0: // Normal positive duration
			t = f.Time
		default: // Time <= 0 (except -1) doesn't contribute
			t = 0
		}
		length += t
	}
	return length
}

func (a *Animation) curFrame() *AnimFrame {
	return &a.frames[a.curelem]
}

func (a *Animation) CurrentFrame() *AnimFrame {
	if len(a.frames) == 0 {
		return nil
	}
	return a.curFrame()
}

func (a *Animation) drawFrame() *AnimFrame {
	if len(a.frames) == 0 {
		return nil
	}
	return &a.frames[a.drawidx]
}

func (a *Animation) SetAnimElem(elem, elemtime int32) {
	a.curelem = Max(0, elem-1)
	// If trying to set an element higher than the last one in the animation
	if int(a.curelem) >= len(a.frames) {
		//if a.totaltime == -1 {
		//	a.current = int32(len(a.frames)) - 1
		//} else if int32(len(a.frames))-a.loopstart > 0 { // Prevent division by zero crash
		//	a.current = a.loopstart +
		//		(a.current-a.loopstart)%(int32(len(a.frames))-a.loopstart)
		//}
		// Mugen merely sets the element to 1
		a.curelem = 0
	}
	a.drawidx = a.curelem

	// Shortcut the most common elemtime
	// Out of range elemtime is also set to 0, as with elem
	if elemtime != 0 {
		frametime := a.frames[a.curelem].Time
		if elemtime < 0 || (frametime != -1 && elemtime >= frametime) {
			elemtime = 0
		}
	}
	a.curelemtime = elemtime

	a.newframe = true
	a.loopend = false
	a.loopcount = 0
	a.UpdateSprite()

	a.curtime = 0 // Used within AnimElemTime, so must be set to 0 first
	a.curtime = -a.AnimElemTime(a.curelem+1) + a.curelemtime
}

func (a *Animation) animSeek(elem int32) {
	if elem < 0 {
		elem = 0
	}
	foo := true
	for {
		a.curelem = elem
		for int(a.curelem) < len(a.frames) && a.curFrame().Time <= 0 {
			if int(a.curelem) == len(a.frames)-1 && a.curFrame().Time == -1 {
				break
			}
			a.curelem++
		}
		if int(a.curelem) < len(a.frames) {
			break
		}
		foo = !foo
		if foo {
			a.curelem = int32(len(a.frames) - 1)
			break
		}
	}
	if a.curelem < 0 {
		a.curelem = 0
	} else if int(a.curelem) >= len(a.frames) {
		a.curelem = int32(len(a.frames) - 1)
	}
}

func (a *Animation) UpdateSprite() {
	if len(a.frames) == 0 {
		return
	}

	// Handle frame timing and looping
	if a.totaltime > 0 {
		// Change into the loop start frame when animation ends
		if a.curtime >= a.totaltime {
			a.curelemtime, a.newframe, a.curelem = 0, true, a.loopstart
		}

		a.animSeek(a.curelem)

		// Handle negative prelooptime
		if a.prelooptime < 0 && a.curtime >= a.totaltime+a.prelooptime &&
			a.curtime >= a.totaltime-a.looptime &&
			(a.curtime == a.totaltime+a.prelooptime ||
				a.curtime == a.totaltime-a.looptime) {
			a.curelemtime = 0
			a.newframe = true
			a.curelem = 0
		}
	}

	// Change to a new sprite if necessary
	if a.newframe && a.sff != nil && a.frames[a.curelem].Time != 0 {
		group, number := a.curFrame().Group, a.curFrame().Number
		if mg, ok := a.remap[group]; ok {
			if mn, ok := mg[number]; ok {
				group, number = mn[0], mn[1]
			}
		}
		//Mugen only nulls out -1, other negatives wrap around
		if group != -1 && number != -1 {
			a.spr = a.sff.GetSprite(uint16(group), uint16(number))
			if a.spr == nil {
				if a.warnMissing {
					// Log missing sprites
					// We will save the history in the SFF itself so that each sprite is only mentioned once
					key := [2]uint16{uint16(group), uint16(number)}
					if a.sff.debugMissing == nil {
						a.sff.debugMissing = make(map[[2]uint16]bool)
					}
					if !a.sff.debugMissing[key] {
						if a.param != "" && a.sff.filename != "" {
							LogMessage("WARNING: %v: missing sprite %v,%v in %v", a.param, group, number, a.sff.filename)
						} else if a.param != "" {
							LogMessage("WARNING: %v: missing sprite %v,%v", a.param, group, number)
						} else {
							LogMessage("WARNING: %v, action %v: missing sprite %v,%v", a.filename, a.actionNumber, group, number)
						}
						a.sff.debugMissing[key] = true
					}
				}
			}
		} else {
			a.spr = nil
		}
	}
	a.newframe, a.drawidx = false, a.curelem

	a.curtrans = a.frames[a.drawidx].TransType
	a.scale_x = a.frames[a.drawidx].Xscale
	a.scale_y = a.frames[a.drawidx].Yscale
	a.rot.angle = a.frames[a.drawidx].Angle

	a.UpdateInterpolation()

	// Apply scale correction only after interpolation runs
	a.scale_x *= a.start_scale[0]
	a.scale_y *= a.start_scale[1]
}

func (a *Animation) UpdateInterpolation() {
	// Reset values
	a.interpolate_offset_x = 0
	a.interpolate_offset_y = 0
	a.interpolate_blend_srcalpha = float32(a.frames[a.drawidx].SrcAlpha)
	a.interpolate_blend_dstalpha = float32(a.frames[a.drawidx].DstAlpha)

	// Determine which frame to interpolate into
	nextDrawidx := a.drawidx + 1
	if int(a.drawidx) >= len(a.frames)-1 {
		nextDrawidx = a.loopstart
	}

	// Determine current interpolation progress
	var progress float32
	if a.frames[a.drawidx].Time > 0 {
		progress = float32(a.curelemtime) / float32(a.curFrame().Time)
	}

	// Invalid progress
	if progress <= 0 {
		return
	}

	// Offset
	for _, i := range a.interpolate_offset {
		if nextDrawidx != i {
			continue
		}
		a.interpolate_offset_x = float32(a.frames[nextDrawidx].Xoffset-a.frames[a.drawidx].Xoffset) * progress
		a.interpolate_offset_y = float32(a.frames[nextDrawidx].Yoffset-a.frames[a.drawidx].Yoffset) * progress
		break
	}

	// Scale
	for _, i := range a.interpolate_scale {
		if nextDrawidx != i {
			continue
		}
		a.scale_x += (a.frames[nextDrawidx].Xscale - a.frames[a.drawidx].Xscale) * progress
		a.scale_y += (a.frames[nextDrawidx].Yscale - a.frames[a.drawidx].Yscale) * progress
		break
	}

	// Angle
	for _, i := range a.interpolate_angle {
		if nextDrawidx != i {
			continue
		}
		a.rot.angle += (a.frames[nextDrawidx].Angle - a.frames[a.drawidx].Angle) * progress
		break
	}

	// Blend
	for _, i := range a.interpolate_blend {
		if nextDrawidx != i {
			continue
		}
		// We only interpolate blend if blending actually exists
		if a.curtrans != TransNone {
			a.interpolate_blend_srcalpha += (float32(a.frames[nextDrawidx].SrcAlpha) - a.interpolate_blend_srcalpha) * progress
			a.interpolate_blend_dstalpha += (float32(a.frames[nextDrawidx].DstAlpha) - a.interpolate_blend_dstalpha) * progress
		}
		break
	}
}

func (a *Animation) Action() {
	// Ignore invalid animation instead of crashing engine
	if a == nil || a.frames == nil {
		return
	}
	if len(a.frames) == 0 {
		a.loopend = true
		return
	}
	a.UpdateSprite()
	next := func() {
		if a.totaltime != -1 || int(a.curelem) < len(a.frames)-1 {
			a.curelemtime = 0
			a.newframe = true
			for {
				a.curelem++
				if a.totaltime == -1 && int(a.curelem) == len(a.frames)-1 ||
					int(a.curelem) >= len(a.frames) || a.curFrame().Time > 0 {
					break
				}
			}
		}
	}
	if a.curFrame().Time <= 0 {
		next()
	}
	if int(a.curelem) < len(a.frames) {
		a.curelemtime++
		if a.curelemtime >= a.curFrame().Time {
			next()
			if int(a.curelem) >= len(a.frames) {
				a.curelem = a.loopstart
			}
		}
	} else {
		a.curelem = a.loopstart
	}
	if a.totaltime != -1 && a.curtime >= a.totaltime {
		a.curtime = a.totaltime - a.looptime
		a.loopcount++
	}
	a.curtime++
	if a.totaltime != -1 && a.curtime >= a.totaltime {
		a.loopend = true
	}
}

// Convert animation transparency to RenderParams transparency
func (a *Animation) alphaToBlend() (blendMode TransType, blendAlpha [2]int32) {
	var sa, da int32

	blendMode = a.transType

	if blendMode == TT_default {
		blendMode = a.curtrans
		sa = int32(a.interpolate_blend_srcalpha)
		da = int32(a.interpolate_blend_dstalpha)
	} else {
		sa = int32(a.srcAlpha)
		da = int32(a.dstAlpha)
	}

	// Fallback: Make sure blend mode is not default
	if blendMode == TT_default {
		blendMode = TT_none
		sa = 255
		da = 0
	}

	// Mugen's alpha range is 0-256, but Ikemen's renderer uses a more conventional 0-255
	// Adjust "src + dst = 256" to be the same as if 255
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3125
	if sa+da == 256 {
		da = 255 - sa
	}

	// Apply system brightness
	sa = int32(float32(sa) * sys.brightness)

	// Clamp values just in case
	// Apparently Mugen doesn't clamp here. Or at least not the source
	// But implementing that would require changes all over the code. And no use cases have been found
	sa = Clamp(sa, 0, 255)
	da = Clamp(da, 0, 255)

	blendAlpha = [2]int32{sa, da}

	return
}

func (a *Animation) pal(pfx *PalFX) (p []uint32, plt Texture) {
	if a.palettedata != nil {
		// Apply temporary palette remap if provided
		if pfx != nil && len(pfx.remap) > 0 {
			a.palettedata.SwapPalMap(&pfx.remap)
		}

		// Get palette colors and texture
		p = a.spr.GetPal(a.palettedata)
		plt = a.spr.GetPalTex(a.palettedata)

		// Restore original palette mapping
		if pfx != nil && len(pfx.remap) > 0 {
			a.palettedata.SwapPalMap(&pfx.remap)
		}
	} else {
		if pfx != nil && len(pfx.remap) > 0 {
			a.sff.palList.SwapPalMap(&pfx.remap)
		}

		p = a.spr.GetPal(&a.sff.palList)
		plt = a.spr.GetPalTex(&a.sff.palList)

		if pfx != nil && len(pfx.remap) > 0 {
			a.sff.palList.SwapPalMap(&pfx.remap)
		}
	}

	return
}

func (a *Animation) drawSub1(angle, facing float32) (h, v, agl float32) {
	h, v = 1, 1
	if len(a.frames) > 0 {
		h, v = float32(a.frames[a.drawidx].Hscale), float32(a.frames[a.drawidx].Vscale)
	}
	agl = angle
	h *= a.scale_x
	v *= a.scale_y
	agl += a.rot.angle * facing
	return
}

func (a *Animation) Draw(window *[4]int32, x, y, xcs, ycs, xs, xbs, ys,
	rxadd float32, rot Rotation, rcx float32, rotPivot [2]float32, pfx *PalFX, facing float32,
	airOffsetFix [2]float32, projectionMode int32, fLength float32,
	isReflection bool, shader CustomShaderRenderData) {
	a.draw(a.drawParams(window, x, y, xcs, ycs, xs, xbs, ys, rxadd, rot, rcx,
		rotPivot, pfx, facing, airOffsetFix, projectionMode, fLength, isReflection, shader))
}

// Where the sprite is drawn, shared with mouse hits.
func (a *Animation) drawParams(window *[4]int32, x, y, xcs, ycs, xs, xbs, ys,
	rxadd float32, rot Rotation, rcx float32, rotPivot [2]float32, pfx *PalFX, facing float32,
	airOffsetFix [2]float32, projectionMode int32, fLength float32,
	isReflection bool, shader CustomShaderRenderData) RenderParams {

	// Skip blank animations
	if a == nil || a.isBlank() || a.spr == nil {
		return RenderParams{}
	}

	// Determine animation angle. Invert for reflection
	h, v, angle := a.drawSub1(rot.angle, facing)
	if isReflection && sys.stage.reflection.yscale > 0 {
		angle = -angle
	}
	rot.angle = angle
	xs *= xcs * h
	ys *= ycs * v

	// Compute X and Y AIR animation offsets
	var xoff, yoff float32
	if !a.isVideo {
		xoffBase := float32(a.frames[a.drawidx].Xoffset) + a.interpolate_offset_x
		yoffBase := float32(a.frames[a.drawidx].Yoffset) + a.interpolate_offset_y

		// Phantom pixel adjustment: when frames are explicitly flipped via
		// H or V in the AIR data, substract an extra pixel of offset.
		if a.phantomPixel {
			if a.frames[a.drawidx].Hscale < 0 {
				xoffBase--
			}
			if a.frames[a.drawidx].Vscale < 0 {
				yoffBase--
			}
		}
		xoff = xs * airOffsetFix[0] * xoffBase * a.start_scale[0] * (1 / a.scale_x)
		yoff = ys * airOffsetFix[1] * yoffBase * a.start_scale[1] * (1 / a.scale_y)
	}

	x = xcs*x + xoff
	y = ycs*y + yoff

	var rcy float32
	if rot.IsZero() {
		if xs < 0 {
			x *= -1
			// This was deliberately replicating a Mugen bug, but we don't need that
			// https://github.com/ikemen-engine/Ikemen-GO/issues/1864
			//if old {
			//	x += xs
			//}
		}
		if ys < 0 {
			y *= -1
			//if old {
			//	y += ys
			//}
		}
		if a.tile.xflag == 1 {
			var space float32
			if a.isParallax {
				space = xs * float32(a.tile.xspacing)
				if a.tile.xspacing <= 0 {
					space += xs * float32(a.spr.Size[0])
				}
			} else {
				space = xs / h * float32(a.tile.xspacing)
				if a.tile.xspacing <= 0 {
					space += xs / h * float32(a.spr.Size[0])
					space += float32(a.spr.Size[0])
				}
			}
			if space != 0 {
				x -= float32(int(x/space)) * space
			}
		}
		if a.tile.yflag == 1 {
			space := ys * float32(a.tile.yspacing)
			if a.tile.yspacing <= 0 {
				space += ys * float32(a.spr.Size[1])
			}
			if space != 0 {
				y -= float32(int(y/space)) * space
			}
		}
		rcx = rcx * sys.widthScale
		rcy = 0
		x = -x + Abs(xs)*float32(a.spr.Offset[0])
		y = -y + Abs(ys)*float32(a.spr.Offset[1])
	} else {
		rcx = (x + rcx) * sys.widthScale
		rcy = y * sys.heightScale
		x = Abs(xs) * float32(a.spr.Offset[0])
		y = Abs(ys) * float32(a.spr.Offset[1])
		fLength *= ycs
	}

	// Pivot is in world units, so scale it like the sprite position
	rcOffset := [2]float32{rotPivot[0] * xcs * sys.widthScale, rotPivot[1] * ycs * sys.heightScale}

	rp := RenderParams{
		tex:            a.spr.Tex,
		size:           a.spr.Size,
		x:              x * sys.widthScale,
		y:              y * sys.heightScale,
		tile:           a.tile,
		parallaxRot:    a.parallaxRot,
		xts:            xs * sys.widthScale,
		xbs:            xcs * xbs * h * sys.widthScale,
		ys:             ys * sys.heightScale,
		vs:             1,
		rxadd:          xcs * rxadd * sys.widthScale / sys.heightScale,
		xas:            h,
		yas:            v,
		rot:            rot,
		tint:           0,
		mask:           int32(a.mask),
		pfx:            pfx,
		window:         window,
		rcx:            rcx,
		rcy:            rcy,
		rcOffset:       rcOffset,
		projectionMode: projectionMode,
		fLength:        fLength * sys.heightScale,
		xOffset:        xoff * sys.widthScale,
		yOffset:        yoff * sys.heightScale,
		customShader:   shader,
	}

	return rp
}

func (a *Animation) draw(rp RenderParams) {
	if rp.tex == nil {
		return
	}
	rp.blendMode, rp.blendAlpha = a.alphaToBlend()
	if !a.isVideo {
		pal, paltex := a.pal(rp.pfx)
		if a.spr.coldepth <= 8 && paltex == nil {
			paltex = a.spr.CachePalTex(pal)
		}
		rp.paltex = paltex
	}
	RenderSprite(rp)
}

func (a *Animation) ShadowDraw(window *[4]int32, x, y, xscl, yscl, vscl, rxadd float32, rot Rotation, camScl float32, rotPivot [2]float32,
	pfx *PalFX, color uint32, intensity int32, facing float32, airOffsetFix [2]float32, projectionMode int32, fLength float32, shader CustomShaderRenderData) {

	// Skip blank shadows
	if a == nil || a.isBlank() {
		return
	}

	// Determine animation angle. Invert for shadows
	h, v, angle := a.drawSub1(rot.angle, facing)
	rot.angle = -angle

	// Compute X and Y AIR animation offsets
	xoff := xscl * airOffsetFix[0] * h * (float32(a.frames[a.drawidx].Xoffset) + a.interpolate_offset_x) * a.start_scale[0] * (1 / a.scale_x)
	yoff := yscl * airOffsetFix[1] * vscl * v * (float32(a.frames[a.drawidx].Yoffset) + a.interpolate_offset_y) * a.start_scale[1] * (1 / a.scale_y)

	x += xoff
	y += yoff

	// x and y are pre-scaled, so the pivot needs the camera zoom applied here
	rcOffset := [2]float32{rotPivot[0] * camScl * sys.widthScale, rotPivot[1] * camScl * sys.heightScale}

	rp := RenderParams{
		tex:            a.spr.Tex,
		paltex:         nil,
		size:           a.spr.Size,
		x:              Abs(xscl*h) * float32(a.spr.Offset[0]) * sys.widthScale,
		y:              Abs(yscl*v) * float32(a.spr.Offset[1]) * sys.heightScale,
		tile:           a.tile,
		xts:            xscl * h * sys.widthScale,
		xbs:            xscl * h * sys.widthScale,
		ys:             yscl * v * sys.heightScale,
		vs:             vscl,
		rxadd:          rxadd * sys.widthScale / sys.heightScale,
		xas:            h,
		yas:            v,
		rot:            rot,
		tint:           color | 0xff000000,
		blendMode:      TT_sub,
		blendAlpha:     [2]int32{0, 0},
		mask:           int32(a.mask),
		pfx:            nil,
		window:         window,
		rcx:            (x + float32(sys.gameWidth)/2) * sys.widthScale,
		rcy:            y * sys.heightScale,
		rcOffset:       rcOffset,
		projectionMode: projectionMode,
		fLength:        fLength * sys.heightScale,
		xOffset:        xoff * sys.widthScale,
		yOffset:        yoff * sys.heightScale,
		customShader:   shader,
	}

	// TODO: This is redundant now that rp.tint is used to colorise the shadow
	//if a.spr.coldepth <= 8 {
	//	var pal [256]uint32
	//	if color != 0 || alpha > 0 {
	//		paltemp := a.spr.paltemp
	//		if len(paltemp) == 0 {
	//			if a.palettedata != nil {
	//				paltemp = a.spr.GetPal(a.palettedata)
	//			} else {
	//				paltemp = a.spr.GetPal(&a.sff.palList)
	//			}
	//		}
	//		for i := range pal {
	//			// Skip transparent colors
	//			if len(paltemp) > i && paltemp[i] != 0 {
	//				pal[i] = color | 0xff000000
	//			}
	//		}
	//	}
	//	rp.paltex = NewTextureFromPalette(pal[:])
	//}

	if a.spr.coldepth <= 8 && (color != 0 || intensity > 0) {
		if a.sff.header.Version[0] == 2 && a.sff.header.Version[2] == 1 {
			pal, _ := a.pal(pfx)
			// This nil check broke the rare instance where the palette affects the shadow, such as palettes with alpha
			//if a.spr.PalTex == nil {
			a.spr.PalTex = a.spr.CachePalTex(pal)
			//}
			rp.paltex = a.spr.PalTex
		} else {
			rp.paltex = sys.whitePalTex
		}
	}

	// Draw shadow with one pass for intensity and another for color
	// Drawing twice is a bit wasteful, but results are the most accurate to Mugen
	if intensity > 0 {
		rp.blendMode = TT_add
		rp.blendAlpha = [2]int32{intensity, 255 - intensity}
		RenderSprite(rp)
	}
	if color != 0 {
		rp.blendMode = TT_sub
		rp.blendAlpha = [2]int32{255, 255}
		RenderSprite(rp)
	}

	// This method would draw color and intensity in a single pass, but it's less accurate
	// Another disadvantage of this method is that the double pass allows a wider range of color/intensity combinations
	//if intensity > 0 || color != 0 {
	//	rp.blendMode = TT_sub
	//	rp.blendAlpha = [2]int32{intensity, 255 - intensity}
	//	RenderSprite(rp)
	//}
}

type AnimationTable struct {
	anims    map[int32]*Animation
	filename string
}

func NewAnimationTable() AnimationTable {
	return AnimationTable{
		anims: make(map[int32]*Animation),
	}
}

// Reads the next action and stores it, keeping the first of any duplicates
func (ac *AnimCompiler) compileAction() *Animation {
	for ac.i < len(ac.lines) {
		outerNo := ac.animNo
		no, a, err := ac.readAction()
		ac.animNo = outerNo
		// Animation errors do not crash Mugen. But we can log them
		if ac.log && err != nil {
			LogMessage("WARNING: %v", err.Error())
		}
		if a != nil {
			// In case of duplicate action numbers, just use the first one
			// Even if first one is "Copy Action"
			if existing := ac.at.anims[no]; existing != nil {
				if ac.log && ac.seen[no] {
					LogMessage("WARNING: Duplicate action key in %v: %v (ignored)", ac.filename, no)
				}
				ac.seen[no] = true
				return existing
			}
			if len(a.frames) == 0 && a.copyAction < 0 {
				if ac.log {
					LogMessage("WARNING: %v, action %v: no valid frames", ac.filename, no)
				}
				if ac.i < len(ac.lines) {
					if next, ok := actionHeaderNumber(SectionName(ac.lines[ac.i])); ok && next == no {
						continue
					}
				}
			}
			ac.at.anims[no] = a
			ac.seen[no] = true
			return a
		} else {
			// No action found on this line, advance to the next one
			ac.i++
		}
	}
	return nil
}

// Single file shortcut. Use AnimCompiler directly to merge several sources
func ReadAnimationTable(filename string, sff *Sff,
	pal *PaletteList, text string, log bool) AnimationTable {

	ac := newAnimCompiler(sff, pal, log)
	ac.compileText(filename, text)
	return ac.finalize()
}

func (at AnimationTable) get(no int32) *Animation {
	a := at.anims[no]
	if a == nil {
		return a
	}
	ret := &Animation{}
	*ret = *a
	return ret
}

// Duplicate all actions with "Copy Action" parameter
func (at AnimationTable) resolveCopyAction() {
	// Track actions that fail to resolve
	var toDelete []int32

	for no, a := range at.anims {
		// Limit the chain depth to 8 to prevent infinite loops from circular references
		for loops := 0; a.copyAction >= 0 && loops < 8; loops++ {
			target := at.anims[a.copyAction]

			// If the target is missing or it's a self-reference, break the link to stop
			if target == nil || target == a {
				break
			}

			// If the target is also shared, jump to the next link
			if target.copyAction >= 0 {
				a.copyAction = target.copyAction
				continue
			}

			// Perform shallow copy
			*a = *target

			// Mark this action as resolved so we don't process it again
			a.copyAction = -1
			break
		}

		// If Copy Action could not be resolved, do not keep the action at all
		if a.copyAction >= 0 {
			toDelete = append(toDelete, no)
		}
	}

	// Purge the ghost animations from the table
	for _, no := range toDelete {
		delete(at.anims, no)
	}
}

type SpriteData struct {
	anim         *Animation
	pfx          *PalFX
	pos          [2]float32
	scl          [2]float32
	trans        TransType
	alpha        [2]int32
	layerno      int32
	priority     int32
	rot          Rotation
	rotPivot     [2]float32
	screen       bool
	undarken     bool // Ignore SuperPause "darken"
	facing       float32
	airOffsetFix [2]float32 // posLocalscl replacement
	projection   int32
	fLength      float32
	xshear       float32
	window       [4]float32
	syncId       int32 // Synchronization target ID
	syncLayer    int32 // Layer for synchronized drawing
	syncGroup    int   // Used to group syncId's in chunks before drawing
	sortindex    int   // For faster sorting
	under        bool
	customShader CustomShaderRenderData
}

func newSpriteData() *SpriteData {
	return &SpriteData{
		trans:        TT_default,
		alpha:        [2]int32{255, 0},
		airOffsetFix: [2]float32{1, 1},
	}
}

func (sd *SpriteData) isBlank() bool {
	return sd.scl[0] == 0 || sd.scl[1] == 0 || sd.anim == nil || sd.anim.isBlank()
}

type DrawList []*SpriteData

func (dl *DrawList) add(sd *SpriteData) {
	// Ignore if skipping the frame or adding a blank sprite
	if sys.frameSkip || sd == nil || sd.isBlank() {
		return
	}

	// Save current index so we can use sort.Slice later
	sd.sortindex = len(*dl)

	// Just append. We will sort everything later in one go
	*dl = append(*dl, sd)
}

func (dl DrawList) draw(layerno int32, under bool, cameraX, cameraY, cameraScl float32) {
	if len(dl) == 0 {
		return
	}

	// Filter the sprites matching this specific pass
	sortList := make([]int, 0, len(dl))
	for i, s := range dl {
		if s.layerno != layerno {
			continue
		}
		// Under flag only matters in layer 0
		if layerno == 0 && s.under != under {
			continue
		}
		sortList = append(sortList, i)
	}

	// Nothing to draw
	if len(sortList) == 0 {
		return
	}

	// Assign a number to each group of syncId's
	for i, curIdx := range sortList {
		s := dl[curIdx]
		// Default to own index
		s.syncGroup = i
		// If using syncId, find the first sprite with the same syncId and copy its group
		if s.syncId > 0 {
			for j := 0; j < i; j++ {
				prevIdx := sortList[j]
				if dl[prevIdx].syncId == s.syncId {
					s.syncGroup = dl[prevIdx].syncGroup
					break
				}
			}
		}
	}

	// Sort the filtered items in order to determine how to layer the sprites
	sort.Slice(sortList, func(i, j int) bool {
		a, b := dl[sortList[i]], dl[sortList[j]]
		// Sort by ascending sprpriority
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		// Separate sync groups from each other
		if a.syncGroup != b.syncGroup {
			return a.syncGroup > b.syncGroup
		}
		// Order the same sync group by syncLayer
		if a.syncId > 0 && a.syncId == b.syncId {
			if a.syncLayer != b.syncLayer {
				return a.syncLayer < b.syncLayer
			}
		}
		// Place newer sprites first
		return a.sortindex > b.sortindex
	})

	// Common variables
	shake := sys.envShake.getOffset()
	camOffset, groundLevel := sys.cam.offsetAt(cameraScl), sys.cam.groundLevelAt(cameraScl)

	// Draw only the filtered items
	for _, idx := range sortList {
		s := dl[idx]

		// Skip blank SpriteData
		// https://github.com/ikemen-engine/Ikemen-GO/issues/2433
		if s.isBlank() {
			continue
		}

		// Save system brightness
		oldBright := sys.brightness
		if s.undarken {
			sys.brightness = 1.0
		}

		// Backup animation transparency to temporarily change it
		oldTransType := s.anim.transType
		oldSrcAlpha := s.anim.srcAlpha
		oldDstAlpha := s.anim.dstAlpha

		// Determine transparency
		if s.trans == TT_default {
			s.anim.transType = s.anim.curtrans
			s.anim.srcAlpha = int16(s.anim.interpolate_blend_srcalpha)
			s.anim.dstAlpha = int16(s.anim.interpolate_blend_dstalpha)
		} else {
			s.anim.transType = s.trans
			s.anim.srcAlpha = int16(s.alpha[0])
			s.anim.dstAlpha = int16(s.alpha[1])
		}

		var pos [2]float32
		cs := cameraScl * sys.cam.BaseScale()
		if s.screen {
			pos = [2]float32{s.pos[0], s.pos[1] + float32(sys.gameHeight-240)}
			cs = 1
		} else {
			pos = [2]float32{(camOffset[0]-shake[0])/cs - (cameraX - s.pos[0]),
				(groundLevel+(camOffset[1]-shake[1]))/cs -
					(cameraY/cs - s.pos[1])}
		}

		// Xshear offset correction
		xshear := -s.xshear
		xsoffset := xshear * (float32(s.anim.spr.Offset[1]) * s.scl[1] * cs)

		// Sprite window, which can be from the Char, Explod, or Projectile
		drawwindow := &sys.scrrect
		if s.window != [4]float32{0, 0, 0, 0} {
			w := s.window
			var window [4]int32

			if w[0] > w[2] {
				w[0], w[2] = w[2], w[0]
			}
			if w[1] > w[3] {
				w[1], w[3] = w[3], w[1]
			}

			window[0] = int32((cs*(pos[0]+float32(w[0])) + float32(sys.gameWidth)/2) * sys.widthScale)
			window[1] = int32(cs * (pos[1] + float32(w[1])) * sys.heightScale)
			window[2] = int32(cs * (w[2] - w[0]) * sys.widthScale)
			window[3] = int32(cs * (w[3] - w[1]) * sys.heightScale)

			drawwindow = &window
		}

		s.anim.Draw(drawwindow, pos[0]-xsoffset, pos[1], cs, cs, s.scl[0], s.scl[0],
			s.scl[1], xshear, s.rot, float32(sys.gameWidth)/2, s.rotPivot, s.pfx, s.facing,
			s.airOffsetFix, s.projection, s.fLength, false, s.customShader)

		// Restore original animation transparency just in case
		s.anim.transType = oldTransType
		s.anim.srcAlpha = oldSrcAlpha
		s.anim.dstAlpha = oldDstAlpha

		// Restore system brightness
		sys.brightness = oldBright
	}
}

type ShadowSprite struct {
	*SpriteData
	groundLevel         float32
	shadowColor         int32
	shadowAlpha         int32
	shadowIntensity     int32
	shadowKeeptransform bool
	shadowOffset        [2]float32
	shadowWindow        [4]float32
	shadowXscale        float32
	shadowXshear        float32
	shadowYscale        float32
	shadowRot           Rotation
	shadowProjection    int32
	shadowfLength       float32
	shadowShader        CustomShaderRenderData
	inheritShader       bool
}

func newShadowSprite() *ShadowSprite {
	return &ShadowSprite{
		shadowColor:         -1,
		shadowAlpha:         255,
		shadowIntensity:     -1,
		shadowKeeptransform: true,
		shadowProjection:    -1,
		inheritShader:       true,
	}
}

type ShadowList []*ShadowSprite

func (sl *ShadowList) add(ss *ShadowSprite) {
	// Ignore if skipping the frame or adding a blank sprite
	if sys.frameSkip || ss.SpriteData == nil || ss.SpriteData.isBlank() {
		return
	}

	/*
		i, start := 0, 0
		for l := len(*sl); l > 0; {
			i = start + l>>1
			if ss.priority <= (*sl)[i].priority {
				l = i - start
			} else if i == start {
				i++
				l = 0
			} else {
				l -= i - start
				start = i
			}
		}
		*sl = append(*sl, nil)
		copy((*sl)[i+1:], (*sl)[i:])
		(*sl)[i] = ss
	*/

	// Just append. We will sort everything later in one go
	*sl = append(*sl, ss)
}

func (sl ShadowList) draw(x, y, camScl float32) {
	if len(sl) == 0 {
		return
	}
	scl := camScl * sys.cam.BaseScale()
	camOffset, groundLevel := sys.cam.offsetAt(camScl), sys.cam.groundLevelAt(camScl)

	// Sort by descending sprpriority
	sort.SliceStable(sl, func(i, j int) bool {
		if sl[i].priority != sl[j].priority {
			return sl[i].priority > sl[j].priority
		}
		return false
	})

	// Common variables
	shake := sys.envShake.getOffset()

	// Draw the entire list in reverse
	for i := len(sl) - 1; i >= 0; i-- {
		s := sl[i]

		// Skip blank shadows
		if s == nil || s.anim == nil || s.anim.isBlank() {
			continue
		}

		// Use stage or custom intensity
		var intensity int32
		if s.shadowIntensity != -1 {
			intensity = s.shadowIntensity
		} else {
			intensity = sys.stage.sdw.intensity
		}

		color, alpha := s.shadowColor, s.shadowAlpha

		if s.trans == TT_default {
			alpha = int32(255 - s.anim.interpolate_blend_dstalpha)
		}

		// Fading range
		fadebegin := float32(sys.stage.sdw.fadebgn) * sys.stage.localscl
		fadeend := float32(sys.stage.sdw.fadeend) * sys.stage.localscl
		fadepos := s.pos[1] - s.groundLevel

		if fadebegin > fadeend {
			if fadepos <= fadeend {
				continue // Do not render
			} else if fadepos < fadebegin {
				faderange := fadebegin - fadeend
				fadefactor := (fadebegin - fadepos) / faderange
				alpha = int32(float32(alpha) * (1 - fadefactor))
			}
		}

		// Apply delta only after original position has been used to calculate fading
		sdwPosY := s.pos[1] // Avoid mutation
		if sys.stage.sdw.ydelta != 1 {
			sdwPosY = s.groundLevel + (sdwPosY-s.groundLevel)*sys.stage.sdw.ydelta
		}

		if color < 0 {
			color = int32(sys.stage.sdw.color)
			if alpha < 255 {
				intensity = intensity * alpha >> 8
			}
		}

		color = color&0xff*alpha<<8&0xff0000 | color&0xff00*alpha>>8&0xff00 | color&0xff0000*alpha>>24&0xff

		xscale := s.shadowXscale
		if xscale == 0 {
			xscale = sys.stage.sdw.xscale
		}

		yscale := s.shadowYscale
		if yscale == 0 {
			yscale = sys.stage.sdw.yscale
		}

		// Stack original sprite xshear with stage or custom xshear
		var xshear float32
		if !s.shadowKeeptransform { // Do not stack original sprite xshear in this case
			xshear = s.shadowXshear
		} else if s.shadowXshear != 0 {
			xshear = -s.xshear + s.shadowXshear
		} else {
			xshear = -s.xshear + sys.stage.sdw.xshear
		}

		// Invert xshear if sprite is flipped vertically
		if yscale > 0 {
			xshear = -xshear
		}

		offsetX := s.shadowOffset[0] + sys.stage.sdw.offset[0]*sys.stage.localscl
		offsetY := s.shadowOffset[1] + sys.stage.sdw.offset[1]*sys.stage.localscl

		// Rotation offset. Only shadow scale sign
		xrotoff := xshear * Sign(yscale) * (float32(s.anim.spr.Offset[1]) * s.scl[1])

		// Add custom or stage shadow rotation to original sprite rotation
		addRot := func(baseAngle float32, customAngle float32, stageAngle float32) float32 {
			if !s.shadowKeeptransform {
				return customAngle // Raw modifyShadow angle
			}
			if customAngle != 0 {
				return baseAngle + customAngle
			}
			return baseAngle + stageAngle
		}

		rot := Rotation{
			angle:  addRot(s.rot.angle, s.shadowRot.angle, sys.stage.sdw.rot.angle),
			xangle: addRot(s.rot.xangle, s.shadowRot.xangle, sys.stage.sdw.rot.xangle),
			yangle: addRot(s.rot.yangle, s.shadowRot.yangle, sys.stage.sdw.rot.yangle),
		}

		// If sprite is flipped horizontally, invert the added rotation part
		// TODO: This is possibly not ideal. Maybe the original sprite's facing should be used instead of checking angle sign
		if s.shadowKeeptransform {
			if s.rot.angle < 0 {
				rot.angle = s.rot.angle - (rot.angle - s.rot.angle)
			}
			if s.rot.yangle < 0 {
				rot.yangle = s.rot.yangle - (rot.yangle - s.rot.yangle)
			}
		}

		if rot.angle != 0 {
			xshear = -xshear
			offsetX -= xrotoff
		} else {
			offsetX += xrotoff
		}

		// With a shearing effect, the Y position should also affect the X position when not grounded
		if xshear != 0 && s.pos[1] != 0 {
			offsetX += (-s.pos[1] + s.groundLevel) * xshear * Sign(yscale)
		}

		// Scale rotation pivot by the reflection's base scale
		// Y is multiplied by -1 because a y-scale of 1 means inverted
		// TODO: It's slightly off. Might need a correction similar to "xrotoff"
		// Pivot X follows xscale while the sprite's X position doesn't, so they disagree when xscale != 1
		sdwRotPivot := [2]float32{s.rotPivot[0] * xscale, s.rotPivot[1] * yscale * -1}

		var projection int32
		if s.shadowProjection != -1 {
			projection = int32(s.shadowProjection)
		} else if sys.stage.sdw.projection != 0 {
			projection = int32(sys.stage.sdw.projection)
		} else {
			projection = int32(s.projection)
		}

		// The char's values are already in game units, while the stage's are converted here
		var fLength float32
		if s.shadowfLength != 0 {
			fLength = s.shadowfLength
		} else if sys.stage.sdw.fLength != 0 {
			fLength = sys.stage.sdw.fLength * sys.stage.localscl
		} else {
			fLength = s.fLength
		}

		var shader CustomShaderRenderData
		if s.shadowShader.name != "" {
			shader = s.shadowShader
		} else if s.inheritShader && s.customShader.name != "" {
			shader = s.customShader
		} else if sys.stage.sdw.shader.name != "" {
			shader = sys.stage.sdw.shader.renderData(!sys.stage.paused())
		}

		drawwindow := &sys.scrrect

		// TODO: If the char has an active window sctrl, shadows should also be affected, in addition to the stage window
		if sys.stage.sdw.window != [4]float32{0, 0, 0, 0} || s.shadowWindow != [4]float32{0, 0, 0, 0} {
			var w [4]float32
			var window [4]int32

			// The char's window is already in game units, while the stage's is converted here
			if s.shadowWindow != [4]float32{0, 0, 0, 0} {
				w = s.shadowWindow
			} else {
				w = sys.stage.sdw.window
				for i := range w {
					w[i] *= sys.stage.localscl
				}
			}

			w[1], w[3] = -w[1], -w[3]
			if w[0] > w[2] {
				w[0], w[2] = w[2], w[0]
			}
			if (w[1] > w[3] && yscale > 0) || (w[1] < w[3] && yscale < 0) {
				w[1], w[3] = w[3], w[1]
			}

			window[0] = int32(((camOffset[0] - shake[0]) - (x * scl) + w[0]*scl + float32(sys.gameWidth)/2) * sys.widthScale)
			window[1] = int32((groundLevel + (camOffset[1] - shake[1]) - y + w[1]*Sign(yscale)*scl) * sys.heightScale)
			window[2] = int32(scl * (w[2] - w[0]) * sys.widthScale)
			window[3] = int32(scl * (w[3] - w[1]) * sys.heightScale * Sign(yscale))

			drawwindow = &window
		}

		s.anim.ShadowDraw(drawwindow,
			(camOffset[0]-shake[0])-((x-s.pos[0]-offsetX)*scl),
			groundLevel+(camOffset[1]-shake[1])-y-(sdwPosY*yscale-offsetY)*scl,
			scl*s.scl[0]*xscale, scl*-s.scl[1],
			yscale, xshear, rot, scl, sdwRotPivot,
			s.pfx, uint32(color), intensity, s.facing, s.airOffsetFix, projection, fLength, shader)
	}
}

type ReflectionSprite struct {
	*SpriteData
	groundLevel          float32
	reflectColor         int32
	reflectIntensity     int32
	reflectKeeptransform bool
	reflectOffset        [2]float32
	reflectWindow        [4]float32
	reflectXscale        float32
	reflectXshear        float32
	reflectYscale        float32
	reflectRot           Rotation
	reflectProjection    int32
	reflectfLength       float32
	reflectShader        CustomShaderRenderData
	inheritShader        bool
}

func newReflectionSprite() *ReflectionSprite {
	return &ReflectionSprite{
		reflectColor:         -1,
		reflectIntensity:     -1,
		reflectKeeptransform: true,
		reflectProjection:    -1,
		inheritShader:        true,
	}
}

type ReflectionList []*ReflectionSprite

func (rl *ReflectionList) add(rs *ReflectionSprite) {
	if sys.frameSkip || rs.SpriteData == nil || rs.SpriteData.isBlank() {
		return
	}

	// Stage without reflections
	// TODO: Maybe ModifyReflection should be able to bypass this
	if sys.stage.reflection.intensity == 0 {
		return
	}

	*rl = append(*rl, rs)
}

func (rl ReflectionList) draw(x, y, camScl float32) {
	if len(rl) == 0 {
		return
	}
	scl := camScl * sys.cam.BaseScale()
	camOffset, groundLevel := sys.cam.offsetAt(camScl), sys.cam.groundLevelAt(camScl)

	// Sort by descending sprpriority
	sort.SliceStable(rl, func(i, j int) bool {
		if rl[i].priority != rl[j].priority {
			return rl[i].priority > rl[j].priority
		}
		return false
	})

	// Common variables
	shake := sys.envShake.getOffset()

	// Draw the entire list in reverse
	for i := len(rl) - 1; i >= 0; i-- {
		s := rl[i]

		// Skip blank reflections
		if s == nil || s.anim == nil || s.anim.isBlank() {
			continue
		}

		// Use custom or stage reflection intensity
		var ref int32
		if s.reflectIntensity != -1 {
			ref = s.reflectIntensity
		} else {
			ref = sys.stage.reflection.intensity
		}

		// Skip if no intensity
		if ref <= 0 {
			continue
		}

		// Backup animation transparency to temporarily change it
		oldTransType := s.anim.transType
		oldSrcAlpha := s.anim.srcAlpha
		oldDstAlpha := s.anim.dstAlpha

		// Get base alpha
		if s.trans == TT_default {
			s.anim.transType = s.anim.curtrans
			s.anim.srcAlpha = int16(s.anim.interpolate_blend_srcalpha)
			s.anim.dstAlpha = int16(s.anim.interpolate_blend_dstalpha)
		} else {
			s.anim.transType = s.trans
			s.anim.srcAlpha = int16(s.alpha[0])
			s.anim.dstAlpha = int16(s.alpha[1])
		}

		// Force reflections into Add transparency, unless original sprite has Sub
		if s.anim.transType != TT_sub {
			s.anim.transType = TT_add
		}

		// Scale intensity by linear interpolation
		s.anim.srcAlpha = int16(int32(s.anim.srcAlpha) * ref / 255)
		s.anim.dstAlpha = int16(255 - (int32(255-s.anim.dstAlpha) * ref / 255))

		// Use custom or stage reflection color
		var color uint32
		if s.reflectColor < 0 {
			color = sys.stage.reflection.color
		} else {
			color = uint32(s.reflectColor)
		}

		// Add alpha if color is specified
		// TODO: This method makes sprites with transparency have reflections that are too bright
		if color != 0 {
			color |= uint32(ref << 24)
		}

		// Fading range
		fadebegin := float32(sys.stage.reflection.fadebgn) * sys.stage.localscl
		fadeend := float32(sys.stage.reflection.fadeend) * sys.stage.localscl
		fadepos := s.pos[1] - s.groundLevel

		if fadebegin > fadeend {
			if fadepos <= fadeend {
				continue // Do not render
			} else if fadepos < fadebegin {
				faderange := fadebegin - fadeend
				fadefactor := (fadebegin - fadepos) / faderange
				s.anim.srcAlpha = int16(float32(s.anim.srcAlpha) * (1 - fadefactor))                          // Towards 0
				s.anim.dstAlpha = int16(float32(s.anim.dstAlpha) + (255-float32(s.anim.dstAlpha))*fadefactor) // Towards 255
			}
		}

		// Apply delta only after original position has been used to calculate fading
		refPosY := s.pos[1] // Avoid mutation
		if sys.stage.reflection.ydelta != 1 {
			refPosY = s.groundLevel + (refPosY-s.groundLevel)*sys.stage.reflection.ydelta
		}

		xscale := s.reflectXscale
		if xscale == 0 {
			xscale = sys.stage.reflection.xscale
		}

		yscale := s.reflectYscale
		if yscale == 0 {
			yscale = sys.stage.reflection.yscale
		}

		// Stack original sprite xshear with stage or custom xshear
		var xshear float32
		if !s.reflectKeeptransform {
			xshear = s.reflectXshear
		} else if s.reflectXshear != 0 {
			xshear = -s.xshear + s.reflectXshear
		} else {
			xshear = -s.xshear + sys.stage.reflection.xshear
		}

		// Invert xshear if sprite is flipped vertically
		if yscale > 0 {
			xshear = -xshear
		}

		offsetX := s.reflectOffset[0] + sys.stage.reflection.offset[0]*sys.stage.localscl
		offsetY := s.reflectOffset[1] + sys.stage.reflection.offset[1]*sys.stage.localscl

		// Rotation offset
		xrotoff := xshear * yscale * (float32(s.anim.spr.Offset[1]) * s.scl[1] * scl)

		// Add custom or stage reflection rotation to original sprite rotation
		addRot := func(baseAngle float32, customAngle float32, stageAngle float32) float32 {
			if !s.reflectKeeptransform {
				return customAngle
			}
			if customAngle != 0 {
				return baseAngle + customAngle
			}
			return baseAngle + stageAngle
		}

		rot := Rotation{
			angle:  addRot(s.rot.angle, s.reflectRot.angle, sys.stage.reflection.rot.angle),
			xangle: addRot(s.rot.xangle, s.reflectRot.xangle, sys.stage.reflection.rot.xangle),
			yangle: addRot(s.rot.yangle, s.reflectRot.yangle, sys.stage.reflection.rot.yangle),
		}

		// If sprite is flipped horizontally, invert the added rotation part
		if s.reflectKeeptransform {
			if s.rot.angle < 0 {
				rot.angle = s.rot.angle - (rot.angle - s.rot.angle)
			}
			if s.rot.yangle < 0 {
				rot.yangle = s.rot.yangle - (rot.yangle - s.rot.yangle)
			}
		}

		if rot.angle != 0 {
			xshear = -xshear
			offsetX -= xrotoff
		} else {
			offsetX += xrotoff
		}

		// With a shearing effect, the Y position should also affect the X position when not grounded
		if xshear != 0 && s.pos[1] != 0 {
			offsetX += (-s.pos[1] + s.groundLevel) * xshear * Sign(yscale)
		}

		// Scale rotation pivot by the reflection's base scale
		// TODO: Pivot X follows xscale while the sprite's X position doesn't, so they disagree when xscale != 1
		refRotPivot := [2]float32{s.rotPivot[0] * xscale, s.rotPivot[1] * yscale * -1}

		var projection int32
		if s.reflectProjection != -1 {
			projection = int32(s.reflectProjection)
		} else if sys.stage.reflection.projection != 0 {
			projection = int32(sys.stage.reflection.projection)
		} else {
			projection = int32(s.projection)
		}

		// The char's values are already in game units, while the stage's are converted here
		var fLength float32
		if s.reflectfLength != 0 {
			fLength = s.reflectfLength
		} else if sys.stage.reflection.fLength != 0 {
			fLength = sys.stage.reflection.fLength * sys.stage.localscl
		} else {
			fLength = s.fLength
		}

		var shader CustomShaderRenderData
		if s.reflectShader.name != "" {
			shader = s.reflectShader
		} else if s.inheritShader && s.customShader.name != "" {
			shader = s.customShader
		} else if sys.stage.reflection.shader.name != "" {
			shader = sys.stage.reflection.shader.renderData(!sys.stage.paused())
		}

		drawwindow := &sys.scrrect

		// TODO: If the char has an active window sctrl, reflections should also be affected, in addition to the stage window
		if sys.stage.reflection.window != [4]float32{0, 0, 0, 0} || s.reflectWindow != [4]float32{0, 0, 0, 0} {
			var w [4]float32
			var window [4]int32

			// The char's window is already in game units, while the stage's is converted here
			if s.reflectWindow != [4]float32{0, 0, 0, 0} {
				w = s.reflectWindow
			} else {
				w = sys.stage.reflection.window
				for i := range w {
					w[i] *= sys.stage.localscl
				}
			}

			w[1], w[3] = -w[1], -w[3]
			if w[0] > w[2] {
				w[0], w[2] = w[2], w[0]
			}
			if (w[1] > w[3] && yscale > 0) || (w[1] < w[3] && yscale < 0) {
				w[1], w[3] = w[3], w[1]
			}

			window[0] = int32(((camOffset[0] - shake[0]) - (x * scl) + w[0]*scl + float32(sys.gameWidth)/2) * sys.widthScale)
			window[1] = int32((groundLevel + (camOffset[1] - shake[1]) - y + w[1]*Sign(yscale)*scl) * sys.heightScale)
			window[2] = int32(scl * (w[2] - w[0]) * sys.widthScale)
			window[3] = int32(scl * (w[3] - w[1]) * sys.heightScale * Sign(yscale))

			drawwindow = &window
		}

		// Leverage PalFX to apply the reflection color
		r := float32((color>>16)&0xff) / 255.0
		g := float32((color>>8)&0xff) / 255.0
		b := float32(color&0xff) / 255.0
		pfxCopy := s.pfx.withStackedColor(r, g, b)

		s.anim.Draw(drawwindow,
			(camOffset[0]-shake[0])/scl-(x-s.pos[0]-offsetX),
			(groundLevel+camOffset[1]-shake[1])/scl-y/scl-(refPosY*yscale-offsetY),
			scl, scl,
			s.scl[0]*xscale, s.scl[0]*xscale,
			-s.scl[1]*yscale, xshear, rot, float32(sys.gameWidth)/2, refRotPivot,
			pfxCopy, s.facing, s.airOffsetFix, projection, fLength, true, shader)

		// Restore original animation transparency just in case
		s.anim.transType = oldTransType
		s.anim.srcAlpha = oldSrcAlpha
		s.anim.dstAlpha = oldDstAlpha
	}
}

type Anim struct {
	anim             *Animation
	x, y, xscl, yscl float32
	window           [4]int32
	xshear           float32
	projection       int32
	fLength          float32
	rot              Rotation
	xvel, yvel       float32
	palfx            *PalFX
	layerno          int16
	localScale       float32
	offsetX          float32
	friction         [2]float32
	accel            [2]float32
	vel              [2]float32
	maxDist          [2]float32
	facing           float32
	lastUpdateFrame  int32
	windowDefault    bool // The clip follows sys.scrrect if no window was authored.
	// initial, unscaled values
	offsetInit   [2]float32
	scaleInit    [2]float32
	windowInit   [4]float32
	velocityInit [2]float32
}

func NewAnim(sff *Sff, action string) *Anim {
	a := &Anim{
		window:          sys.scrrect,
		xscl:            1,
		yscl:            1,
		palfx:           newPalFX(),
		localScale:      1,
		friction:        [2]float32{1.0, 1.0},
		facing:          1,
		lastUpdateFrame: -1,
	}
	a.windowDefault = true
	if action != "" {
		ac := newAnimCompiler(sff, &sff.palList, true)
		ac.lines, ac.animNo = SplitAndTrim(action, "\n"), -1
		a.anim, _ = ac.readAnimation()
		if len(a.anim.frames) == 0 {
			return nil
		}
	}
	a.palfx.clear()
	a.palfx.time = -1
	return a
}

// Creates a shallow copy with independent palette mapping and PalFX
func (a *Anim) Copy() *Anim {
	if a == nil || a.anim == nil || a.anim.sff == nil {
		return nil
	}
	srcSff := a.anim.sff
	copySff := newSff(SffTypeOther)
	// Copy header and palette info
	copySff.header = srcSff.header
	copySff.palList = srcSff.palList.copyMap()
	copySff.actPaletteRefs = srcSff.actPaletteRefs
	// Serialize frames for NewAnim
	var frameAnims strings.Builder
	for _, f := range a.anim.frames {
		frameAnims.WriteString(fmt.Sprintf("%d,%d,%d,%d,%d\n",
			f.Group, f.Number, f.Xoffset, f.Yoffset, f.Time))
	}
	// Create new animation using copied SFF
	newAnim := NewAnim(copySff, frameAnims.String())
	newAnim.layerno = a.layerno
	newAnim.localScale = a.localScale
	newAnim.offsetX = a.offsetX
	newAnim.friction = a.friction
	newAnim.accel = a.accel
	newAnim.offsetInit = a.offsetInit
	newAnim.scaleInit = a.scaleInit
	newAnim.windowInit = a.windowInit
	newAnim.windowDefault = a.windowDefault
	newAnim.velocityInit = a.velocityInit
	newAnim.xvel = a.xvel
	newAnim.yvel = a.yvel
	newAnim.vel = a.vel
	newAnim.maxDist = a.maxDist
	newAnim.facing = a.facing
	newAnim.window = a.window
	newAnim.x = a.x
	newAnim.y = a.y
	newAnim.xscl = a.xscl
	newAnim.yscl = a.yscl
	newAnim.xshear = a.xshear
	newAnim.rot.angle = a.rot.angle
	newAnim.rot.xangle = a.rot.xangle
	newAnim.rot.yangle = a.rot.yangle
	newAnim.projection = a.projection
	newAnim.fLength = a.fLength
	newAnim.palfx = a.palfx.Clone()
	newAnim.lastUpdateFrame = -1
	// Copy current animation state (timing, loop, interpolation, etac.)
	newAnim.anim.looptime = a.anim.looptime
	newAnim.anim.loopstart = a.anim.loopstart
	newAnim.anim.curtime = a.anim.curtime
	newAnim.anim.curelem = a.anim.curelem
	newAnim.anim.totaltime = a.anim.totaltime
	newAnim.anim.frames = a.anim.frames
	newAnim.anim.interpolate_blend_srcalpha = a.anim.interpolate_blend_srcalpha
	newAnim.anim.interpolate_blend_dstalpha = a.anim.interpolate_blend_dstalpha
	newAnim.anim.interpolate_scale = a.anim.interpolate_scale
	newAnim.anim.interpolate_blend = a.anim.interpolate_blend
	newAnim.anim.interpolate_offset = a.anim.interpolate_offset
	newAnim.anim.interpolate_angle = a.anim.interpolate_angle
	newAnim.anim.mask = a.anim.mask
	newAnim.anim.srcAlpha = a.anim.srcAlpha
	newAnim.anim.dstAlpha = a.anim.dstAlpha
	newAnim.anim.transType = a.anim.transType
	// Copy all valid sprites safely
	for _, c := range a.anim.frames {
		if c.Group < 0 || c.Number < 0 {
			continue // skip empty frames
		}
		key := [...]uint16{uint16(c.Group), uint16(c.Number)}
		src, ok := srcSff.sprites[key]
		if !ok || src == nil {
			continue
		}
		dst := newSprite()
		dst.Group = src.Group
		dst.Number = src.Number
		dst.Tex = src.Tex
		dst.palidx = src.palidx
		dst.coldepth = src.coldepth
		dst.hitPixels, dst.hitMaskSize = src.hitPixels, src.hitMaskSize
		// Copy arrays (if not slices, this is fine as-is)
		dst.Offset = src.Offset
		dst.Size = src.Size
		dst.sffv1BasePal = src.sffv1BasePal

		if dst.palidx == 0 || dst.sffv1BasePal {
			dst.Pal = nil
		} else {
			dst.Pal = src.Pal
		}
		newAnim.anim.sff.sprites[key] = dst
	}
	return newAnim
}

func (a *Anim) setPaletteIndex(idx int) {
	pl := a.anim.palettedata
	if len(pl.paletteMap) == 0 {
		return
	}
	pl.paletteMap[0] = idx
	// SFFv1 can preload an extra copy of the base palette for shared sprites
	if a.anim.sff.header.Version[0] == 1 && len(pl.paletteMap) > 1 {
		for _, spr := range a.anim.sff.sprites {
			if spr != nil && spr.sffv1BasePal {
				pl.paletteMap[1] = idx
				break
			}
		}
	}
}

// Makes this animation's palette data private without copying images
// It preserves playback, remapping and PalFX, and leaves other instances unchanged
func (a *Anim) PaletteCopy() bool {
	if a == nil || a.anim == nil || a.anim.sff == nil {
		return false
	}
	source := a.anim.palettedata
	if source == nil {
		source = &a.anim.sff.palList
	}
	plc := make(paletteCopier)
	copySff := *a.anim.sff
	copySff.palList = source.copyPalettes(plc)
	copySff.sprites = make(map[[2]uint16]*Sprite, len(a.anim.sff.sprites))
	cloned := make(map[*Sprite]*Sprite)
	copySprite := func(source *Sprite) *Sprite {
		if source == nil {
			return nil
		}
		if sprite, ok := cloned[source]; ok {
			return sprite
		}
		sprite := *source
		sprite.Pal = plc.copy(source.Pal)
		sprite.PalTex, sprite.paltemp = nil, nil
		cloned[source] = &sprite
		return &sprite
	}
	for key, sprite := range a.anim.sff.sprites {
		copySff.sprites[key] = copySprite(sprite)
	}
	// Detach the context too: another Anim may wrap the same Animation or SFF
	copyAnim := *a.anim
	copyAnim.sff, copyAnim.palettedata = &copySff, &copySff.palList
	copyAnim.spr = copySprite(a.anim.spr)
	a.anim = &copyAnim
	return true
}

// Returns a shallow copy of an Animation.
func (a *Animation) ShallowCopy() *Animation {
	if a == nil {
		return nil
	}
	ret := &Animation{}
	*ret = *a
	return ret
}

func (a *Anim) SetTile(x, y, sx, sy int32) {
	a.anim.tile.xflag, a.anim.tile.yflag, a.anim.tile.xspacing, a.anim.tile.yspacing = x, y, sx, sy
}

func (a *Anim) SetColorKey(mask int16) {
	a.anim.mask = mask
}

func (a *Anim) SetAlpha(src, dst int16) {
	a.anim.srcAlpha, a.anim.dstAlpha = src, dst
	if src < 0 {
		a.anim.transType = TT_default
	} else {
		a.anim.transType = TT_add
	}
}

// Blending for a trans name, as in stage backgrounds. A given alpha replaces
// the default factors of the add and sub types.
func transBlend(trans string, alpha []int32) (TransType, [2]int32) {
	tt, factors, ok := parseTrans(trans)
	if !ok && strings.TrimSpace(trans) != "" {
		LogMessage("Invalid trans type: %v", trans)
	}
	if tt != TT_default && tt != TT_none {
		for i := 0; i < len(alpha) && i < 2; i++ {
			factors[i] = Clamp(alpha[i], 0, 255)
		}
	}
	return tt, factors
}

func (a *Anim) SetTrans(tt TransType, alpha [2]int32) {
	a.anim.transType = tt
	a.anim.srcAlpha, a.anim.dstAlpha = int16(alpha[0]), int16(alpha[1])
}

func (a *Anim) SetLocalcoord(lx, ly float32) {
	if lx <= 0 || ly <= 0 {
		return
	}
	v := lx
	if lx*3 > ly*4 {
		v = ly * 4 / 3
	}
	a.localScale = float32(v / 320)
	a.offsetX = localcoordOffsetX(float64(lx), float64(v))
}

func (a *Anim) SetPos(x, y float32) {
	a.offsetInit[0] = x
	a.offsetInit[1] = y
	a.x = x/a.localScale + a.offsetX
	a.y = y / a.localScale
}

func (a *Anim) AddPos(x, y float32) {
	a.x += x / a.localScale
	a.y += y / a.localScale
}

func (a *Anim) SetScale(xscl, yscl float32) {
	a.scaleInit[0] = xscl
	a.scaleInit[1] = yscl
	a.xscl = xscl / a.localScale
	a.yscl = yscl / a.localScale
}

func (a *Anim) SetWindow(window [4]float32) {
	if window == [4]float32{0, 0, 0, 0} {
		return
	}

	// Normalize to (left, top, right, bottom).
	// Motif code can pass mirrored coords (x1 > x2), but the engine expects a positive width/height clip rect.
	if window[0] > window[2] {
		window[0], window[2] = window[2], window[0]
	}
	if window[1] > window[3] {
		window[1], window[3] = window[3], window[1]
	}

	a.windowInit = window
	a.windowDefault = false
	a.window = a.drawWindow()
}

func (a *Anim) drawWindow() [4]int32 {
	if a.windowDefault {
		return sys.scrrect
	}
	if a.windowInit == [4]float32{0, 0, 0, 0} {
		return a.window
	}
	// Pixel bounds depend on the aspect state selected for this draw pass.
	window := a.windowInit
	x := window[0]/a.localScale + a.offsetX
	y := window[1] / a.localScale
	w := (window[2] - window[0]) / a.localScale
	h := (window[3] - window[1]) / a.localScale
	return screenRect(x+(sys.gameWidth-320)/2, y+sys.gameHeight-240, w, h)
}

func (a *Anim) SetVelocity(xvel, yvel float32) {
	a.velocityInit[0] = xvel
	a.velocityInit[1] = yvel
	a.xvel = xvel / a.localScale
	a.yvel = yvel / a.localScale
	a.vel = [2]float32{}
}

func (a *Anim) SetMaxDist(x, y float32) {
	a.maxDist[0] = x / a.localScale
	a.maxDist[1] = y / a.localScale
}

func (a *Anim) SetAccel(xacc, yacc float32) {
	a.accel[0] = xacc / a.localScale
	a.accel[1] = yacc / a.localScale
}

func (a *Anim) updateVel() {
	// candidate new displacement
	nx := a.vel[0] + a.xvel
	ny := a.vel[1] + a.yvel

	// clamp to maxDist per axis, if set (non-zero)
	if a.maxDist[0] != 0 {
		lim := a.maxDist[0]
		if (lim > 0 && nx >= lim) || (lim < 0 && nx <= lim) {
			nx = lim
			a.xvel = 0
		}
	}
	if a.maxDist[1] != 0 {
		lim := a.maxDist[1]
		if (lim > 0 && ny >= lim) || (lim < 0 && ny <= lim) {
			ny = lim
			a.yvel = 0
		}
	}

	a.vel[0] = nx
	a.vel[1] = ny

	// apply friction/accel only while we're within the maxDist on that axis
	if a.maxDist[0] == 0 ||
		math.Abs(float64(a.vel[0])) < math.Abs(float64(a.maxDist[0])) {
		a.xvel *= a.friction[0]
		a.xvel += a.accel[0]
		if math.Abs(float64(a.xvel)) < 0.1 && math.Abs(float64(a.friction[0])) < 1 {
			a.xvel = 0
		}
	} else {
		a.xvel = 0
	}

	if a.maxDist[1] == 0 ||
		math.Abs(float64(a.vel[1])) < math.Abs(float64(a.maxDist[1])) {
		a.yvel *= a.friction[1]
		a.yvel += a.accel[1]
		if math.Abs(float64(a.yvel)) < 0.1 && math.Abs(float64(a.friction[1])) < 1 {
			a.yvel = 0
		}
	} else {
		a.yvel = 0
	}
}

func (a *Anim) Update(force bool) {
	if a.anim == nil {
		return
	}
	// Advance at most once per logical UI frame, unless forced.
	if !force && a.lastUpdateFrame == sys.uiFrameCounter {
		return
	}
	a.lastUpdateFrame = sys.uiFrameCounter
	a.palfx.step()
	// Advance the *shared* animation timeline at most once per logical UI frame,
	// even if multiple Lua userdatas reference the same *Animation.
	if force || a.anim.lastActionFrame != sys.uiFrameCounter {
		a.anim.Action()
		a.anim.lastActionFrame = sys.uiFrameCounter
	}
	a.updateVel()
}

func (a *Anim) Draw(ln int16) {
	if sys.frameSkip || a == nil || a.anim == nil || a.layerno != ln {
		return
	}
	a.anim.draw(a.drawParams())
}

func (a *Anim) drawParams() RenderParams {
	if a == nil || a.anim == nil {
		return RenderParams{}
	}
	// Xshear offset correction
	xshear := -a.xshear
	var xsoffset float32
	if a.anim.spr != nil {
		xsoffset = xshear * (float32(a.anim.spr.Offset[1]) * a.yscl)
	}

	// Facing correction
	xscl := a.xscl
	if (a.facing == 1 && a.xscl < 0) || (a.facing == -1 && a.xscl > 0) {
		xscl *= -1
	}

	// Focal length is in localcoord units, like position and scale
	fLength := a.fLength
	if fLength <= 0 {
		// Default focal length, scaled to the localcoord
		fLength = 512 * a.localScale
	}
	fLength /= a.localScale

	// Fractional centering, matching the fractional offsetX (#1615, #3799)
	window := a.drawWindow()
	return a.anim.drawParams(&window, a.x+a.vel[0]-xsoffset+(sys.gameWidth-320)/2,
		a.y+a.vel[1]+sys.gameHeight-240, 1, 1, xscl, xscl, a.yscl,
		xshear, a.rot, 0, [2]float32{0, 0}, a.palfx, a.facing, [2]float32{1, 1},
		a.projection, fLength, false, CustomShaderRenderData{})
}

func (a *Anim) Reset() {
	if a == nil {
		return
	}
	if a.anim != nil {
		a.anim.Reset()
	}
	a.SetPos(a.offsetInit[0], a.offsetInit[1])
	a.SetScale(a.scaleInit[0], a.scaleInit[1])
	a.SetWindow(a.windowInit)
	a.SetVelocity(a.velocityInit[0], a.velocityInit[1])
	if a.palfx != nil {
		a.palfx.clear()
	}
	a.lastUpdateFrame = -1
	if a.anim != nil {
		a.anim.lastActionFrame = -1
	}
}

func (a *Anim) GetLength() int32 {
	if a == nil || a.anim == nil {
		return 0
	}
	return a.anim.GetLength()
}

type PreloadedAnims map[[2]int32]*Animation

func NewPreloadedAnims() PreloadedAnims {
	return PreloadedAnims(make(map[[2]int32]*Animation))
}

func (pa PreloadedAnims) get(grp, idx int32) *Animation {
	a := pa[[...]int32{grp, idx}]
	if a == nil {
		return nil
	}
	ret := &Animation{}
	*ret = *a
	return ret
}

func (pa PreloadedAnims) addAnim(anim *Animation, no int32) {
	pa[[...]int32{no, -1}] = anim
}

func (pa PreloadedAnims) addSprite(sff *Sff, grp, idx uint16) {
	if sff.GetSprite(grp, idx) == nil {
		return
	}
	anim := newAnimation(sff, &sff.palList)
	anim.mask = 0
	af := newAnimFrame()
	af.Group, af.Number = int32(grp), int32(idx)
	anim.frames = append(anim.frames, *af)
	pa[[...]int32{int32(grp), int32(idx)}] = anim
}

func (pa PreloadedAnims) updateSff(sff *Sff) {
	for _, v := range pa {
		v.sff = sff
		// Animations created from the temporary SFF keep their old palette pointer,
		// so it must be updated together with the SFF.
		v.palettedata = &sff.palList
	}
}
