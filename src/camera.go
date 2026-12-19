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
	zoomindelaytime         float32
	zoominspeed             float32
	zoomoutspeed            float32
	yscrollspeed            float32
	fov                     float32
	yshift                  float32
	far                     float32
	near                    float32
	aspectcorrection        float32
	ywithoutbound           float32
	zwithoutbound           float32 // How far the view is shifted up or down to follow the chars in depth, without the base scale
	highest                 float32
	prevHighest             float32
	standtop                float32 // Top of the highest standing box on screen, ignoring jumps
	prevStandtop            float32
	standbottom             float32 // Bottom of the lowest standing box on screen
	prevStandbottom         float32
	jumptop                 float32 // Like standtop, but each char's box is raised by its own jump
	lowest                  float32
	prevLowest              float32
	leftest                 float32
	prevLeftest             float32
	rightest                float32
	prevRightest            float32
	leftestvel              float32
	rightestvel             float32
	skipSmoothing           bool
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

type Camera struct {
	stageCamera
	View                   CameraView
	Pos, ScreenPos, Offset [2]float32
	XMin, XMax             float32
	Scale, MinScale        float32
	boundL, boundR, boundH float32
	halfWidth              float32
	LegacyZoomMin          float32
	LegacyZoomMax          float32
	ExtraBoundH            float32
	oldPos, interPos       [3]float32 // x, y and scale, interpolated between game ticks like the characters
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
	c.zoomindelaytime = c.zoomindelay

	// We want the camera to just snap to place the first time it moves
	c.skipSmoothing = true

	// Set screen position immediately so that char triggers and postype will be correct in the first frame of the round
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3600
	c.Update(c.Scale/c.BaseScale(), c.Pos[0], c.Pos[1])
	c.interpolatePosition(true)
}

// Same as the characters' interpolation
// A camera that jumps (round start or an immediate Camera transition) is not interpolated
func (c *Camera) interpolatePosition(snap bool) {
	pos := [3]float32{c.Pos[0], c.Pos[1], c.Scale / c.BaseScale()}
	if snap {
		c.oldPos, c.interPos = pos, pos
	} else {
		c.interPos = sys.interpolatePos(c.oldPos, pos)
	}
	if sys.tickNextFrame() {
		c.oldPos = pos
	}
}

// Camera after the Zoom sctrl, at the game tick's position
func (c *Camera) logicView() (x, y, scl float32) {
	return sys.zoom.modifyCamera(c.Pos[0], c.Pos[1], c.Scale/c.BaseScale())
}

// Camera after the Zoom sctrl, at the position drawn between game ticks
func (c *Camera) renderView() (x, y, scl float32) {
	return sys.zoom.modifyCamera(c.interPos[0], c.interPos[1], c.interPos[2])
}

func (c *Camera) ResetTracking() {
	c.leftest = math.MaxFloat32
	c.rightest = -math.MaxFloat32
	c.highest = math.MaxFloat32
	c.lowest = -math.MaxFloat32
	c.standtop = math.MaxFloat32
	c.standbottom = -math.MaxFloat32
	c.jumptop = math.MaxFloat32
	c.leftestvel = 0
	c.rightestvel = 0
}

func (c *Camera) setScreenPos(x, y, scl float32) {
	c.Offset = c.offsetAt(scl)
	c.ScreenPos[0] = x - c.halfWidth/c.Scale - c.Offset[0]
	c.ScreenPos[1] = y - (c.GroundLevel()-float32(sys.gameHeight-240)*scl)/c.Scale - c.Offset[1]
	c.Pos[0] = x
	c.Pos[1] = y
}

// Use last known good positions if the current ones are invalid
// Mugen does not do this. Instead, if either axis is not updated (if no character has movecamera) the camera does not move at all
func (c *Camera) SaveRestoreTracking() {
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

	if c.standtop == math.MaxFloat32 {
		c.standtop = c.prevStandtop
	} else {
		c.prevStandtop = c.standtop
	}
	if c.standbottom == -math.MaxFloat32 {
		c.standbottom = c.prevStandbottom
	} else {
		c.prevStandbottom = c.standbottom
	}
}

func (c *Camera) Update(scl, x, y float32) {
	c.Scale = c.BaseScale() * scl
	c.setScreenPos(x, y, scl)
}

// The stage's bga offset on screen, which scales with the camera
func (c *Camera) offsetAt(scl float32) [2]float32 {
	return [2]float32{sys.stage.bga.offset[0] * sys.stage.localscl * scl, sys.stage.bga.offset[1] * sys.stage.localscl * scl}
}

// How far zoomanchor moves the ground line at this scale
func (c *Camera) zoomAnchorCorrection(scl float32) float32 {
	if !sys.stage.stageCamera.zoomanchor {
		return 0
	}
	zoff := float32(c.zoffset) * c.localscl
	return zoff - (float32(sys.gameHeight) + c.aspectcorrection - (float32(sys.gameHeight)-zoff+c.aspectcorrection)*scl)
}

// Area the stage camera can ever show, at its widest zoom. For Zoom stageBound parameter
// Top assumes boundhighzoomdelta = 1, which keeps the top edge fixed at the zoomout view
func (c *Camera) StageViewArea() (left, right, top, bottom float32) {
	minScl, outScl := float32(1), float32(1)
	if c.zoomEnabled() {
		minScl, outScl = c.MinScale, c.zoomout
	}
	left, right = c.minLeft, c.maxRight
	// Zoomanchor moves the ground line with the scale, so each edge uses the ground level at its own scale
	top = float32(c.boundhigh)*c.localscl - c.groundLevelAt(outScl)/outScl
	bottom = float32(c.boundlow)*c.localscl + (float32(sys.gameHeight)-c.groundLevelAt(minScl))/minScl
	if sys.zEnabled() {
		zTop, zBottom := c.projectedZBounds()
		top += zTop
		bottom += zBottom
	}
	return
}

// zboundtop and zboundbot as distances on screen
func (c *Camera) projectedZBounds() (top, bottom float32) {
	zScale := c.localscl * c.depthtoscreen * c.BaseScale()
	zTop := float32(c.zboundtop) * zScale
	zBottom := float32(c.zboundbot) * zScale
	return Min(zTop, zBottom), Max(zTop, zBottom)
}

func (c *Camera) XBound(scl, x float32) float32 {
	left, right, _, _ := c.StageViewArea()
	return Clamp(x, left+c.halfWidth/scl, right-c.halfWidth/scl)
}

// Lowest scale whose view still fits inside the stage view area
func (c *Camera) MinZoomScale() float32 {
	left, right, top, bottom := c.StageViewArea()
	return Max(float32(sys.gameWidth)/(right-left), float32(sys.gameHeight)/(bottom-top))
}

// Camera Y as if nobody were jumping
// The Z camera and the Z walk limits use it, so jumps never change them
// Must match the Y targets in action() for chars on the ground
func (c *Camera) groundY(scale float32) float32 {
	y := float32(c.floortension) * c.localscl * (Max(c.verticalfollow, 0) + (scale-c.zoomout)*Max(c.verticalfollowzoomdelta, 0))
	if c.ytensionenable {
		y = c.GroundLevel()/scale - float32(c.tensionhigh)*c.localscl
	}
	return c.boundY(y, scale) / scale
}

// Keep a zoomed-out target view centered within the stage bounds
func (c *Camera) boundTargetX(x, scale float32) float32 {
	margin := c.halfWidth * (1/c.zoomout - 1/scale)
	return Min(Max(x, float32(c.boundleft)*c.localscl-margin), float32(c.boundright)*c.localscl+margin)
}

// Top edge of the view as if nobody were jumping, before the depth shift
func (c *Camera) groundViewTop(scale float32) float32 {
	return c.groundY(scale) - c.GroundLevel()/scale
}

// Keep the depth shift within zboundtop and zboundbot
// Like boundleft and boundright, they mark the view edges at the widest zoom, so zooming out never shows past them
func (c *Camera) boundZOffset(offset, scale float32) float32 {
	zTop, zBottom := c.projectedZBounds()
	outTop := c.groundViewTop(c.zoomout)
	top := c.groundViewTop(scale)
	return Clamp(offset, outTop+zTop-top, outTop+zBottom+float32(sys.gameHeight)*(1/c.zoomout-1/scale)-top)
}

func (c *Camera) YBound(scl, y float32) float32 {
	_, _, top, bottom := c.StageViewArea()
	above := c.groundLevelAt(scl)
	below := float32(sys.gameHeight) - above
	return Clamp(y, top+above/scl, bottom-below/scl)
}

func (c *Camera) BaseScale() float32 {
	// Camera calculations divide by the base scale
	if c.ztopscale <= 0 || !IsFinite(c.ztopscale) {
		return 1
	}
	return c.ztopscale
}

// Zoom that keeps the chars within tensionhigh of the top and tensionlow of the bottom
// On Z stages it uses screen positions, since height and depth add up there
func (c *Camera) yTensionScale() float32 {
	span := (c.lowest + float32(c.tensionlow)*c.localscl) - (c.highest - float32(c.tensionhigh)*c.localscl)
	if sys.zEnabled() && c.standtop != math.MaxFloat32 {
		k := c.localscl * c.BaseScale()
		span = (c.standbottom + float32(c.tensionlow)*k) - (Min(c.standtop, c.jumptop) - float32(c.tensionhigh)*k)
	}
	return Max(float32(sys.gameHeight)/span, c.zoomout)
}

// Ground level at the game camera's scale
func (c *Camera) GroundLevel() float32 {
	return c.groundLevelAt(c.Scale / c.BaseScale())
}

// Ground level at any camera scale, since zoomanchor moves it
func (c *Camera) groundLevelAt(scl float32) float32 {
	return float32(c.zoffset)*c.localscl - c.aspectcorrection - c.zoomAnchorCorrection(scl)
}

func (c *Camera) action(x, y, scale float32) (newX, newY, newScale float32) {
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
		case Fighting_View:

			c.SaveRestoreTracking()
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
				maxScale = Min(c.yTensionScale(), maxScale)
			}
			// All Z work is skipped on stages without a Z axis
			zEnabled := sys.zEnabled()
			// Zoom out when the standing boxes don't fit within zscreentop, zscreenbottom and ztension, like X does with tension
			var zTension, topMargin, bottomMargin float32
			if zEnabled {
				zTension = Max(0, float32(c.ztension)*c.localscl) * c.BaseScale()
				topMargin, bottomMargin = sys.zScreenMargins()
				span := c.standbottom - c.standtop + topMargin + bottomMargin + 2*zTension
				// Zero when everyone stands at the same Z with no margins or tension
				if span > 0 {
					maxScale = Min(Max(float32(sys.gameHeight)/span, c.zoomout), maxScale)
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

			// Shift the view up or down to keep the standing boxes on screen, like X follows the chars
			// It measures from the camera Y without jumps, so jumps never move it
			var zCameraOffset float32
			if zEnabled {
				zCameraOffset = c.zwithoutbound * c.BaseScale()
				viewTop := c.groundViewTop(targetScale)
				// Range of shifts that keeps every standing box within the margins
				lo := c.standbottom + bottomMargin + zTension - float32(sys.gameHeight)/targetScale - viewTop
				hi := c.standtop - topMargin - zTension - viewTop
				// Center the boxes if asked to, or if they can't all fit
				if c.zautocenter || lo > hi {
					zCameraOffset = (lo + hi) / 2
				} else {
					zCameraOffset = Clamp(zCameraOffset, lo, hi)
				}
				// zwithoutbound is stored without the base scale
				zCameraOffset = c.boundZOffset(zCameraOffset, targetScale) / c.BaseScale()
			}

			if !c.ytensionenable {
				// A Z zoom-out has to widen the X target, since that is what drives the zoom here
				if zEnabled && targetScale < c.halfWidth*2/(targetRight-targetLeft) {
					targetX = c.boundTargetX(targetX, targetScale)
					targetLeft = targetX - c.halfWidth/targetScale
					targetRight = targetX + c.halfWidth/targetScale
				}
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
				targetScale = Min(Min(c.yTensionScale(), c.zoomin), targetScale)
				targetX = c.boundTargetX(targetX, targetScale)
				targetLeft = targetX - c.halfWidth/targetScale
				targetRight = targetX + c.halfWidth/targetScale

				newY = c.ywithoutbound
				targetY := c.GroundLevel()/targetScale + (c.highest - float32(c.tensionhigh)*c.localscl)
				if zEnabled {
					k := c.localscl * c.BaseScale()
					viewTop := c.groundViewTop(targetScale) + zCameraOffset*c.BaseScale()
					// Follow a jump once it gets within tensionhigh of the real screen top, depth shift included
					// If a standing char is already closer to the top, the jump has to rise above its box first
					up := Min(c.jumptop-Min(viewTop+float32(c.tensionhigh)*k, c.standtop), 0)
					// If the jump can't fit, keep the grounded chars in view instead
					up = Max(up, Min(c.standbottom+float32(c.tensionlow)*k-(viewTop+float32(sys.gameHeight)/targetScale), 0))
					targetY = c.groundY(targetScale) + up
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
					if newLeft-oldLeft > 0 && newLeft-oldLeft < c.rightestvel {
						newLeft = Min(oldLeft+c.rightestvel, targetLeft)
					} else if newLeft-oldLeft < 0 && newLeft-oldLeft > c.leftestvel {
						newLeft = Max(oldLeft+c.leftestvel, targetLeft)
					}

					if Abs(diffRight) <= diff*logicScale*c.tensionvel {
						newRight = targetRight
					} else if diffRight > 0 {
						newRight += diff * logicScale * c.tensionvel
					} else {
						newRight -= diff * logicScale * c.tensionvel
					}
					if newRight-oldRight > 0 && newRight-oldRight < c.rightestvel {
						newRight = Min(oldRight+c.rightestvel, targetRight)
					} else if newRight-oldRight < 0 && newRight-oldRight > c.leftestvel {
						newRight = Max(oldRight+c.leftestvel, targetRight)
					}
				}
			}

			newScale = Min(c.halfWidth*2/(newRight-newLeft), c.zoomin)
			newLeft, newRight, newScale = c.reduceZoomSpeed(newLeft, newRight, newScale, oldLeft, oldRight, scale)
			newX = (newLeft + newRight) / 2
			newY = c.reduceYScrollSpeed(newY, oldY)
			newY = c.boundY(newY, newScale)

			if zEnabled {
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

				// Bound the smoothed offset too, since the Z walk limits read it
				newZ = c.boundZOffset(newZ*c.BaseScale(), newScale) / c.BaseScale()
				c.zwithoutbound = newZ
				// boundY scales the Y component, Z needs the full sprite camera scale
				newY += newZ * newScale * c.BaseScale()
			}
		}
	}

	c.skipSmoothing = false
	return
}

func (c *Camera) reduceZoomSpeed(newLeft float32, newRight float32, newScale float32, oldLeft float32, oldRight float32, oldScale float32) (float32, float32, float32) {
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

func (c *Camera) keepScreenEdge(left float32, right float32) (float32, float32) {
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

func (c *Camera) keepStageEdge(left float32, right float32) (float32, float32) {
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

func (c *Camera) hardLimit(left float32, right float32) (float32, float32, float32) {
	left = Max(left, c.minLeft)
	right = Min(right, c.maxRight)
	scale := Max(Min(c.halfWidth*2/(right-left), c.zoomin), c.zoomout)
	return left, right, scale
}

func (c *Camera) reduceYScrollSpeed(newY float32, oldY float32) float32 {
	const minYDiff float32 = 5e-5

	yDiff := newY - oldY
	if Abs(yDiff) < minYDiff || c.yscrollspeed < 0.0 || c.yscrollspeed >= 1.0 {
		return newY
	}

	return oldY + yDiff*c.yscrollspeed
}

func (c *Camera) boundY(y float32, scale float32) float32 {
	if c.boundhighzoomdelta > 0 {
		topBound := float32(c.boundhigh)*c.localscl - c.GroundLevel()/c.zoomout
		zoomAnchor := c.zoomAnchorCorrection(c.Scale / c.BaseScale())
		boundHigh := float32(c.boundhigh)*c.localscl + ((topBound+c.GroundLevel()/scale)-float32(c.boundhigh)*c.localscl-zoomAnchor/scale)/c.boundhighzoomdelta
		return Min(Max(y, boundHigh), float32(c.boundlow)*c.localscl) * scale
	} else {
		return Min(Max(y, float32(c.boundhigh)*c.localscl), float32(c.boundlow)*c.localscl) * scale
	}
}

func (c *Camera) zoomEnabled() bool {
	return sys.cfg.Config.ZoomActive && (c.zoomin != 1 || c.zoomout != 1 || c.autoZoom)
}

// All fields are match state; Follow keeps an ID rather than a character pointer.
type CameraControl struct {
	view                        CameraView
	pos                         [2]float32
	scale                       float32
	followID                    int32
	time                        int32
	lag, endLag                 float32
	stageBound, cameraBound     bool
	applied, appliedCameraBound bool
	snapPending                 bool
	returning                   bool
	returnOffset                [3]float32 // X/Y differences and relative scale difference
}

func newCameraControl() CameraControl {
	return CameraControl{scale: 1, followID: -1, stageBound: true, cameraBound: true}
}

// Pose in the coordinate system exposed by CameraPos and CameraZoom, before localcoord conversion.
func (c *Camera) controlPose() [3]float32 {
	return [3]float32{c.Pos[0], c.Pos[1] + c.aspectcorrection +
		c.zoomAnchorCorrection(c.Scale/c.BaseScale()), c.Scale}
}

func (c *Camera) controlY(p [3]float32) float32 {
	return p[1] - c.aspectcorrection - c.zoomAnchorCorrection(p[2]/c.BaseScale())
}

// Stage view limits use the same relative scale and world Y as Zoom.
func (c *Camera) boundControlPose(p [3]float32) [3]float32 {
	scl := Max(p[2]/c.BaseScale(), c.MinZoomScale())
	p[2] = scl * c.BaseScale()
	p[0] = c.XBound(scl, p[0])
	y := c.YBound(scl, c.controlY(p)/scl) * scl
	p[1] = y + c.aspectcorrection + c.zoomAnchorCorrection(scl)
	return p
}

func (c *Camera) validControlPose(p [3]float32) bool {
	scl := p[2] / c.BaseScale()
	if !IsFinite(p[0]) || !IsFinite(p[1]) || !IsFinite(p[2]) || p[2] <= 0 ||
		!IsFinite(scl) || scl <= 0 || !IsFinite(sys.gameWidth/p[2]) || !IsFinite(sys.gameHeight/p[2]) {
		return false
	}
	y, offset := c.controlY(p), c.offsetAt(scl)
	return IsFinite(p[0]-c.halfWidth/p[2]-offset[0]) &&
		IsFinite(p[0]+c.halfWidth/p[2]+offset[0]) &&
		IsFinite(y-(c.groundLevelAt(scl)-(sys.gameHeight-240)*scl)/p[2]-offset[1])
}

func cameraControlBlend(from, to, lag float32) float32 {
	if lag == 0 || Abs(from-to) < 0.001 {
		return to
	}
	return float32(float64(from)*float64(lag) + float64(to)*(1-float64(lag)))
}

func (cc *CameraControl) update(c, fighting *Camera) (snap bool) {
	if sys.gsf(GSF_camerafreeze) {
		return false
	}
	current := c.controlPose()
	target := fighting.controlPose()
	if cc.view != Fighting_View && cc.time != 0 {
		target = [3]float32{cc.pos[0], cc.pos[1], cc.scale}
		if cc.stageBound {
			target[2] = Max(target[2]/c.BaseScale(), c.MinZoomScale()) * c.BaseScale()
		}
		if cc.view == Follow_View {
			follow := sys.playerID(cc.followID)
			if follow == nil {
				cc.view, cc.time = Fighting_View, 0
			} else {
				target[0] += follow.pos[0] * follow.localscl
				y := follow.pos[1] * follow.localscl
				if sys.zEnabled() {
					y = sys.drawposYfromZ(y, follow.localscl, follow.pos[2], follow.zScale)
				}
				// Align the character with the camera ground reference, then add the CameraPos offset
				target[1] += y*target[2] + c.aspectcorrection + c.zoomAnchorCorrection(target[2]/c.BaseScale())
			}
		}
		if cc.view != Fighting_View {
			if cc.stageBound {
				target = c.boundControlPose(target)
			}
			for i := range target {
				target[i] = cameraControlBlend(current[i], target[i], cc.lag)
			}
			if cc.stageBound {
				target = c.boundControlPose(target)
			}
			if c.validControlPose(target) {
				c.Update(target[2]/c.BaseScale(), target[0], c.controlY(target))
			}
			c.View = cc.view
			cc.applied, cc.appliedCameraBound = true, cc.cameraBound
			if cc.time > 0 {
				cc.time--
			}
			snap = cc.snapPending && cc.lag == 0
			cc.snapPending = false
			return snap
		}
	}

	cc.view, cc.time = Fighting_View, 0
	if cc.applied {
		// Decay the difference from the moving Fighting camera, rather than chasing it forever when the players keep moving
		target = fighting.controlPose()
		if !cc.returning {
			for i := 0; i < 2; i++ {
				cc.returnOffset[i] = current[i] - target[i]
			}
			cc.returnOffset[2] = current[2]/target[2] - 1
			cc.returning = true
		}
		done := true
		for i := range target {
			cc.returnOffset[i] = cameraControlBlend(cc.returnOffset[i], 0, cc.endLag)
			if cc.returnOffset[i] != 0 {
				done = false
			}
			if i < 2 {
				target[i] += cc.returnOffset[i]
			}
		}
		target[2] *= 1 + cc.returnOffset[2]
		if !done && c.validControlPose(target) {
			c.Update(target[2]/c.BaseScale(), target[0], c.controlY(target))
			cc.appliedCameraBound = cc.cameraBound
			return false
		}
		snap = cc.endLag == 0
	}
	cc.applied, cc.returning, cc.snapPending = false, false, false
	return snap
}
