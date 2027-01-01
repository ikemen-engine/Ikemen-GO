package main

import (
	"fmt"
	"math"
	"strings"

	mgl "github.com/go-gl/mathgl/mgl32"
)

// BGDef is essentially the screenpack version of stages
// TODO: We could probably merge them better with stages
type BGDef struct {
	def          string
	localcoord   [2]int32
	sff          *Sff
	animTable    AnimationTable
	bg           []*backGround
	bgc          []bgCtrl
	bga          bgAction
	time         int32
	resetbg      bool
	lastTick     int32
	localscl     float32
	scale        [2]float32
	stageprops   StageProps
	bgclearcolor [3]int32
	startlayer   int32
	model        *Model
	sceneNumber  int32
	fov          float32
	near         float32
	far          float32
	modelOffset  [3]float32
	modelRotate  [3]float32
	modelScale   [3]float32
	modelOnTop   bool
}

func newBGDef(def string) *BGDef {
	s := &BGDef{def: def, localcoord: [2]int32{320, 240}, resetbg: true, localscl: 1, scale: [2]float32{1, 1}, modelScale: [3]float32{1, 1, 1}}
	s.stageprops = newStageProps()
	s.lastTick = -1
	return s
}

func loadBGDef(sff *Sff, model *Model, def string, bgname string, startlayer int32) (*BGDef, error) {
	bgname = strings.ToLower(bgname)
	s := newBGDef(def)
	str, err := LoadText(def)
	if err != nil {
		return nil, err
	}
	lines, i := SplitAndTrim(str, "\n"), 0
	defmap := make(map[string][]IniSection)
	for i < len(lines) {
		is, name, _ := ReadIniSection(lines, &i)
		if i := strings.IndexAny(name, " \t"); i >= 0 {
			if name[:i] == bgname {
				defmap[bgname] = append(defmap[bgname], is)
			}
		} else {
			defmap[name] = append(defmap[name], is)
		}
	}
	if sec := defmap["info"]; len(sec) > 0 {
		sec[0].readI32ForStage("localcoord", &s.localcoord[0], &s.localcoord[1])
	}
	if sec := defmap[fmt.Sprintf("%sdef", bgname)]; len(sec) > 0 {
		sec[0].readI32ForStage("bgclearcolor", &s.bgclearcolor[0], &s.bgclearcolor[1], &s.bgclearcolor[2])
		if !sec[0].readI32ForStage("startlayer", &s.startlayer) {
			s.startlayer = startlayer
		}
		sec[0].ReadBool("modelontop", &s.modelOnTop)
		s.sceneNumber = -1
		sec[0].readI32ForStage("scenenumber", &s.sceneNumber)
		sec[0].readF32ForStage("fov", &s.fov)
		sec[0].readF32ForStage("near", &s.near)
		sec[0].readF32ForStage("far", &s.far)
		if offset := sec[0].readF32CsvForStage("modeloffset"); len(offset) == 3 {
			s.modelOffset = [3]float32{offset[0], offset[1], offset[2]}
		}
		if rotation := sec[0].readF32CsvForStage("modelrotate"); len(rotation) == 3 {
			// Input is assumed to be in degrees (0-360), so convert to radians (0-pi)
			s.modelRotate = [3]float32{rotation[0] * (math.Pi / 180), rotation[1] * (math.Pi / 180), rotation[2] * (math.Pi / 180)}
		}
		if scale := sec[0].readF32CsvForStage("modelscale"); len(scale) == 3 {
			s.modelScale = [3]float32{scale[0], scale[1], scale[2]}
		}
	}

	s.sff = sff
	s.model = model
	s.animTable = ReadAnimationTable(def, s.sff, &s.sff.palList, str, true)

	var bglink *backGround
	for _, bgsec := range defmap[bgname] {
		if len(s.bg) > 0 && s.bg[len(s.bg)-1].positionlink {
			bglink = s.bg[len(s.bg)-1]
		}
		bg, err := readBackGround(bgsec, bglink, s.sff, s.animTable, s.stageprops, def, s.startlayer)
		if err != nil {
			return nil, err
		}
		if bg.fLength <= 0 {
			// Default focal length, scaled to the localcoord
			// BGDef scales by localcoord height, so this does too
			bg.fLength = 512 * float32(s.localcoord[1]) / 240
		}
		s.bg = append(s.bg, bg)
	}
	bgcdef := *newBgCtrl()
	i = 0
	for i < len(lines) {
		is, name, _ := ReadIniSection(lines, &i)
		if len(name) > 0 && name[len(name)-1] == ' ' {
			name = name[:len(name)-1]
		}
		switch name {
		case bgname + "ctrldef":
			bgcdef.bg, bgcdef.looptime = nil, -1
			if ids := is.readI32CsvForStage("ctrlid"); len(ids) > 0 &&
				(len(ids) > 1 || ids[0] != -1) {
				uniqueIDs := make(map[int32]bool)
				for _, id := range ids {
					if uniqueIDs[id] {
						continue
					}
					bgcdef.bg = append(bgcdef.bg, s.getBg(id)...)
					uniqueIDs[id] = true
				}
			} else {
				bgcdef.bg = append(bgcdef.bg, s.bg...)
			}
			is.ReadI32("looptime", &bgcdef.looptime)
		case bgname + "ctrl":
			bgc := newBgCtrl()
			*bgc = bgcdef
			if ids := is.readI32CsvForStage("ctrlid"); len(ids) > 0 {
				bgc.bg = nil
				if len(ids) > 1 || ids[0] != -1 {
					uniqueIDs := make(map[int32]bool)
					for _, id := range ids {
						if uniqueIDs[id] {
							continue
						}
						bgc.bg = append(bgc.bg, s.getBg(id)...)
						uniqueIDs[id] = true
					}
				} else {
					bgc.bg = append(bgc.bg, s.bg...)
				}
			}
			bgc.read(is, len(s.bgc))
			s.bgc = append(s.bgc, *bgc)
		}
	}
	s.localscl = 240 / float32(s.localcoord[1])
	return s, nil
}

func (s *BGDef) getBg(id int32) (bg []*backGround) {
	if id >= 0 {
		for _, b := range s.bg {
			if b.id == id {
				bg = append(bg, b)
			}
		}
	}
	return
}

func (s *BGDef) runBgCtrl(bgc *bgCtrl) {
	switch bgc._type {
	case BT_Anim:
		animNo := bgc.v[0]
		for i := range bgc.bg {
			bgc.bg[i].changeAnim(animNo, s.animTable)
		}
	case BT_Visible:
		for i := range bgc.bg {
			bgc.bg[i].visible = bgc.v[0] != 0
		}
	case BT_Enable:
		for i := range bgc.bg {
			bgc.bg[i].enabled = bgc.v[0] != 0
		}
	case BT_PosSet:
		for i := range bgc.bg {
			if bgc.xEnable() {
				bgc.bg[i].bga.pos[0] = bgc.x
			}
			if bgc.yEnable() {
				bgc.bg[i].bga.pos[1] = bgc.y
			}
		}
		if bgc.positionlink {
			if bgc.xEnable() {
				s.bga.pos[0] = bgc.x
			}
			if bgc.yEnable() {
				s.bga.pos[1] = bgc.y
			}
		}
	case BT_PosAdd:
		for i := range bgc.bg {
			if bgc.xEnable() {
				bgc.bg[i].bga.pos[0] += bgc.x
			}
			if bgc.yEnable() {
				bgc.bg[i].bga.pos[1] += bgc.y
			}
		}
		if bgc.positionlink {
			if bgc.xEnable() {
				s.bga.pos[0] += bgc.x
			}
			if bgc.yEnable() {
				s.bga.pos[1] += bgc.y
			}
		}
	case BT_SinX, BT_SinY:
		ii := Btoi(bgc._type == BT_SinY)
		if bgc.v[0] == 0 {
			bgc.v[1] = 0
		}
		a := float32(bgc.v[2]) / 360
		st := int32((a - float32(int32(a))) * float32(bgc.v[1]))
		if st < 0 {
			st += Abs(bgc.v[1])
		}
		for i := range bgc.bg {
			bgc.bg[i].bga.radius[ii] = bgc.x
			bgc.bg[i].bga.sinlooptime[ii] = bgc.v[1]
			bgc.bg[i].bga.sintime[ii] = st
		}
		if bgc.positionlink {
			s.bga.radius[ii] = bgc.x
			s.bga.sinlooptime[ii] = bgc.v[1]
			s.bga.sintime[ii] = st
		}
	case BT_VelSet:
		for i := range bgc.bg {
			if bgc.xEnable() {
				bgc.bg[i].bga.vel[0] = bgc.x
			}
			if bgc.yEnable() {
				bgc.bg[i].bga.vel[1] = bgc.y
			}
		}
		if bgc.positionlink {
			if bgc.xEnable() {
				s.bga.vel[0] = bgc.x
			}
			if bgc.yEnable() {
				s.bga.vel[1] = bgc.y
			}
		}
	case BT_VelAdd:
		for i := range bgc.bg {
			if bgc.xEnable() {
				bgc.bg[i].bga.vel[0] += bgc.x
			}
			if bgc.yEnable() {
				bgc.bg[i].bga.vel[1] += bgc.y
			}
		}
		if bgc.positionlink {
			if bgc.xEnable() {
				s.bga.vel[0] += bgc.x
			}
			if bgc.yEnable() {
				s.bga.vel[1] += bgc.y
			}
		}
	}
}

func (s *BGDef) action() {
	// TODO: We could merge stage and motif BGCtrl's further. A lot of it is the same
	for i := range s.bgc {
		bgc := &s.bgc[i]
		if bgc.starttime < 0 || (bgc.looptime >= 0 && bgc.starttime >= bgc.looptime) {
			continue
		}

		if bgc.looptime > 0 && bgc.endtime > bgc.looptime {
			bgc.endtime = bgc.looptime
		}

		active := false
		if s.time >= bgc.starttime {
			if bgc.looptime > 0 {
				duration := bgc.endtime - bgc.starttime
				if (s.time-bgc.starttime)%bgc.looptime <= duration {
					active = true
				}
			} else {
				if s.time <= bgc.endtime {
					active = true
				}
			}
		}

		if active {
			s.runBgCtrl(bgc)
		}
	}

	// After BGCtrl mutates states, align video play/pause to "active"
	for i := range s.bg {
		if s.bg[i].video != nil {
			// Apply visibility first to avoid initial audio blip at t=0 when Visible=0.
			s.bg[i].video.SetVisible(s.bg[i].visible)
			s.bg[i].video.SetPlaying(s.bg[i].enabled)
		}
	}

	s.bga.action(true)
	if s.model != nil {
		s.model.step()
	}

	// Global time must be incremented after updating BGCtrl
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2656
	s.time++

	link := 0
	for i, b := range s.bg {
		s.bg[i].bga.action(b.enabled)
		if i > 0 && b.positionlink {
			s.bg[i].bga.offset[0] += s.bg[link].bga.sinoffset[0]
			s.bg[i].bga.offset[1] += s.bg[link].bga.sinoffset[1]
		} else {
			link = i
		}
		if b.enabled {
			s.bg[i].anim.Action()
		}
	}
}

func (s *BGDef) step() {
	if s.lastTick == sys.uiFrameCounter {
		return
	}
	s.action()
	if s.model != nil {
		s.model.calculateTextureTransform()
	}
	s.lastTick = sys.uiFrameCounter
}

func (s *BGDef) Draw(layer int32, x, y, scl float32) {
	s.draw(layer, x, y, scl, nil)
}

// An optional outer transform places a complete 2D background at a match origin.
type bgDrawTransform struct {
	space  Space
	offset [2]float32
	scale  [2]float32
}

func (t *bgDrawTransform) window(window [4]int32, localScl [2]float32) [4]int32 {
	clip, _ := sys.fightDrawClip()
	if window == [4]int32{} {
		return clip
	}
	var corners [4]float32
	for i := range corners {
		axis := i % 2
		corners[i] = float32(window[i])*localScl[axis]*t.scale[axis] + t.offset[axis]
	}
	x1, x2 := Min(corners[0], corners[2]), Max(corners[0], corners[2])
	y1, y2 := Min(corners[1], corners[3]), Max(corners[1], corners[3])
	x := x1 * sys.widthScale
	y := y1 * sys.heightScale
	return intersectRect([4]int32{
		int32(x), int32(y),
		int32((x2-x1)*sys.widthScale + 0.5),
		int32((y2-y1)*sys.heightScale + 0.5),
	}, clip)
}

func (s *BGDef) draw(layer int32, x, y, scl float32, transform *bgDrawTransform) {
	// Drawing is allowed at video rate, while BG state advances at UI rate.
	// In-match storyboards advance explicitly, including their pause handling.
	if transform == nil {
		s.step()
	}

	if !s.modelOnTop {
		s.drawModel(layer)
	}

	pos := [2]float32{x, y}
	for _, b := range s.bg {
		if b.layerno == layer && b.visible && b.enabled && (b.anim.spr != nil || b._type == BG_Video) {
			if transform != nil && transform.space != Space_motif {
				// Camera movement belongs to the whole instance, not individual BG deltas.
				b.drawTransformed([2]float32{}, 1, 2*sys.cam.halfWidth/float32(s.localcoord[0]), 1, s.scale, 0, false, [4]int32{}, transform)
			} else {
				b.drawTransformed(pos, scl, s.localscl, 1, s.scale, 0, false, [4]int32{}, transform)
			}
		}
	}
	if s.modelOnTop {
		s.drawModel(layer)
	}
}

func (s *BGDef) drawModel(layer int32) {
	if s.model != nil && s.sceneNumber >= 0 && gfx.IsModelEnabled() {
		drawFOV := s.fov * math.Pi / 180
		outlineConst := float32(0.003 * math.Tan(float64(drawFOV)))
		proj := gfx.PerspectiveProjectionMatrix(drawFOV, float32(sys.scrrect[2])/float32(sys.scrrect[3]), s.near, s.far)
		view := mgl.Translate3D(s.modelOffset[0], s.modelOffset[1], s.modelOffset[2])
		view = view.Mul4(mgl.HomogRotate3DX(s.modelRotate[0]))
		view = view.Mul4(mgl.HomogRotate3DY(s.modelRotate[1]))
		view = view.Mul4(mgl.HomogRotate3DZ(s.modelRotate[2]))
		view = view.Mul4(mgl.Scale3D(s.modelScale[0], s.modelScale[1], s.modelScale[2]))
		s.model.draw(1, int(s.sceneNumber), int(layer), 0, s.modelOffset, proj, view, proj.Mul4(view), outlineConst)
	}
}

func (s *BGDef) Reset() {
	s.bga.clear()
	for i := range s.bg {
		s.bg[i].reset()
		if s.bg[i].video != nil {
			s.bg[i].video.SetPlaying(false)
			s.bg[i].video.Reset()
		}
	}
	s.time = 0
	s.lastTick = -1
}
