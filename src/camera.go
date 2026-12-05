package main

import "math"

type stageCamera struct {
	startx                  int32
	starty                  int32
	boundleft               int32
	boundright              int32
	boundhigh               int32
	boundlow                int32
	zboundtop               int32
	zboundbot               int32
	verticalfollow          float32
	floortension            int32
	tensionhigh             int32
	tensionlow              int32
	lowestcap               bool
	tension                 int32
	ztension                int32
	tensionvel              float32
	ztensionvel             float32
	overdrawhigh            int32 // TODO: left and right, probably. Because EnvShake has angles now
	overdrawlow             int32
	cuthigh                 int32
	cutlow                  int32
	localcoord              [2]int32
	localscl                float32
	zoffset                 int32
	ztopscale               float32
	zbotscale               float32
	depthtoscreen           float32
	topz                    float32
	botz                    float32
	startzoom               float32
	zoomin                  float32
	zoomout                 float32
	ytensionenable          bool
	autocenter              bool
	zautocenter             bool
	zoomanchor              bool
	boundhighzoomdelta      float32
	verticalfollowzoomdelta float32
	zoomindelay             float32
	zoominspeed             float32
	zoomoutspeed            float32
	yscrollspeed            float32
	fov                     float32
	yshift                  float32
	far                     float32
	near                    float32
	aspectcorrection        float32
	maxRight                float32
	minLeft                 float32
	autoZoom                bool
}

func newStageCamera() *stageCamera {
	return &stageCamera{
		localcoord:     [2]int32{320, 240},
		localscl:       sys.gameWidth / 320,
		verticalfollow: 0.2,
		ytensionenable: false,
		tensionhigh:    0,
		ztensionvel:    1, tensionlow: 0,
		tension:    50,
		tensionvel: 1,
		cuthigh:    0, cutlow: math.MinInt32,
		startzoom: 1, zoomout: 1, zoomin: 1,
		zoomindelay: 0, zoominspeed: 1, zoomoutspeed: 1,
		topz: 0, botz: 0, ztopscale: 1, zbotscale: 1, depthtoscreen: 1,
		fov: 40, yshift: 0, far: 10000, near: 0.1,
		yscrollspeed:            1,
		boundhighzoomdelta:      0,
		verticalfollowzoomdelta: 0,
	}
}

type CameraView int

const (
	Fighting_View CameraView = iota
	Follow_View
	Free_View
)

// Stage camera settings and calculated bounds shared by both framing states
type cameraSetup struct {
	stageCamera
	XMin, XMax, MinScale            float32
	boundL, boundR, boundH, boundLo float32
	halfWidth, ExtraBoundH          float32
}

// Reset tracking and smoothing when ModifyStageVar changes the camera settings
type framingHistory struct {
	zoomindelaytime      float32
	zoomanchorcorrection float32
	ywithoutbound        float32
	zwithoutbound        float32 // Y offset from depth in world units, before camera scale
	highest              float32
	prevHighest          float32
	zfrontest            float32
	prevZfrontest        float32
	zbackest             float32
	prevZbackest         float32
	lowest               float32
	prevLowest           float32
	leftest              float32
	prevLeftest          float32
	rightest             float32
	prevRightest         float32
	leftestvel           float32
	rightestvel          float32
	skipSmoothing        bool
}

type framingState struct {
	framingHistory
	Pos                  [2]float32
	Scale, zoff          float32
	framing, prevFraming yzFraming
	bodyBounds           bodyBounds
}

// Shared camera setup and the framing state being advanced
type fightFraming struct {
	*cameraSetup
	*framingState
	previous *bodyBounds // Bodies visible before movement, used during the ground step
}

type Camera struct {
	cameraSetup
	framingState
	View                         CameraView
	ScreenPos, Offset            [2]float32
	FollowChar                   *Char
	LegacyZoomMin, LegacyZoomMax float32
}

func (c *Camera) fightView() fightFraming {
	return fightFraming{cameraSetup: &c.cameraSetup, framingState: &c.framingState}
}

func (s *System) groundView() fightFraming {
	return fightFraming{cameraSetup: &s.cam.cameraSetup, framingState: &s.zScreen.ground}
}

// Camera framing from character height and depth
type yzFraming struct {
	highest, lowest float32
	valid           bool
	moveY, moveZ    bool
}

// Standing and airborne Y extents of the tracked bodies for this tick
type bodyBounds struct {
	top, bottom             float32
	valid                   bool
	visualTop, visualBottom float32
}

func newCamera() *Camera {
	return &Camera{
		View:          Fighting_View,
		LegacyZoomMin: 5.0 / 8.0,
		LegacyZoomMax: 1,
	}
}

func (c *Camera) Reset() {
	if c.stageCamera.autoZoom {
		c.boundL = float32(c.boundleft-c.startx) * c.localscl
		c.boundR = float32(c.boundright-c.startx) * c.localscl
	} else {
		//MUGEN1.1zoom
		c.boundL = float32(c.boundleft-c.startx)*c.localscl - ((1-c.zoomout)*100*c.zoomout)*(1/c.zoomout)*(1/c.zoomout)*1.6*(float32(sys.gameWidth)/320)
		c.boundR = float32(c.boundright-c.startx)*c.localscl + ((1-c.zoomout)*100*c.zoomout)*(1/c.zoomout)*(1/c.zoomout)*1.6*(float32(sys.gameWidth)/320)
	}

	c.halfWidth = float32(sys.gameWidth) / 2
	c.XMin = c.boundL - c.halfWidth/c.BaseScale()
	c.XMax = c.boundR + c.halfWidth/c.BaseScale()
	c.aspectcorrection = 0
	c.zoomanchorcorrection = 0
	c.zoomin = Max(c.zoomin, c.zoomout)
	if c.cutlow == math.MinInt32 {
		c.cutlow = int32(float32(c.localcoord[1]-c.zoffset) - float32(c.localcoord[1])*0.05)
	}
	if float32(c.localcoord[1])*c.localscl-float32(sys.gameHeight) < 0 {
		c.aspectcorrection = Min(0, (float32(c.localcoord[1])*c.localscl-float32(sys.gameHeight))+Min((float32(sys.gameHeight)-float32(c.localcoord[1])*c.localscl)/2, float32(c.overdrawlow)*c.localscl))
	} else if float32(c.localcoord[1])*c.localscl-float32(sys.gameHeight) > 0 {
		if c.cuthigh+c.cutlow <= 0 {
			c.aspectcorrection = float32(Ceil(float32(c.localcoord[1])*c.localscl)) - sys.gameHeight
		} else {
			diff := float32(Ceil(float32(c.localcoord[1])*c.localscl)) - sys.gameHeight
			tmp := float32(Ceil(float32(c.cuthigh)*c.localscl)) * diff / float32((Ceil(float32(c.cuthigh)*c.localscl) + Ceil(float32(c.cutlow)*c.localscl)))
			if diff-tmp <= float32(c.cutlow) {
				c.aspectcorrection = float32(tmp)
			} else {
				c.aspectcorrection = float32(diff - float32(Ceil(float32(c.cutlow)*c.localscl)))
			}
		}

	}
	c.boundH = float32(c.boundhigh) * c.localscl
	c.boundLo = float32(Max(c.boundhigh, c.boundlow)) * c.localscl
	c.boundlow = Max(c.boundhigh, c.boundlow)
	c.tensionvel = Max(Min(c.tensionvel, 20), 0)
	c.ztensionvel = Max(Min(c.ztensionvel, 20), 0)
	if c.verticalfollow < 0 {
		c.ytensionenable = true
	}
	xminscl := float32(sys.gameWidth) / (float32(sys.gameWidth) - c.boundL + c.boundR)

	if c.stageCamera.autoZoom {
		var boundH float32

		if c.stageCamera.verticalfollow > 0 {
			stageHeightScaled := float32(c.localcoord[1]) * c.localscl
			boundH = Min(0, float32(c.boundhigh)*c.localscl+float32(sys.gameHeight)+c.aspectcorrection-stageHeightScaled)
		} else {
			boundH = 0
		}
		if c.boundhigh > 0 {
			boundH += float32(c.boundhigh) * c.localscl
		}
		yminscl := float32(sys.gameHeight) / (240 - Min(0, boundH))
		c.MinScale = Max(c.zoomout, Min(c.zoomin, Max(xminscl, yminscl)))
		c.maxRight = float32(c.boundright)*c.localscl + c.halfWidth
		c.minLeft = float32(c.boundleft)*c.localscl - c.halfWidth
		c.zoomout = c.MinScale
		c.ExtraBoundH = ((1 - c.zoomout) * 100) * (1 / c.zoomout) * 2.2 * (float32(sys.gameHeight) / 240)
		c.boundhigh = c.boundhigh + int32(c.ExtraBoundH/c.localscl)
	} else {
		c.MinScale = Max(c.zoomout, Min(c.zoomin, xminscl))
		c.maxRight = float32(c.boundright)*c.localscl + c.halfWidth/c.zoomout
		c.minLeft = float32(c.boundleft)*c.localscl - c.halfWidth/c.zoomout
	}
}

func (c *Camera) Init() {
	c.Reset()
	c.View = Fighting_View
	c.Scale = c.startzoom
	c.Pos[0] = float32(c.startx) * c.localscl
	c.Pos[1] = float32(c.starty) * c.localscl
	c.ywithoutbound = c.Pos[1]
	c.zwithoutbound = 0
	c.framing, c.prevFraming = yzFraming{}, yzFraming{}
	c.bodyBounds = bodyBounds{}
	c.zoomindelaytime = c.zoomindelay

	// We want the camera to just snap to place the first time it moves
	c.skipSmoothing = true

	// Set screen position immediately so that char triggers and postype will be correct in the first frame of the round
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3600
	c.Update(c.Scale/c.BaseScale(), c.Pos[0], c.Pos[1])
}

func (c *framingState) ResetTracking() {
	c.framing = yzFraming{}
	c.bodyBounds = bodyBounds{}
	c.leftest = math.MaxFloat32
	c.rightest = -math.MaxFloat32
	c.highest = math.MaxFloat32
	c.lowest = -math.MaxFloat32
	c.zfrontest = math.MaxFloat32
	c.zbackest = -math.MaxFloat32
	c.leftestvel = 0
	c.rightestvel = 0
}

func (c *Camera) setScreenPos(x, y, scl float32) {
	for i := 0; i < 2; i++ {
		c.Offset[i] = sys.stage.bga.offset[i] * sys.stage.localscl * scl
	}
	c.ScreenPos[0] = x - c.halfWidth/c.Scale - c.Offset[0]
	c.ScreenPos[1] = y - (c.GroundLevel()-float32(sys.gameHeight-240)*scl)/c.Scale - c.Offset[1]
	c.Pos[0] = x
	c.Pos[1] = y
}

// Use last known good positions if the current ones are invalid
// Mugen does not do this. Instead, if either axis is not updated (if no character has movecamera) the camera does not move at all
func (c *framingState) SaveRestoreTracking() {
	if c.highest == math.MaxFloat32 {
		c.highest = c.prevHighest
	} else {
		c.prevHighest = c.highest
	}

	if c.lowest == -math.MaxFloat32 {
		c.lowest = c.prevLowest
	} else {
		c.prevLowest = c.lowest
	}

	if c.leftest == math.MaxFloat32 {
		c.leftest = c.prevLeftest
	} else {
		c.prevLeftest = c.leftest
	}

	if c.rightest == -math.MaxFloat32 {
		c.rightest = c.prevRightest
	} else {
		c.prevRightest = c.rightest
	}

	if c.zfrontest == math.MaxFloat32 {
		c.zfrontest = c.prevZfrontest
	} else {
		c.prevZfrontest = c.zfrontest
	}
	if c.zbackest == -math.MaxFloat32 {
		c.zbackest = c.prevZbackest
	} else {
		c.prevZbackest = c.zbackest
	}
	if c.framing.valid {
		c.prevFraming = c.framing
	} else {
		c.framing = c.prevFraming
	}
}

func (c *framingState) trackYZFraming(y float32, moveY, moveZ bool) {
	if math.IsNaN(float64(y)) || math.IsInf(float64(y), 0) {
		return
	}
	if !c.framing.valid {
		c.framing.highest, c.framing.lowest = y, y
		c.framing.valid = true
	} else {
		c.framing.highest = Min(c.framing.highest, y)
		c.framing.lowest = Max(c.framing.lowest, y)
	}
	c.framing.moveY = c.framing.moveY || moveY
	c.framing.moveZ = c.framing.moveZ || moveZ
}

func (c *Camera) Update(scl, x, y float32) {
	c.fightView().updateScale(scl)
	c.setScreenPos(x, y, scl)
}

func (c fightFraming) updateScale(scl float32) {
	c.Scale = c.BaseScale() * scl
	c.zoff = float32(c.zoffset) * c.localscl
	if sys.stage.stageCamera.zoomanchor {
		c.zoomanchorcorrection = (c.zoff - c.aspectcorrection) - c.groundLevelAt(scl)
	}
}

func (c *cameraSetup) ScaleBound(scl, sclmul float32) float32 {
	if c.zoomEnabled() {
		if sys.debugPaused() {
			sclmul = 1
		} else if sys.turbo < 1 {
			sclmul = Pow(sclmul, sys.turbo)
		}
		return Max(c.MinScale, Min(c.zoomin, scl*sclmul))
	}
	return 1
}

// Area the stage camera can ever show, at its widest zoom. For Zoom stageBound parameter
// Top assumes boundhighzoomdelta = 1, which keeps the top edge fixed at the zoomout view
func (c *Camera) StageViewArea() (left, right, top, bottom float32) {
	minScl, outScl := float32(1), float32(1)
	if c.zoomEnabled() {
		minScl, outScl = c.MinScale, c.zoomout
	}
	above := c.GroundLevel()
	below := float32(sys.gameHeight) - above
	left, right = c.minLeft, c.maxRight
	zTop, zBottom := c.zCameraOffsetBounds()
	top = float32(c.boundhigh)*c.localscl - above/outScl + zTop
	bottom = float32(c.boundlow)*c.localscl + below/minScl + zBottom
	return
}

func (c *cameraSetup) zCameraOffsetBounds() (top, bottom float32) {
	zScale := c.localscl * c.depthtoscreen * c.BaseScale()
	zTop := float32(c.zboundtop) * zScale
	zBottom := float32(c.zboundbot) * zScale
	return Min(zTop, zBottom), Max(zTop, zBottom)
}

func (c *cameraSetup) XBound(scl, x float32) float32 {
	return Clamp(x, c.minLeft+c.halfWidth/scl, c.maxRight-c.halfWidth/scl)
}

// Lowest scale whose view still fits inside the stage view area
func (c *Camera) MinZoomScale() float32 {
	left, right, top, bottom := c.StageViewArea()
	return Max(float32(sys.gameWidth)/(right-left), float32(sys.gameHeight)/(bottom-top))
}

func (c fightFraming) yzFramingBounds() (top, bottom float32) {
	top, bottom = c.framing.highest, c.framing.lowest
	if c.lowestcap {
		floorCap := float32(c.boundhigh)*c.localscl - (float32(sys.gameHeight)-c.GroundLevel()-float32(c.tensionlow))/c.zoomout
		bottom = Max(bottom, (floorCap+c.zwithoutbound)*c.BaseScale())
	}
	// Limit the two depth margins to the distance between the players on Z
	halfDepth := Max(0, c.zbackest-c.zfrontest) / 2
	zMargin := Min(halfDepth, Max(0, float32(c.ztension)*c.localscl)) * Abs(c.depthtoscreen) * c.BaseScale()
	top -= float32(c.tensionhigh)*c.localscl + zMargin
	bottom += float32(c.tensionlow)*c.localscl + zMargin
	if c.bodyBounds.valid {
		tm, bm := sys.zScreenMargins()
		top, bottom = Min(top, c.bodyBounds.visualTop-tm), Max(bottom, c.bodyBounds.visualBottom+bm)
	}
	return top, bottom
}

func (c fightFraming) yzFramingScale() float32 {
	top, bottom := c.yzFramingBounds()
	span := Max(0, bottom-top)
	if span == 0 {
		return c.zoomin
	}
	return Clamp(float32(sys.gameHeight)/span, c.zoomout, c.zoomin)
}

// Adjust Z first to preserve the camera's Y target when possible
func (c fightFraming) fitYZTarget(y, z, scale float32) (float32, float32) {
	baseScale := c.BaseScale()
	top, bottom := c.yzFramingBounds()
	minCamera := bottom - (float32(sys.gameHeight)-c.GroundLevel())/scale
	maxCamera := top + c.GroundLevel()/scale
	boundedY := c.boundY(y, scale) / scale
	target := boundedY + z*baseScale
	target = Clamp(target, Min(minCamera, maxCamera), Max(minCamera, maxCamera))
	// Limit the vertical tension target to keep grounded players within the screen margins
	if body := c.zScreenBodyBounds(); body.valid && c.highest == 0 && c.lowest == 0 {
		lo, hi := c.zScreenViewRange(body, scale)
		if lo <= hi {
			target = Clamp(target, lo, hi)
		}
	}

	minY := c.boundY(-math.MaxFloat32, scale) / scale
	maxY := c.boundY(math.MaxFloat32, scale) / scale
	minZ, maxZ := c.zCameraOffsetBounds()
	if !c.framing.moveY {
		minY, maxY = boundedY, boundedY
	}
	if !c.framing.moveZ {
		minZ, maxZ = z*baseScale, z*baseScale
	}
	target = Clamp(target, minY+minZ, maxY+maxZ)
	newZ := Clamp(target-boundedY, minZ, maxZ)
	newY := Clamp(target-newZ, minY, maxY)
	if Abs(newY-boundedY) > 1e-5 {
		y = newY
	}
	return y, newZ / baseScale
}

func (c *Camera) YBound(scl, y float32) float32 {
	_, _, top, bottom := c.StageViewArea()
	above := c.GroundLevel()
	below := float32(sys.gameHeight) - above
	return Clamp(y, top+above/scl, bottom-below/scl)
}

func (c *cameraSetup) BaseScale() float32 {
	// Camera calculations divide by the base scale
	if c.ztopscale <= 0 || !IsFinite(c.ztopscale) {
		return 1
	}
	return c.ztopscale
}

func (c *Camera) GroundLevel() float32 { return c.fightView().GroundLevel() }

func (c fightFraming) GroundLevel() float32 {
	return c.zoff - c.aspectcorrection - c.zoomanchorcorrection
}

// Screen Y coordinate of the ground line at the given zoom scale
func (c fightFraming) groundLevelAt(scale float32) float32 {
	if sys.stage.stageCamera.zoomanchor {
		return sys.gameHeight - (sys.gameHeight-c.zoff+c.aspectcorrection)*scale
	}
	return c.zoff - c.aspectcorrection
}

func (c *Camera) action(x, y, scale float32, pause bool) (newX, newY, newScale float32) {
	if c.View == Fighting_View {
		return c.fightView().advance(x, y, scale)
	}
	// Default to no change
	newX = x
	newY = y
	newScale = scale

	if sys.gsf(GSF_camerafreeze) {
		return
	}

	if !sys.debugPaused() {
		newY = y / scale
		switch c.View {
		case Follow_View:
			newX = c.FollowChar.pos[0]
			newY = c.FollowChar.pos[1] * Pow(c.verticalfollow, Min(1, 1/Pow(c.Scale, 4)))
			newScale = 1
		case Free_View:
			newX = c.Pos[0]
			newY = c.Pos[1]
			c.ywithoutbound = newY
			newScale = 1
		}
	}

	c.skipSmoothing = false
	return
}

// Advance framing from the tracked extents. Ground tracking supplies zero jump height.
func (c fightFraming) advance(x, y, scale float32) (newX, newY, newScale float32) {
	if sys.gsf(GSF_camerafreeze) {
		return x, y, scale
	}
	if sys.debugPaused() {
		c.skipSmoothing = false
		return x, y, scale
	}
	c.SaveRestoreTracking()
	useYZFraming := c.ytensionenable && sys.zEnabled() && c.framing.valid
	// Keep the previous Y separate from Z while following jumps and smoothing.
	oldY := y/scale - c.zwithoutbound*c.BaseScale()
	newY = oldY

	if c.lowestcap {
		c.lowest = Max(c.lowest, float32(c.boundhigh)*c.localscl-(float32(sys.gameHeight)-c.GroundLevel()-float32(c.tensionlow))/c.zoomout)
	}

	tension := Max(0, float32(c.tension)*c.localscl)
	oldLeft, oldRight := x-c.halfWidth/scale, x+c.halfWidth/scale
	targetLeft, targetRight := oldLeft, oldRight

	if c.autocenter {
		targetLeft = Min(Max((c.leftest+c.rightest)/2-c.halfWidth/scale, c.minLeft), c.maxRight-2*c.halfWidth/scale)
		targetRight = targetLeft + 2*c.halfWidth/scale
	}

	// Adjust target edges when characters exceed tension zones
	if c.leftest < targetLeft+tension {
		diff := targetLeft - Max(c.leftest-tension, c.minLeft)
		targetLeft = Max(c.leftest-tension, c.minLeft)
		targetRight = Max(oldRight-diff, Min(c.rightest+tension, c.maxRight))
	} else if c.rightest > targetRight-tension {
		diff := targetRight - Min(c.rightest+tension, c.maxRight)
		targetRight = Min(c.rightest+tension, c.maxRight)
		targetLeft = Min(oldLeft-diff, Max(c.leftest-tension, c.minLeft))
	}

	if c.halfWidth*2/(targetRight-targetLeft) < c.zoomout {
		rLeft := Max(targetLeft+tension-c.leftest, 0)
		rRight := Max(c.rightest-(targetRight-tension), 0)
		diff := 2 * ((targetRight-targetLeft)/2 - c.halfWidth/c.zoomout)
		if rLeft > rRight {
			diff2 := rLeft - rRight
			targetRight -= Min(diff2, diff)
			diff -= Min(diff2, diff)
		} else if rRight > rLeft {
			diff2 := rRight - rLeft
			targetLeft += Min(diff2, diff)
			diff -= Min(diff2, diff)
		}
		targetLeft += diff / 2
		targetRight -= diff / 2
		if c.leftest-targetLeft < float32(sys.stage.screenleft)*c.localscl {
			diff := Min(float32(sys.stage.screenleft)*c.localscl-(c.leftest-targetLeft), targetLeft-c.minLeft)
			if targetRight-c.rightest < float32(sys.stage.screenright)*c.localscl {
				diff2 := Min(float32(sys.stage.screenright)*c.localscl-(targetRight-c.rightest), c.maxRight-targetRight)
				//diff = diff + (Min(float32(sys.stage.screenright)*c.localscl-(targetRight-c.rightest), c.maxRight-targetRight)-diff)/2
				diff = diff - diff2
			}
			targetLeft -= diff
			targetRight -= diff
		} else if targetRight-c.rightest < float32(sys.stage.screenright)*c.localscl {
			diff := Min(float32(sys.stage.screenright)*c.localscl-(targetRight-c.rightest), c.maxRight-targetRight)
			targetLeft += diff
			targetRight += diff
		}
	}

	maxScale := c.zoomin
	if c.ytensionenable {
		if useYZFraming {
			maxScale = Min(c.yzFramingScale(), maxScale)
		} else {
			maxScale = Min(Max(float32(sys.gameHeight)/((c.lowest+float32(c.tensionlow)*c.localscl)-(c.highest-float32(c.tensionhigh)*c.localscl)), c.zoomout), maxScale)
		}
	}

	if c.halfWidth*2/(targetRight-targetLeft) < maxScale {
		if c.zoomindelaytime > 0 {
			c.zoomindelaytime -= 1
		} else {
			diffLeft := Max(c.leftest-tension-targetLeft, 0)
			if diffLeft < 0 {
				diffLeft = 0
			}
			diffRight := Min(c.rightest+tension-targetRight, 0)
			if diffRight > 0 {
				diffRight = 0
			}
			if c.halfWidth*2/((targetRight+diffRight)-(targetLeft+diffLeft)) > maxScale {
				tmp := diffLeft / (diffLeft - diffRight) * ((targetRight + diffRight) - (targetLeft + diffLeft) - c.halfWidth*2/maxScale)
				tmp2 := diffRight / (diffLeft - diffRight) * ((targetRight + diffRight) - (targetLeft + diffLeft) - c.halfWidth*2/maxScale)
				diffLeft += tmp
				diffRight += tmp2
			}
			if c.halfWidth*2/((targetRight+diffRight)-(targetLeft+diffLeft)) > scale {
				targetLeft += diffLeft
				targetRight += diffRight
			} else {
				c.zoomindelaytime = c.zoomindelay
			}
		}
	} else {
		c.zoomindelaytime = c.zoomindelay
	}

	targetX := (targetLeft + targetRight) / 2
	targetScale := Min(c.halfWidth*2/(targetRight-targetLeft), maxScale)

	// Calculate the Z camera offset from the tracked Z positions
	ztension := Max(0, float32(c.ztension)*c.localscl)
	zTop := sys.zmin + ztension
	zBottom := sys.zmax - ztension
	// Character tracking already converted Z to world units.
	zFront := c.zfrontest
	zBack := c.zbackest
	botBound := zBack - zBottom
	topBound := zFront - zTop

	var zCameraOffset float32
	base := float32(0)
	if c.depthtoscreen != 0 {
		offset := c.zwithoutbound
		// A jump can shift the combined view while the ground camera stays still
		if c.previous == nil && sys.zScreen.ready {
			offset = sys.zScreen.ground.zwithoutbound
		}
		base = offset / c.depthtoscreen
	}
	if c.zautocenter {
		base = (zFront + zBack) / 2
	}
	if botBound <= topBound {
		zCameraOffset = Clamp(base, botBound, topBound)
	} else {
		zCameraOffset = (botBound + topBound) / 2
	}

	// Limit Z camera offset to the configured bounds
	zCameraOffset = Max(zCameraOffset, float32(c.zboundtop)*c.localscl)
	zCameraOffset = Min(zCameraOffset, float32(c.zboundbot)*c.localscl)
	zCameraOffset *= c.depthtoscreen

	if !c.ytensionenable {
		ywithoutbound := c.ywithoutbound
		verticalfollow := Max(c.verticalfollow, 0.0) + (targetScale-c.zoomout)*Max(c.verticalfollowzoomdelta, 0.0)
		targetY := (c.highest + float32(c.floortension)*c.localscl) * verticalfollow

		if c.skipSmoothing {
			ywithoutbound = targetY
			newY = ywithoutbound
		} else {
			for i := 0; i < 3; i++ {
				ywithoutbound = ywithoutbound*.85 + targetY*.15
				if Abs(targetY-ywithoutbound)*sys.heightScale < 1 {
					ywithoutbound = targetY
				}
				if Abs(newY-ywithoutbound) < float32(sys.gameWidth)/320*5.5 {
					newY = ywithoutbound
				} else {
					if newY > ywithoutbound {
						newY -= float32(sys.gameWidth) / 320 * 0.5
						newY -= (newY - ywithoutbound) * verticalfollow / 10
					} else {
						newY += float32(sys.gameWidth) / 320 * 0.5
						newY += (ywithoutbound - newY) * verticalfollow / 10
					}
				}
			}
		}
		c.ywithoutbound = ywithoutbound
	} else {
		// Account for the Z range when calculating the target scale
		zSoft := c.zoomin
		if ztension > 0 {
			t := Clamp((Max(0, botBound-topBound))/(2*ztension), 0, 1)
			zSoft = c.zoomin + (c.zoomout-c.zoomin)*t
		}
		if !useYZFraming {
			zSpan := (zBack - zFront + 2*ztension) * c.depthtoscreen
			zFit := Max(Min(float32(sys.gameHeight)/zSpan, c.zoomin), c.zoomout)
			zSoft = Min(zFit, zSoft)
		}
		targetScale = Min(targetScale, zSoft)
		targetX = Min(Max(targetX, float32(c.boundleft)*c.localscl-c.halfWidth*(1/c.zoomout-1/targetScale)), float32(c.boundright)*c.localscl+c.halfWidth*(1/c.zoomout-1/targetScale))
		targetLeft = targetX - c.halfWidth/targetScale
		targetRight = targetX + c.halfWidth/targetScale

		newY = c.ywithoutbound
		targetY := c.GroundLevel()/targetScale + (c.highest - float32(c.tensionhigh)*c.localscl)
		// With fixed Z, walking in depth must not borrow the Y travel reserved for jumps
		if useYZFraming && c.zboundtop != c.zboundbot {
			targetY, zCameraOffset = c.fitYZTarget(targetY, zCameraOffset, targetScale)
		}

		if c.skipSmoothing {
			newY = targetY
		} else {
			diff := float32(sys.gameWidth) / 320 * 2.5
			for i := 0; i < 3; i++ {
				newY = (newY + targetY) * .5
				if Abs(targetY-newY) < diff {
					newY = targetY
					break
				} else if targetY-newY > diff {
					newY = newY + diff
				} else {
					newY = newY - diff
				}
			}
		}
		c.ywithoutbound = newY
	}

	// Apply tension smoothing to X position
	newLeft, newRight := oldLeft, oldRight
	logicScale := 60.0 / float32(sys.gameLogicSpeed())

	// Char velocity is per logic tick, so scale it to one rendered frame
	// Otherwise the camera outruns the chars during KO slowdown and moves in bursts
	velScale := Min(sys.turbo, 1)
	if sys.cameraPerTick() {
		velScale = 1
	}
	leftestvel := c.leftestvel * velScale
	rightestvel := c.rightestvel * velScale

	if c.skipSmoothing {
		newLeft, newRight = targetLeft, targetRight
	} else {
		diff := float32(sys.gameWidth) / 3200
		for i := 0; i < 3; i++ {
			newLeft = newLeft + (targetLeft-newLeft)*0.05*logicScale*c.tensionvel
			newRight = newRight + (targetRight-newRight)*0.05*logicScale*c.tensionvel
			diffLeft := targetLeft - newLeft
			diffRight := targetRight - newRight

			if Abs(diffLeft) <= diff*logicScale*c.tensionvel {
				newLeft = targetLeft
			} else if diffLeft > 0 {
				newLeft += diff * logicScale * c.tensionvel
			} else {
				newLeft -= diff * logicScale * c.tensionvel
			}
			if newLeft-oldLeft > 0 && newLeft-oldLeft < rightestvel {
				newLeft = Min(oldLeft+rightestvel, targetLeft)
			} else if newLeft-oldLeft < 0 && newLeft-oldLeft > leftestvel {
				newLeft = Max(oldLeft+leftestvel, targetLeft)
			}

			if Abs(diffRight) <= diff*logicScale*c.tensionvel {
				newRight = targetRight
			} else if diffRight > 0 {
				newRight += diff * logicScale * c.tensionvel
			} else {
				newRight -= diff * logicScale * c.tensionvel
			}
			if newRight-oldRight > 0 && newRight-oldRight < rightestvel {
				newRight = Min(oldRight+rightestvel, targetRight)
			} else if newRight-oldRight < 0 && newRight-oldRight > leftestvel {
				newRight = Max(oldRight+leftestvel, targetRight)
			}
		}
	}

	newScale = Min(c.halfWidth*2/(newRight-newLeft), c.zoomin)
	newLeft, newRight, newScale = c.reduceZoomSpeed(newLeft, newRight, newScale, oldLeft, oldRight, scale)
	newX = (newLeft + newRight) / 2
	newY = c.reduceYScrollSpeed(newY, oldY)
	// Limit the smoothed zoom to keep tracked players within the screen margins
	if c.bodyBounds.valid && c.zoomoutspeed != 0 {
		fit := c.zScreenFitScale(newScale, newY)
		if c.ytensionenable || fit != newScale {
			newX = c.XBound(fit, newX)
		}
		newScale = fit
	}
	newY = c.boundY(newY, newScale)

	newZ := c.zwithoutbound
	if c.skipSmoothing {
		newZ = zCameraOffset
	} else {
		diff := float32(sys.gameWidth) / 3200
		blend := Clamp(0.05*c.ztensionvel, 0, 1)
		for i := 0; i < 3; i++ {
			newZ = newZ + (zCameraOffset-newZ)*blend
			if Abs(zCameraOffset-newZ) < diff {
				newZ = zCameraOffset
				break
			}
		}
	}

	groundY := newY / newScale
	if (c.highest != 0 || c.lowest != 0) && sys.zScreen.active {
		g := sys.groundView()
		groundY = g.Pos[1]/(g.Scale/g.BaseScale()) - g.zwithoutbound*g.BaseScale()
	}
	if lo, hi, ok := c.zScreenCameraRange(&c.bodyBounds, newScale, groundY); ok {
		newZ = Clamp(newZ*c.BaseScale(), lo, hi) / c.BaseScale()
	} else if c.bodyBounds.valid {
		loZ, hiZ := c.zCameraOffsetBounds()
		newZ = Clamp((lo+hi)/2, loZ, hiZ) / c.BaseScale()
	}
	c.zwithoutbound = newZ
	// boundY scales the Y component, Z needs the full sprite camera scale
	newY += newZ * newScale * c.BaseScale()
	c.skipSmoothing = false
	return
}

func (c fightFraming) reduceZoomSpeed(newLeft float32, newRight float32, newScale float32, oldLeft float32, oldRight float32, oldScale float32) (float32, float32, float32) {
	const minBoundDiff float32 = 5e-5
	const minScaleDiff float32 = 5e-4

	var speedFactor float32
	if newScale > oldScale {
		speedFactor = c.zoominspeed
	} else {
		speedFactor = c.zoomoutspeed
	}

	if speedFactor < 0.0 || speedFactor >= 1.0 {
		return newLeft, newRight, newScale
	}

	scaleDiff := newScale - oldScale
	leftAbsDiff, rightAbsDiff := Abs(newLeft-oldLeft), Abs(newRight-oldRight)

	if Abs(scaleDiff) < minScaleDiff || (leftAbsDiff < minBoundDiff && rightAbsDiff < minBoundDiff) {
		return newLeft, newRight, newScale
	}

	adjustedNewScale := oldScale + speedFactor*scaleDiff
	scaleAdjustmentFactor := adjustedNewScale / newScale

	width := newRight - newLeft
	widthAdjustmentFactor := 1.0 / scaleAdjustmentFactor
	widthAdjustmentDiff := width*widthAdjustmentFactor - width

	totalAbsDiff := leftAbsDiff + rightAbsDiff
	adjustedNewLeft := newLeft - widthAdjustmentDiff*leftAbsDiff/totalAbsDiff
	adjustedNewRight := newRight + widthAdjustmentDiff*rightAbsDiff/totalAbsDiff

	adjustedNewLeft, adjustedNewRight = c.keepScreenEdge(adjustedNewLeft, adjustedNewRight)
	adjustedNewLeft, adjustedNewRight = c.keepStageEdge(adjustedNewLeft, adjustedNewRight)

	return c.hardLimit(adjustedNewLeft, adjustedNewRight)
}

func (c fightFraming) keepScreenEdge(left float32, right float32) (float32, float32) {
	screenLeftest := c.leftest - float32(sys.stage.screenleft)*c.localscl
	if left > screenLeftest {
		right += screenLeftest - left
		left = screenLeftest
	}

	screenRightest := c.rightest + float32(sys.stage.screenright)*c.localscl
	if right < screenRightest {
		left += screenRightest - right
		right = screenRightest
	}

	return left, right
}

func (c *cameraSetup) keepStageEdge(left float32, right float32) (float32, float32) {
	if left < c.minLeft {
		right += c.minLeft - left
		left = c.minLeft
	}
	if right > c.maxRight {
		left += c.maxRight - right
		right = c.maxRight
	}
	return left, right
}

func (c *cameraSetup) hardLimit(left float32, right float32) (float32, float32, float32) {
	left = Max(left, c.minLeft)
	right = Min(right, c.maxRight)
	scale := Max(Min(c.halfWidth*2/(right-left), c.zoomin), c.zoomout)
	return left, right, scale
}

func (c *cameraSetup) reduceYScrollSpeed(newY float32, oldY float32) float32 {
	const minYDiff float32 = 5e-5

	yDiff := newY - oldY
	if Abs(yDiff) < minYDiff || c.yscrollspeed < 0.0 || c.yscrollspeed >= 1.0 {
		return newY
	}

	return oldY + yDiff*c.yscrollspeed
}

func (c fightFraming) boundY(y float32, scale float32) float32 {
	if c.boundhighzoomdelta > 0 {
		topBound := float32(c.boundhigh)*c.localscl - c.GroundLevel()/c.zoomout
		boundHigh := float32(c.boundhigh)*c.localscl + ((topBound+c.GroundLevel()/scale)-float32(c.boundhigh)*c.localscl-c.zoomanchorcorrection/scale)/c.boundhighzoomdelta
		return Min(Max(y, boundHigh), float32(c.boundlow)*c.localscl) * scale
	} else {
		return Min(Max(y, float32(c.boundhigh)*c.localscl), float32(c.boundlow)*c.localscl) * scale
	}
}

func (c *cameraSetup) zoomEnabled() bool {
	return sys.cfg.Config.ZoomActive && (c.zoomin != 1 || c.zoomout != 1 || c.autoZoom)
}

func (f *bodyBounds) track(top, bottom, air float32) {
	if !f.valid {
		f.top, f.bottom, f.valid = top, bottom, true
		f.visualTop, f.visualBottom = top+air, bottom+air
	} else {
		f.top = Min(f.top, top)
		f.bottom = Max(f.bottom, bottom)
		f.visualTop = Min(f.visualTop, top+air)
		f.visualBottom = Max(f.visualBottom, bottom+air)
	}
}

// Use the pre-movement bounds when previewing a step that may be clipped
func (c fightFraming) zScreenBodyBounds() *bodyBounds {
	if c.previous != nil {
		return c.previous
	}
	return &c.bodyBounds
}

// Limit zoom to keep tracked players within the screen margins
func (c fightFraming) zScreenFitScale(scale, y float32) float32 {
	topMargin, bottomMargin := sys.zScreenMargins()
	top, bottom := c.bodyBounds.visualTop-topMargin, c.bodyBounds.visualBottom+bottomMargin
	if span := bottom - top; c.ytensionenable && span > 0 {
		scale = Min(scale, sys.gameHeight/span)
	}
	// Keep room for each player's standing height as the camera zooms back in
	body := c.zScreenBodyBounds()
	if !body.valid {
		return Clamp(scale, Max(c.zoomout, c.MinScale), c.zoomin)
	}
	top, bottom = body.top-topMargin, body.bottom+bottomMargin
	if span := bottom - top; span > 0 {
		scale = Min(scale, sys.gameHeight/span)
	}
	if c.highest == 0 && c.lowest == 0 {
		baseY := c.boundY(y, scale) / scale
		lo, hi := c.zCameraOffsetBounds()
		// Ground line at this zoom = above + slope*scale
		above, slope := c.zoff-c.aspectcorrection, float32(0)
		if sys.stage.stageCamera.zoomanchor {
			above, slope = sys.gameHeight, -(sys.gameHeight - c.zoff + c.aspectcorrection)
		}
		if d := baseY + lo - top - slope; d > 0 {
			scale = Min(scale, above/d)
		}
		if d := bottom - baseY - hi + slope; d > 0 {
			scale = Min(scale, (sys.gameHeight-above)/d)
		}
	}
	return Clamp(scale, Max(c.zoomout, c.MinScale), c.zoomin)
}

// Y limits for walking in Z at the current ground view
func (c fightFraming) zScreenLimits() (minY, maxY float32) {
	scale := c.Scale / c.BaseScale()
	if scale <= 0 {
		return float32(math.Inf(-1)), float32(math.Inf(1))
	}
	topMargin, bottomMargin := sys.zScreenMargins()
	minY = (c.Pos[1]-c.GroundLevel())/scale + topMargin
	maxY = (c.Pos[1]+sys.gameHeight-c.GroundLevel())/scale - bottomMargin
	if scale < c.zoomin {
		// Keep the lower edge reachable when the camera zooms back in
		_, bottomZ := c.zCameraOffsetBounds()
		closeBottom := c.boundLo + bottomZ + (sys.gameHeight-c.groundLevelAt(c.zoomin))/c.zoomin
		maxY = Min(maxY, closeBottom-bottomMargin)
	}
	return minY, maxY
}

// Combined Y and Z camera range that keeps each player's standing height within the screen margins
func (c fightFraming) zScreenViewRange(body *bodyBounds, scale float32) (lo, hi float32) {
	top, bottom := sys.zScreenMargins()
	ground := c.groundLevelAt(scale)
	return body.bottom + bottom - (sys.gameHeight-ground)/scale,
		body.top - top + ground/scale
}

// Allowed Z camera offsets for the given Y position and stage bounds
func (c fightFraming) zScreenCameraRange(body *bodyBounds, scale, baseY float32) (lo, hi float32, valid bool) {
	if !body.valid || scale <= 0 {
		return
	}
	lo, hi = c.zScreenViewRange(body, scale)
	zlo, zhi := c.zCameraOffsetBounds()
	lo, hi = Max(lo-baseY, zlo), Min(hi-baseY, zhi)
	// Treat nearly coincident limits as equal if rounding reverses them
	if lo > hi && lo-hi < 0.0001 {
		lo = Clamp((lo+hi)/2, zlo, zhi)
		hi = lo
	}
	return lo, hi, lo <= hi
}
