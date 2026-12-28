//go:build js

// Decode in a detached video element and upload its current frame to WebGL2.
// Playback starts muted when the browser requires a gesture to enable audio.
package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall/js"
)

// HTMLMediaElement.readyState value HAVE_CURRENT_DATA: data for the
// current playback position is available for upload.
const videoHaveCurrentData = 2

type bgVideo struct {
	texture   Texture
	muted     bool
	volume    int
	speed     float64
	scaleMode BgVideoScaleMode
	el        js.Value // hidden, detached <video> element
	blobURL   js.Value // URL.createObjectURL result; revoked in Close
	loop      bool
	playing   bool
	visible   bool
	// Mirrors the native mixer attachment: after MixerCleared the
	// audio stays muted until SetPlaying(true) "re-attaches" it.
	inMixer bool
	// Keep audio muted until a gesture if the browser blocked autoplay.
	gestureMuted bool
	hookOn       bool    // gesture listeners currently registered
	lastTime     float64 // el.currentTime of the last uploaded frame
	playFail     js.Func // rejection handler for el.play()
	gestureCb    js.Func // one-shot unmute listener
	opened       bool
}

// Guesses the Blob MIME type from the file extension.
// Browsers content-sniff media data anyway, so this is only a hint.
func videoMIMEType(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".webm":
		return "video/webm"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".ogv", ".ogg":
		return "video/ogg"
	}
	return "video/mp4"
}

func (bgv *bgVideo) Open(filename string, volume int, sm BgVideoScaleMode, sf BgVideoScaleFilter, loop bool) error {
	// The wasm fs shim serves the content zip through the os package.
	data, err := os.ReadFile(filename)
	if err != nil {
		return err
	}

	bgv.scaleMode = sm
	bgv.loop = loop
	bgv.volume = volume
	bgv.speed = 1
	bgv.playing = false
	bgv.visible = true
	bgv.inMixer = true
	bgv.gestureMuted = false
	bgv.lastTime = -1
	bgv.texture = nil

	if sm != SM_None {
		// The browser decodes at the native video resolution.
		LogMessage("Video: scalemode %d is not supported in the browser build, using None (%s)", sm, filename)
	}
	// sf (scalefilter) selects an FFmpeg sws_scale kernel natively; the
	// browser leaves frame scaling to GPU sampling, so it is ignored.
	_ = sf

	global := js.Global()
	u8 := global.Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(u8, data)
	blob := global.Get("Blob").New(
		[]interface{}{u8},
		map[string]interface{}{"type": videoMIMEType(filename)},
	)
	bgv.blobURL = global.Get("URL").Call("createObjectURL", blob)

	el := global.Get("document").Call("createElement", "video")
	el.Set("playsInline", true)
	el.Call("setAttribute", "playsinline", "")
	el.Set("loop", loop)
	el.Set("preload", "auto")
	el.Set("src", bgv.blobURL)
	el.Call("load")
	bgv.el = el

	// Rejection handler: autoplay with sound was blocked. Retry muted and
	// unmute on the first user gesture.
	bgv.playFail = js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if !bgv.opened || bgv.gestureMuted {
			// Already in the muted-retry state (or closed): swallow the
			// rejection instead of retrying forever.
			return nil
		}
		bgv.gestureMuted = true
		bgv.updateAudioVolume()
		bgv.installGestureHook()
		if bgv.playing {
			bgv.tryPlay()
		}
		return nil
	})
	bgv.gestureCb = js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if bgv.opened && bgv.gestureMuted {
			bgv.gestureMuted = false
			bgv.updateAudioVolume()
			if bgv.playing {
				bgv.tryPlay()
			}
		}
		return nil
	})

	bgv.opened = true
	bgv.updateAudioVolume()
	return nil
}

func (bgv *bgVideo) SetSpeed(speed float64) {
	speed = Clamp(speed, 0.05, 4.0)
	if bgv.opened && math.Abs(speed-bgv.speed) >= 0.001 {
		bgv.speed = speed
		// Some browsers reject very slow playback rates.
		jsTry(func() { bgv.el.Set("playbackRate", speed) })
	}
}

func (bgv *bgVideo) updateAudioVolume() {
	if !bgv.opened {
		return
	}
	volume := Min(bgv.volume, sys.cfg.Sound.MaxBGMVolume)
	vol := -5 + float64(sys.cfg.Sound.BGMVolume)*0.06*
		(float64(sys.cfg.Sound.MasterVolume)/100)*
		(float64(volume)/100)*(float64(sys.focusSoundVolume)/100)
	_, noMusic := sys.cmdFlags["-nomusic"]
	_, noSound := sys.cmdFlags["-nosound"]
	muted := vol <= -5 || bgv.muted || !bgv.visible || noMusic || noSound || bgv.gestureMuted || !bgv.inMixer
	bgv.el.Set("muted", muted)
	bgv.el.Set("volume", math.Exp2(min(vol, 0)))
}

func (bgv *bgVideo) installGestureHook() {
	if bgv.hookOn {
		return
	}
	bgv.hookOn = true
	window := js.Global()
	opts := map[string]interface{}{"once": true, "signal": window.Get("__ikemenEventSignal")}
	window.Call("addEventListener", "pointerdown", bgv.gestureCb, opts)
	window.Call("addEventListener", "keydown", bgv.gestureCb, opts)
}

func (bgv *bgVideo) removeGestureHook() {
	if !bgv.hookOn {
		return
	}
	bgv.hookOn = false
	window := js.Global()
	window.Call("removeEventListener", "pointerdown", bgv.gestureCb)
	window.Call("removeEventListener", "keydown", bgv.gestureCb)
}

func (bgv *bgVideo) tryPlay() {
	js.Global().Call("__ikemenPlayVideo", bgv.el, bgv.playFail)
}

func (bgv *bgVideo) Tick() error {
	if !bgv.opened {
		return nil
	}
	el := bgv.el
	if !bgv.loop && el.Get("ended").Bool() {
		// End of stream with loop=0: match the native backend — drop the
		// texture so the stage/storyboard stops drawing the video.
		bgv.texture = nil
		return nil
	}
	// While hidden the element keeps its clock running (like the native
	// pacing goroutine) but no frames are presented.
	if !bgv.visible {
		return nil
	}
	if el.Get("readyState").Int() < videoHaveCurrentData {
		return nil
	}
	w := int32(el.Get("videoWidth").Int())
	h := int32(el.Get("videoHeight").Int())
	if w <= 0 || h <= 0 {
		return nil
	}
	t := el.Get("currentTime").Float()
	if bgv.texture != nil && w == bgv.texture.GetWidth() && h == bgv.texture.GetHeight() && t == bgv.lastTime {
		// No new frame; the GPU texture retains the last upload, so no
		// per-tick re-upload is needed (unlike the native backend).
		return nil
	}
	if bgv.texture == nil || w != bgv.texture.GetWidth() || h != bgv.texture.GetHeight() {
		var err error
		bgv.texture, err = gfx.newTexture(w, h, 32, true)
		if err != nil {
			return err
		}
	}
	if tex, ok := bgv.texture.(*Texture_WebGL2); ok {
		tex.SetDataFromTexImageSource(el)
	}
	bgv.lastTime = t
	return nil
}

func (bgv *bgVideo) SetPlaying(on bool) {
	if !bgv.opened {
		return
	}
	// Like the native backend, never "resume" a finished loop=0 stream.
	if !bgv.loop && bgv.el.Get("ended").Bool() {
		bgv.playing = false
		return
	}
	if on == bgv.playing {
		if on {
			bgv.updateAudioVolume()
		}
		return
	}
	bgv.playing = on
	if on {
		// Re-attach the audio gate (it may have been cleared by
		// MixerCleared), matching the native mixer re-add.
		bgv.inMixer = true
		bgv.updateAudioVolume()
		bgv.tryPlay()
	} else {
		jsTry(func() { bgv.el.Call("pause") })
	}
}

// Controls whether decoded A/V is presented. While hidden,
// Stops uploading frames and the audio is muted (the native backend
// drops both), but the media clock keeps running.
func (bgv *bgVideo) SetVisible(on bool) {
	if !bgv.opened || on == bgv.visible {
		return
	}
	bgv.visible = on
	bgv.updateAudioVolume()
}

// Rewinds to t=0 and drops the texture; playback state is left to
// the callers, which pair Reset with SetPlaying(false).
func (bgv *bgVideo) Reset() {
	if !bgv.opened {
		return
	}
	jsTry(func() { bgv.el.Set("currentTime", 0) })
	bgv.texture = nil
	bgv.lastTime = -1
}

// Marks the audio path as detached (muted) until the next
// SetPlaying(true), mirroring the native sys.soundMixer.Clear() handling.
func (bgv *bgVideo) MixerCleared() {
	bgv.inMixer = false
	if bgv.opened {
		bgv.updateAudioVolume()
	}
}

// Stops playback and frees resources. Safe to call multiple times.
func (bgv *bgVideo) Close() {
	if !bgv.opened {
		return
	}
	bgv.opened = false
	bgv.playing = false
	jsTry(func() {
		bgv.el.Call("pause")
		bgv.el.Call("removeAttribute", "src")
		bgv.el.Call("load") // release the media resource
	})
	bgv.removeGestureHook()
	jsTry(func() { js.Global().Get("URL").Call("revokeObjectURL", bgv.blobURL) })
	bgv.playFail.Release()
	bgv.gestureCb.Release()
	bgv.el = js.Undefined()
	bgv.blobURL = js.Undefined()
	bgv.texture = nil
}
