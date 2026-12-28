//go:build !js

package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ikemen-engine/beep/v2"
	"github.com/ikemen-engine/beep/v2/effects"
	"github.com/ikemen-engine/reisen"
)

func init() {
	reisen.SetLogLevel(reisen.LogLevelWarning)
}

type videoPicture struct {
	frame *image.RGBA
	pts   time.Duration
}

type bgVideo struct {
	errs            chan error
	frameBuffer     chan videoPicture
	nextPicture     videoPicture   // queued picture that isn't due yet, render thread only
	audioBuffer     chan []float64 // interleaved L,R float64 samples
	quit            chan struct{}  // signals the decode goroutine to exit
	readAhead       time.Duration  // how far decoding runs ahead of the picture
	buffering       atomic.Bool    // picture and sound wait until the audio covers readAhead
	rewind          atomic.Bool    // Reset request, handled by the decode goroutine
	loopStart       time.Duration  // length of earlier loop passes, decoder only
	decodedSamples  int            // audio decoded in this pass, decoder only
	audioStream     *reisen.AudioStream
	videoStream     *reisen.VideoStream
	media           *reisen.Media
	loop            bool
	texture         Texture
	startWall       time.Time     // wall time at which the video shows anchorPTS
	anchorPTS       time.Duration // video time at startWall
	speed           float64       // playback speed, following the game speed
	clockMu         sync.Mutex    // guards startWall, anchorPTS and speed, read by the decode goroutine
	resampler       *beep.Resampler
	baseRatio       float64 // resampler ratio at normal speed (video to engine sample rate)
	basePTS         time.Duration
	haveBasePTS     bool
	elapsedPTS      time.Duration // decoder only, relative to this pass
	lastFrame       *image.RGBA
	volume          int
	scaleMode       BgVideoScaleMode
	flag            BgVideoScaleFilter
	playing         atomic.Bool
	visible         atomic.Bool
	muted           bool
	videoCtrl       *beep.Ctrl
	videoVol        *effects.Volume
	audioSampleRate beep.SampleRate
	inMixer         bool
}

const (
	frameBufferSize = 10
)

// reisenAudioStreamer adapts chunks of interleaved float64 samples from a channel
// into a Beep Streamer. It never blocks the audio callback: when starved, it emits
// silence to keep clocking; when the channel is closed and pending is drained, it ends.
type reisenAudioStreamer struct {
	ch      <-chan []float64
	pending []float64
	closed  bool
}

func (rs *reisenAudioStreamer) Err() error {
	return nil
}

func (rs *reisenAudioStreamer) Stream(out [][2]float64) (n int, ok bool) {
	// Fill out as much as we can. If we run out of pending data and the channel
	// is closed, we end; otherwise we output silence for the remainder to avoid XRuns.
	for i := 0; i < len(out); i++ {
		if len(rs.pending) < 2 {
			if !rs.closed {
				select {
				case chunk, okc := <-rs.ch:
					if okc {
						rs.pending = append(rs.pending, chunk...)
					} else {
						rs.closed = true
					}
				default:
					// No data right now. Emit silence this sample to keep the callback brief.
					out[i][0], out[i][1] = 0, 0
					n++
					continue
				}
			}
			if rs.closed && len(rs.pending) < 2 {
				// No more data and nothing pending: end of stream.
				return n, n > 0
			}
		}
		out[i][0] = rs.pending[0]
		out[i][1] = rs.pending[1]
		rs.pending = rs.pending[2:]
		n++
	}
	return n, true
}

// Non-blocking, close-safe drains (return immediately if channel is closed/empty).
func drainAudio(ch <-chan []float64) {
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func drainFrames(ch <-chan videoPicture) {
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// FFmpeg's RGBA output is straight (unassociated) alpha, while image.RGBA and
// Ikemen's RGBA sprite blend path expect premultiplied color channels. Convert
// once before upload so translucent edges composite correctly on every renderer.
func premultiplyVideoFrame(frame *image.RGBA) {
	if frame == nil {
		return
	}
	for y := frame.Rect.Min.Y; y < frame.Rect.Max.Y; y++ {
		for x := frame.Rect.Min.X; x < frame.Rect.Max.X; x++ {
			i := frame.PixOffset(x, y)
			a := frame.Pix[i+3]
			if a == 255 {
				continue
			}
			if a == 0 {
				frame.Pix[i], frame.Pix[i+1], frame.Pix[i+2] = 0, 0, 0
				continue
			}
			alpha := uint16(a)
			frame.Pix[i] = uint8((uint16(frame.Pix[i])*alpha + 127) / 255)
			frame.Pix[i+1] = uint8((uint16(frame.Pix[i+1])*alpha + 127) / 255)
			frame.Pix[i+2] = uint8((uint16(frame.Pix[i+2])*alpha + 127) / 255)
		}
	}
}

func (bgv *bgVideo) Open(filename string, volume int, sm BgVideoScaleMode, sf BgVideoScaleFilter, loop bool) error {
	// fmt.Println("Opening media file:", filename)
	f, err := OpenFile(filename)
	if err != nil {
		return err
	}
	m, err := reisen.NewMediaFromReader(f)
	if err != nil {
		f.Close()
		return fmt.Errorf("opening video %s: %w", filename, err)
	}
	cleanup := func() {
		if bgv.videoStream != nil {
			bgv.videoStream.Close()
			bgv.videoStream = nil
		}
		if bgv.audioStream != nil {
			bgv.audioStream.Close()
			bgv.audioStream = nil
		}
		m.CloseDecode()
		m.Close()
		bgv.media = nil
		f.Close()
	}
	opened := false
	defer func() {
		if !opened {
			cleanup()
			bgv.detachAudio()
		}
	}()

	//bgv.describe()

	bgv.volume = volume
	bgv.scaleMode = sm
	bgv.flag = sf
	bgv.loop = loop
	bgv.media = m
	bgv.playing.Store(false)
	bgv.visible.Store(true)
	bgv.buffering.Store(true)
	bgv.elapsedPTS = 0
	bgv.haveBasePTS = false
	bgv.speed = 1

	bgv.frameBuffer = make(chan videoPicture, frameBufferSize)
	bgv.audioBuffer = make(chan []float64, 128)
	bgv.errs = make(chan error)
	bgv.quit = make(chan struct{})

	err = bgv.media.OpenDecode()
	if err != nil {
		return err
	}

	videoStreams := bgv.media.VideoStreams()
	if len(videoStreams) == 0 {
		return fmt.Errorf("No decodable video streams in %s (check codecs in your FFmpeg build)", filename)
	}

	bgv.videoStream = videoStreams[0]
	err = bgv.videoStream.Open()
	if err != nil {
		return err
	}

	// Configure FFmpeg scaling/padding via AVFilter (scale+pad) for video.
	// We compute the desired target based on window size and policy.
	if v := videoStreams[0]; v != nil {
		srcW, srcH := v.Width(), v.Height()
		winW, winH := int(sys.scrrect[2]), int(sys.scrrect[3])

		if fg := buildFFFilterGraph(srcW, srcH, winW, winH, sm, sf); fg != "" {
			if err := v.ApplyVideoFilterGraph(fg); err != nil {
				return fmt.Errorf("Video: ApplyVideoFilterGraph failed for graph %q: %w", fg, err)
			}
		}
	}

	// Try to open the first audio stream, if any
	audioStreams := bgv.media.AudioStreams()
	if len(audioStreams) > 0 {
		bgv.audioStream = audioStreams[0]
		if err := audioStreams[0].Open(); err == nil {
			// Bypass WAV normalization: video audio uses BGM/master volume only.
			bgv.audioSampleRate = beep.SampleRate(audioStreams[0].SampleRate())
			rs := &reisenAudioStreamer{ch: bgv.audioBuffer}
			bgv.videoVol = &effects.Volume{Streamer: rs, Base: 2}
			// Resample video audio to match engine output sample rate
			dst := beep.SampleRate(sys.cfg.Sound.SampleRate)
			resampler := beep.Resample(Clamp(sys.cfg.Sound.AudioResampleQuality, 1, 16), bgv.audioSampleRate, dst, bgv.videoVol)
			bgv.resampler, bgv.baseRatio = resampler, resampler.Ratio()
			if bgv.speed != 1 {
				resampler.SetRatio(bgv.baseRatio * bgv.speed)
			}
			// The speaker reads a block ahead and audio is decoded after each picture, so stay two blocks ahead
			bgv.readAhead = dst.D(2 * audioOutLen)
			bgv.videoCtrl = &beep.Ctrl{Streamer: resampler, Paused: true} // start paused until the audio is buffered

			WithSpeakerLock(func() {
				sys.videoMixer.Add(bgv.videoCtrl)
			})

			bgv.inMixer = true
			bgv.volume = volume
			bgv.updateAudioVolume()
		} else {
			return fmt.Errorf("Audio stream open failed: %v", err)
		}
	}

	// Normalize timeline
	if err := videoStreams[0].Rewind(0); err != nil {
		return fmt.Errorf("Rewind(0) failed: %v", err)
	}
	if bgv.audioStream != nil {
		_ = bgv.audioStream.Rewind(0)
	}

	bgv.haveBasePTS = false

	// Decode loop. When EOF is reached and loop==true, rewind to t=0 and continue.
	opened = true
	SafeGo(func() {
		for {
			// Allow external shutdown.
			select {
			case <-bgv.quit:
				goto finish
			default:
			}
			// Do not demux/decode while paused: that keeps A/V frozen and avoids audio blips.
			if !bgv.playing.Load() {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if bgv.rewind.Swap(false) {
				// Packets read while Reset ran may have queued data from the old position.
				drainAudio(bgv.audioBuffer)
				drainFrames(bgv.frameBuffer)
				bgv.loopStart = 0
				if !bgv.rewindStreams() {
					break
				}
			}
			gotPacket := bgv.processPacket()
			if gotPacket {
				if bgv.buffering.Load() && bgv.hasPreroll() {
					bgv.endBuffering()
				}
				continue
			}
			// No packet => demuxer exhausted or error already reported via errs.
			if bgv.rewind.Load() {
				// Reset came in meanwhile, so restart instead of ending.
				continue
			}
			// A short clip can end before the preroll is complete.
			bgv.endBuffering()
			// When looping, continue the timeline after this pass's queued audio, so there's no gap
			if bgv.loop {
				// Use the decoded audio length, as the container duration can include encoder padding
				pass, _ := bgv.media.Duration()
				if audio := bgv.decodedAudio(); audio > bgv.elapsedPTS {
					pass = audio
				}
				bgv.loopStart += max(pass, bgv.elapsedPTS)
				if !bgv.rewindStreams() {
					break
				}
				continue
			}
			// Not looping -> finish and clean up.
			break
		}
	finish:
		// Cleanup only when we actually finish (i.e., not looping forever).
		cleanup()
		close(bgv.frameBuffer)
		close(bgv.audioBuffer)
		close(bgv.errs)
		select {
		case <-bgv.quit:
			// A canceled video will never consume its remaining buffered data.
			drainFrames(bgv.frameBuffer)
			drainAudio(bgv.audioBuffer)
		default:
		}
	})

	return nil
}

func (bgv *bgVideo) describe() error {
	// Print the media properties.
	dur, err := bgv.media.Duration()
	if err != nil {
		return err
	}
	fmt.Println("Duration:", dur)
	fmt.Println("Format name:", bgv.media.FormatName())
	fmt.Println("Format long name:", bgv.media.FormatLongName())
	fmt.Println("MIME type:", bgv.media.FormatMIMEType())
	fmt.Println("Number of streams:", bgv.media.StreamCount())
	fmt.Println()

	// Enumerate the media file streams.
	for _, stream := range bgv.media.Streams() {
		dur, err := stream.Duration()
		if err != nil {
			return err
		}
		tbNum, tbDen := stream.TimeBase()
		fpsNum, fpsDen := stream.FrameRate()
		fmt.Println("Index:", stream.Index())
		fmt.Println("Stream type:", stream.Type())
		fmt.Println("Codec name:", stream.CodecName())
		fmt.Println("Codec long name:", stream.CodecLongName())
		fmt.Println("Stream duration:", dur)
		fmt.Println("Stream bit rate:", stream.BitRate())
		fmt.Printf("Time base: %d/%d\n", tbNum, tbDen)
		fmt.Printf("Frame rate: %d/%d\n", fpsNum, fpsDen)
		fmt.Println("Frame count:", stream.FrameCount())
		fmt.Println()
	}
	return nil
}

func (bgv *bgVideo) reportError(err error) {
	select {
	case bgv.errs <- err:
	case <-bgv.quit:
	}
}

func (bgv *bgVideo) rewindStreams() bool {
	// Prefer rewinding the VIDEO stream to keep A/V in sync per reisen docs.
	if err := bgv.videoStream.Rewind(0); err != nil {
		bgv.reportError(fmt.Errorf("rewind video failed: %v", err))
		return false
	}
	if bgv.audioStream != nil {
		_ = bgv.audioStream.Rewind(0)
	}
	bgv.haveBasePTS = false
	bgv.elapsedPTS = 0
	bgv.decodedSamples = 0
	return true
}

func (bgv *bgVideo) decodedAudio() time.Duration {
	if bgv.audioSampleRate == 0 {
		return 0
	}
	return bgv.audioSampleRate.D(bgv.decodedSamples)
}

// Nothing reads the queues while buffering, so a full queue or a hidden video also ends it
func (bgv *bgVideo) hasPreroll() bool {
	if !bgv.visible.Load() || len(bgv.frameBuffer) == cap(bgv.frameBuffer) ||
		len(bgv.audioBuffer) == cap(bgv.audioBuffer) {
		return true
	}
	bgv.clockMu.Lock()
	lead := time.Duration(float64(bgv.readAhead) * bgv.speed)
	bgv.clockMu.Unlock()
	return len(bgv.frameBuffer) > 0 && bgv.decodedAudio() >= lead
}

// Starts the clock and the audio together, unless Reset asked to buffer again.
func (bgv *bgVideo) endBuffering() {
	if !bgv.buffering.Load() {
		return
	}
	WithSpeakerLock(func() {
		if bgv.rewind.Load() {
			return
		}
		bgv.setClock(time.Now(), 0)
		if bgv.videoCtrl != nil {
			bgv.videoCtrl.Paused = !bgv.playing.Load()
		}
		bgv.buffering.Store(false)
	})
}

func (bgv *bgVideo) processPacket() bool {
	if bgv.media == nil {
		// No media yet; nothing to do.
		return false
	}
	packet, gotPacket, err := bgv.media.ReadPacket()
	if err != nil {
		bgv.reportError(err)
	}

	if !gotPacket {
		return false
	}

	switch packet.Type() {
	case reisen.StreamVideo:
		s := bgv.media.Streams()[packet.StreamIndex()].(*reisen.VideoStream)
		vf, gotFrame, err := s.ReadVideoFrame()

		if err != nil {
			bgv.reportError(err)
		}

		// Keep decoding even if this packet didn't yield a frame.
		if gotFrame && vf != nil {
			if off, err := vf.PresentationOffset(); err == nil {
				// Rebase to first frame
				if !bgv.haveBasePTS {
					bgv.basePTS = off
					bgv.haveBasePTS = true
				}
				elapsed := off - bgv.basePTS
				if elapsed < 0 {
					elapsed = 0
				}
				bgv.elapsedPTS = elapsed
			}
			pts := bgv.loopStart + bgv.elapsedPTS
			// Wait until readAhead before the picture is due, so the audio behind it is queued in time
			if d := time.Until(bgv.wallTimeOf(pts)) - bgv.readAhead; d > 0 && !bgv.buffering.Load() {
				timer := time.NewTimer(d)
				select {
				case <-timer.C:
				case <-bgv.quit:
					timer.Stop()
					return true
				}
			}
			// Deliver only when visible; while hidden we still pace timers but drop frames.
			if bgv.visible.Load() {
				frame := vf.Image()
				premultiplyVideoFrame(frame)
				select {
				case bgv.frameBuffer <- videoPicture{frame, pts}:
				case <-bgv.quit:
				}
			}
		}

	case reisen.StreamAudio:
		// Decode to float64 interleaved samples and push to audioBuffer.
		// Reisen delivers stereo float64 as little-endian bytes (L,R,L,R,...) per frame.
		// We do NOT sleep here; the Beep speaker drives timing and back-pressures via the channel.
		s := bgv.media.Streams()[packet.StreamIndex()].(*reisen.AudioStream)
		af, gotFrame, err := s.ReadAudioFrame()
		if err != nil {
			bgv.reportError(err)
		}
		if gotFrame && af != nil {
			raw := af.Data()
			if len(raw) >= 16 { // at least one stereo sample (2 * float64)
				count := len(raw) / 8
				samples := make([]float64, 0, count)
				for i := 0; i+8 <= len(raw); i += 8 {
					u := binary.LittleEndian.Uint64(raw[i : i+8])
					samples = append(samples, math.Float64frombits(u))
				}
				bgv.decodedSamples += len(samples) / 2
				if bgv.visible.Load() {
					// Never block the decode loop on audio delivery.
					// If speaker can't keep up, drop this chunk to keep video moving.
					select {
					case bgv.audioBuffer <- samples:
					default:
						// drop
					}
				} else {
					// Hidden: drop audio to remain silent while timers continue to run.
				}
			}
		}
	}

	return true
}

func (bgv *bgVideo) Tick() error {
	select {
	case err, ok := <-bgv.errs:
		if ok {
			return err
		}

	default:
	}

	frame, ok := bgv.duePicture()
	if !ok {
		// Decoder finished (loop=0). Do not keep rendering a stale/blank texture.
		bgv.texture = nil
		bgv.lastFrame = nil
		return nil
	}
	if frame != nil {
		// Upload the (possibly FFmpeg-scaled/padded) frame as-is.
		rect := frame.Bounds()
		w := int32(rect.Dx())
		h := int32(rect.Dy())
		if bgv.texture == nil || w != bgv.texture.GetWidth() || h != bgv.texture.GetHeight() {
			tex, err := gfx.newTexture(w, h, 32, true)
			if err != nil {
				LogMessage("[VRAM] failed to create video texture: " + err.Error() + "\n")
				return nil
			}
			bgv.texture = tex
			// Video textures are transient; the renderer's swap cache must not retain them.
			bgv.texture.MarkNonSwappable()
		}
		bgv.texture.SetData(frame.Pix)
		bgv.lastFrame = frame
	} else {
		// No new frame right now. Re-upload last to keep video visible.
		if bgv.lastFrame != nil {
			rect := bgv.lastFrame.Bounds()
			w := int32(rect.Dx())
			h := int32(rect.Dy())
			if bgv.texture == nil || w != bgv.texture.GetWidth() || h != bgv.texture.GetHeight() {
				tex, err := gfx.newTexture(w, h, 32, true)
				if err != nil {
					LogMessage("[VRAM] failed to create video texture: " + err.Error() + "\n")
					return nil
				}
				bgv.texture = tex
				bgv.texture.MarkNonSwappable()
			}
			bgv.texture.SetData(bgv.lastFrame.Pix)
		}
	}

	return nil
}

// Returns the latest due picture and skips older ones, so a slow draw can't stall the decoder
func (bgv *bgVideo) duePicture() (frame *image.RGBA, ok bool) {
	if bgv.buffering.Load() {
		return nil, true
	}
	bgv.clockMu.Lock()
	now := bgv.ptsAt(time.Now())
	bgv.clockMu.Unlock()
	for {
		if bgv.nextPicture.frame == nil {
			select {
			case picture, open := <-bgv.frameBuffer:
				if !open {
					return frame, frame != nil
				}
				bgv.nextPicture = picture
			default:
				return frame, true
			}
		}
		if bgv.nextPicture.pts > now {
			return frame, true
		}
		frame = bgv.nextPicture.frame
		bgv.nextPicture = videoPicture{}
	}
}

// Anchors the video clock: at wall time t the video shows pts
func (bgv *bgVideo) setClock(t time.Time, pts time.Duration) {
	bgv.clockMu.Lock()
	bgv.startWall, bgv.anchorPTS = t, pts
	bgv.clockMu.Unlock()
}

// Returns the video time at wall time t, frozen while paused. Caller holds clockMu
func (bgv *bgVideo) ptsAt(t time.Time) time.Duration {
	if !bgv.playing.Load() {
		return bgv.anchorPTS
	}
	return bgv.anchorPTS + time.Duration(float64(t.Sub(bgv.startWall))*bgv.speed)
}

// Returns the wall time at which the video reaches pts at the current speed
func (bgv *bgVideo) wallTimeOf(pts time.Duration) time.Time {
	bgv.clockMu.Lock()
	defer bgv.clockMu.Unlock()
	if bgv.speed <= 0 {
		return bgv.startWall.Add(pts - bgv.anchorPTS)
	}
	return bgv.startWall.Add(time.Duration(float64(pts-bgv.anchorPTS) / bgv.speed))
}

// Makes the video and its audio play at a speed relative to normal, so they slow down
// with the game. The audio pitch changes with it
func (bgv *bgVideo) SetSpeed(speed float64) {
	speed = math.Max(0.05, math.Min(speed, 4))
	if math.Abs(speed-bgv.speed) < 0.001 {
		return
	}
	// Re-anchor at the current video time so the picture doesn't jump
	now := time.Now()
	bgv.clockMu.Lock()
	bgv.anchorPTS, bgv.startWall = bgv.ptsAt(now), now
	bgv.speed = speed
	bgv.clockMu.Unlock()
	if bgv.resampler != nil {
		WithSpeakerLock(func() {
			bgv.resampler.SetRatio(bgv.baseRatio * speed)
		})
	}
}

// Toggles decode/audio production and freezes or resumes the presentation clock.
func (bgv *bgVideo) SetPlaying(on bool) {
	// Refresh even when playback state is unchanged (e.g. volume menu changes).
	bgv.updateAudioVolume()
	// A closed video can't resume. After a natural EOF the queued tail still plays.
	select {
	case <-bgv.quit:
		return
	default:
	}
	if on == bgv.playing.Load() {
		return
	}
	// Ensure we're attached to the mixer (it may have been cleared).
	if on && bgv.videoCtrl != nil && !bgv.inMixer {
		WithSpeakerLock(func() {
			sys.videoMixer.Add(bgv.videoCtrl)
		})
		bgv.inMixer = true
	}
	now := time.Now()
	bgv.clockMu.Lock()
	bgv.anchorPTS, bgv.startWall = bgv.ptsAt(now), now
	bgv.playing.Store(on)
	bgv.clockMu.Unlock()
	// Also pause/unpause the mixer-side ctrl for CPU savings.
	// While buffering, the decoder unpauses it together with the clock.
	if bgv.videoCtrl != nil {
		WithSpeakerLock(func() {
			bgv.videoCtrl.Paused = !on || bgv.buffering.Load()
		})
	}
}

// Controls whether decoded A/V is presented.
// When turning invisible, drain any queued audio so the mixer goes silent immediately.
func (bgv *bgVideo) SetVisible(on bool) {
	if on == bgv.visible.Load() {
		return
	}
	bgv.visible.Store(on)
	if !on {
		// Drop queued audio so the streamer outputs silence right away.
		drainAudio(bgv.audioBuffer)
		// Drop queued video frames so we don't re-upload a stale image later.
		drainFrames(bgv.frameBuffer)
		bgv.nextPicture = videoPicture{}
	}
}

// Rewinds streams to t=0 and clears pacing; playback remains paused.
func (bgv *bgVideo) Reset() {
	// The decoder rewinds itself, as it may be mid-packet. Set rewind first so old data can't end buffering
	bgv.rewind.Store(true)
	bgv.buffering.Store(true)
	// Purge any queued samples/frames (close-safe).
	drainAudio(bgv.audioBuffer)
	drainFrames(bgv.frameBuffer)
	bgv.nextPicture = videoPicture{}
	// Clear any pending samples in the Beep adapter (if present).
	if bgv.videoVol != nil {
		WithSpeakerLock(func() {
			if rs, ok := bgv.videoVol.Streamer.(*reisenAudioStreamer); ok {
				rs.pending = nil
				rs.closed = false
			}
		})
	}
	// Drop previously uploaded GPU texture and sticky frame to prevent flashes.
	bgv.texture = nil
	bgv.lastFrame = nil
}

// Builds a scale(+optional crop/pad)+format filtergraph string for FFmpeg.
func buildFFFilterGraph(sw, sh, ww, wh int, sm BgVideoScaleMode, sf BgVideoScaleFilter) string {
	if ww <= 0 || wh <= 0 || sw <= 0 || sh <= 0 {
		return ""
	}

	// Map our filter enum to FFmpeg scale flags.
	flag := "bicubic"
	switch sf {
	case SF_FastBilinear:
		flag = "fast_bilinear"
	case SF_Bilinear:
		flag = "bilinear"
	case SF_Bicubic:
		flag = "bicubic"
	case SF_Experimental:
		flag = "experimental"
	case SF_Neighbor:
		flag = "neighbor"
	case SF_Area:
		flag = "area"
	case SF_Bicublin:
		flag = "bicublin"
	case SF_Gauss:
		flag = "gauss"
	case SF_Sinc:
		flag = "sinc"
	case SF_Lanczos:
		flag = "lanczos"
	case SF_Spline:
		flag = "spline"
	}

	// Helpers
	scaleExact := func(w, h int) string {
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
		return fmt.Sprintf("scale=%d:%d:flags=%s", w, h, flag)
	}
	// Ask FFmpeg to keep AR and compute the other dimension; -2 keeps it even when needed.
	scaleToW := func(w int) string {
		if w < 1 {
			w = 1
		}
		return fmt.Sprintf("scale=%d:-2:flags=%s:force_divisible_by=2", w, flag)
	}
	scaleToH := func(h int) string {
		if h < 1 {
			h = 1
		}
		return fmt.Sprintf("scale=-2:%d:flags=%s:force_divisible_by=2", h, flag)
	}
	padCenter := func(w, h int) string {
		// Keep letterbox/pillarbox pixels transparent so a scaled alpha video
		// remains an overlay instead of introducing opaque black bars.
		return fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0", w, h)
	}
	// Center-crop vertically to a maximum height; no-op if ih<=h.
	cropCenterH := func(w, h int) string {
		// After width-constrained scale, iw≈w; keep width w, clamp height to h.
		return fmt.Sprintf("crop=%d:min(ih\\,%d):0:floor((ih-min(ih\\,%d))/2)", w, h, h)
	}
	// Center-crop horizontally to a maximum width; no-op if iw<=w.
	cropCenterW := func(w, h int) string {
		// After height-constrained scale, ih≈h; keep height h, clamp width to w.
		return fmt.Sprintf("crop=min(iw\\,%d):%d:floor((iw-min(iw\\,%d))/2):0", w, h, w)
	}

	var parts []string
	switch sm {
	case SM_None:
		// None: draw at native resolution, no scaling or padding.
		return ""

	case SM_Stretch:
		// Stretch: fill window exactly, distorting aspect ratio (no bars, no crop).
		parts = append(parts, scaleExact(ww, wh), "format=rgba")

	case SM_Fit:
		// Fit (contain): uniform scale so entire video fits inside window; add bars if needed.
		parts = append(parts,
			fmt.Sprintf("scale=%d:%d:flags=%s:force_original_aspect_ratio=decrease:force_divisible_by=2", ww, wh, flag),
			padCenter(ww, wh),
			"format=rgba",
		)

	case SM_FitWidth:
		// FitWidth: match window width; keep AR.
		// If height exceeds window -> center-crop vertically; if smaller -> pad vertically.
		parts = append(parts,
			scaleToW(ww),
			cropCenterH(ww, wh), // crops when ih>wh; no-op when ih<=wh
			padCenter(ww, wh),   // pads when ih<wh; no-op when ih>=wh
			"format=rgba",
		)

	case SM_FitHeight:
		// FitHeight: match window height; keep AR.
		// If width exceeds window -> center-crop horizontally; if smaller -> pad horizontally.
		parts = append(parts,
			scaleToH(wh),
			cropCenterW(ww, wh), // crops when iw>ww; no-op when iw<=ww
			padCenter(ww, wh),   // pads when iw<ww; no-op when iw>=ww
			"format=rgba",
		)

	case SM_ZoomFill:
		// ZoomFill (cover): uniform scale until content covers the window; center-crop overflow.
		parts = append(parts,
			fmt.Sprintf("scale=%d:%d:flags=%s:force_original_aspect_ratio=increase:force_divisible_by=2", ww, wh, flag),
			// Now both iw>=ww and ih>=wh, so crop center to the window.
			fmt.Sprintf("crop=%d:%d:floor((iw-%d)/2):floor((ih-%d)/2)", ww, wh, ww, wh),
			"format=rgba",
		)
	}

	return strings.Join(parts, ",")
}

// Applies the same dB mapping as BGM so video audio
// behaves like music but on a separate mixer path.
func (bgv *bgVideo) updateAudioVolume() {
	if bgv.videoVol == nil {
		return
	}
	// Match BGM.UpdateVolume logic:
	volume := Min(bgv.volume, sys.cfg.Sound.MaxBGMVolume)
	vol := -5 + float64(sys.cfg.Sound.BGMVolume)*0.06*
		(float64(sys.cfg.Sound.MasterVolume)/100.0)*
		(float64(volume)/100.0)*
		(float64(sys.focusSoundVolume)/100.0)
	if vol >= 1 {
		vol = 1
	}
	_, noMusic := sys.cmdFlags["-nomusic"]
	_, noSound := sys.cmdFlags["-nosound"]
	silent := vol <= -5 || bgv.muted || !bgv.visible.Load() || noMusic || noSound
	WithSpeakerLock(func() {
		bgv.videoVol.Volume = vol
		bgv.videoVol.Silent = silent
	})
}

// Call this when sys.videoMixer.Clear() is executed,
// so the next SetPlaying(true) can re-attach this stream.
func (bgv *bgVideo) MixerCleared() {
	bgv.inMixer = false
}

// Natural EOF keeps the streamer attached so the queued audio tail still plays.
func (bgv *bgVideo) detachAudio() {
	if bgv.videoCtrl != nil {
		WithSpeakerLock(func() {
			bgv.videoCtrl.Streamer = nil
		})
	}
	bgv.inMixer = false
}

// Stops decoding and frees resources. Safe to call multiple times.
func (bgv *bgVideo) Close() {
	// Quiesce producers and renderer first.
	bgv.SetPlaying(false)
	bgv.SetVisible(false)
	bgv.detachAudio()
	// Signal goroutine to exit; cleanup happens there.
	if bgv.quit != nil {
		select {
		case <-bgv.quit:
		default:
			close(bgv.quit)
		}
	}
	// Also release presentation data when decoding already ended at EOF.
	bgv.texture = nil
	bgv.lastFrame = nil
	drainFrames(bgv.frameBuffer)
	drainAudio(bgv.audioBuffer)
}
