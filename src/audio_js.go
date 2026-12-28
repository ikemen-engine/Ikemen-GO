//go:build js

// Queue Web Audio buffers against the browser clock. While autoplay is blocked,
// keep advancing the mixer so a gesture resumes at the current frame.
package main

import (
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/ikemen-engine/beep/v2"
)

func newSpeaker() AudioSink {
	return &JSSpeaker{}
}

type JSSpeaker struct {
	mixer      *beep.Mixer
	mu         sync.Mutex
	sampleRate beep.SampleRate
	bufferSize int
	buf        [][2]float64
	closed     atomic.Bool

	ctx     js.Value // AudioContext
	ctxRate float64  // ctx.sampleRate (authoritative output rate)

	// Per-channel scratch: Go byte slices holding little-endian float32
	// samples, mirrored into persistent JS Float32Arrays each chunk.
	chanBytes [2][]byte
	jsU8      [2]js.Value
	jsF32     [2]js.Value

	// End time (in AudioContext.currentTime seconds) of the last scheduled
	// buffer; 0 forces a reschedule from the current clock.
	nextTime float64

	// Real-time discard bookkeeping while the context is suspended.
	suspended  bool
	suspAnchor time.Time
	suspPulled int64
}

// Runs f and reports whether it completed without a JS exception.
func jsTry(f func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	f()
	return true
}

func (s *JSSpeaker) Init(sampleRate beep.SampleRate, bufferSize int) error {
	s.sampleRate = sampleRate
	s.bufferSize = bufferSize
	s.mixer = &beep.Mixer{}
	s.buf = make([][2]float64, bufferSize)

	ctor := js.Global().Get("AudioContext")
	if ctor.IsUndefined() {
		ctor = js.Global().Get("webkitAudioContext")
	}
	if ctor.IsUndefined() {
		return errors.New("WebAudio not available; audio disabled")
	}

	// Ask the context for the engine's configured rate so no resample is
	// needed (supported by all current browsers); fall back to the device
	// default if the browser rejects the option.
	if !jsTry(func() { s.ctx = ctor.New(map[string]interface{}{"sampleRate": int(sampleRate)}) }) {
		if !jsTry(func() { s.ctx = ctor.New() }) {
			s.ctx = js.Undefined()
			return errors.New("could not create AudioContext; audio disabled")
		}
	}
	s.ctxRate = s.ctx.Get("sampleRate").Float()

	// Use the actual device rate when the browser ignored the requested rate.
	if int32(s.ctxRate) != int32(sampleRate) && int32(s.ctxRate) > 0 {
		sys.cfg.Sound.SampleRate = int32(s.ctxRate)
		s.sampleRate = beep.SampleRate(int32(s.ctxRate))
	}

	// Persistent JS-side scratch (one Float32Array per channel, plus a byte
	// view for js.CopyBytesToJS).
	for c := 0; c < 2; c++ {
		s.chanBytes[c] = make([]byte, bufferSize*4)
		s.jsU8[c] = js.Global().Get("Uint8Array").New(bufferSize * 4)
		s.jsF32[c] = js.Global().Get("Float32Array").New(s.jsU8[c].Get("buffer"))
	}

	js.Global().Set("__ikemenAudioContext", s.ctx)
	js.Global().Call("__ikemenResumeAudio")

	// Start the audio pump (same cadence as SDLSpeaker).
	SafeGo(func() {
		for !s.closed.Load() {
			s.FillAudio()
			time.Sleep(time.Millisecond * 17)
		}
	})

	return nil
}

// Account for samples already scheduled on the browser clock.
func (s *JSSpeaker) SampleDelayLocked(at time.Time) int64 {
	if s.ctx.IsUndefined() || s.ctx.Get("state").String() != "running" || s.nextTime == 0 {
		return 0
	}
	queued := max(0, s.nextTime-s.ctx.Get("currentTime").Float())
	target := int64(2 * s.bufferSize)
	offset := int64(math.Round((time.Until(at).Seconds() - queued) * s.ctxRate))
	return Clamp(target+offset, 0, 2*target)
}

func (s *JSSpeaker) FillAudio() {
	if s.closed.Load() || s.ctx.IsUndefined() {
		return
	}
	// A JS exception in the audio path must never take the game down.
	defer func() { _ = recover() }()

	state := s.ctx.Get("state").String()
	if state == "closed" {
		return
	}
	if state != "running" {
		// Suspended by autoplay policy: keep the game running silently by
		// draining the mixer at real-time rate and discarding the samples.
		s.discardRealtime()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.suspended {
		// Just resumed: restart scheduling from the current clock so audio
		// joins cleanly (nothing stale was queued while suspended).
		s.suspended = false
		s.nextTime = 0
	}

	now := s.ctx.Get("currentTime").Float()
	chunkDur := float64(s.bufferSize) / s.ctxRate
	if s.nextTime < now {
		// Startup, resume, or main-thread stall: drop the stale schedule
		// point; the gap simply plays as silence.
		s.nextTime = now
	}
	// Leave enough headroom for the next pump without four buffers of input lag.
	if s.nextTime-now > chunkDur {
		return
	}

	frames := s.bufferSize
	n, _ := s.mixer.Stream(s.buf[:frames])
	if n == 0 {
		return
	}

	// Deinterleave to per-channel little-endian float32 (JS typed arrays are
	// host-endian; wasm hosts are little-endian).
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint32(s.chanBytes[0][i*4:], math.Float32bits(clampF32(s.buf[i][0])))
		binary.LittleEndian.PutUint32(s.chanBytes[1][i*4:], math.Float32bits(clampF32(s.buf[i][1])))
	}

	ab := s.ctx.Call("createBuffer", 2, n, s.ctxRate)
	for c := 0; c < 2; c++ {
		js.CopyBytesToJS(s.jsU8[c], s.chanBytes[c][:n*4])
		if n == s.bufferSize {
			ab.Call("copyToChannel", s.jsF32[c], c)
		} else {
			ab.Call("copyToChannel", s.jsF32[c].Call("subarray", 0, n), c)
		}
	}
	src := s.ctx.Call("createBufferSource")
	src.Set("buffer", ab)
	src.Call("connect", s.ctx.Get("destination"))
	src.Call("start", s.nextTime)
	s.nextTime += float64(n) / s.ctxRate
}

// Consumes the mixer at wall-clock rate while the context is
// suspended, so BGM/SFX positions track real time and audio picks up "now"
// when the user gesture arrives.
func (s *JSSpeaker) discardRealtime() {
	if !s.suspended {
		s.suspended = true
		s.suspAnchor = time.Now()
		s.suspPulled = 0
	}
	target := int64(time.Since(s.suspAnchor).Seconds() * float64(s.sampleRate))
	// Bound the catch-up work per call (e.g. after background-tab timer
	// throttling); if still behind afterwards, just re-anchor — the samples
	// are discarded anyway.
	for i := 0; i < 16 && s.suspPulled < target; i++ {
		chunk := s.bufferSize
		if rem := target - s.suspPulled; rem < int64(chunk) {
			chunk = int(rem)
		}
		if chunk <= 0 {
			break
		}
		s.mu.Lock()
		n, _ := s.mixer.Stream(s.buf[:chunk])
		s.mu.Unlock()
		if n == 0 {
			break
		}
		s.suspPulled += int64(n)
	}
	if s.suspPulled < target {
		s.suspAnchor = time.Now()
		s.suspPulled = 0
	}
}

func clampF32(v float64) float32 {
	if v > 1 {
		v = 1
	} else if v < -1 {
		v = -1
	}
	return float32(v)
}

func (s *JSSpeaker) Play(st beep.Streamer) {
	s.mu.Lock()
	s.mixer.Add(st)
	s.mu.Unlock()
}

func (s *JSSpeaker) Lock()   { s.mu.Lock() }
func (s *JSSpeaker) Unlock() { s.mu.Unlock() }

func (s *JSSpeaker) Close() {
	if s.closed.Swap(true) {
		return // idempotent
	}
	if !s.ctx.IsUndefined() {
		js.Global().Call("__ikemenCloseAudio", s.ctx)
	}
}
