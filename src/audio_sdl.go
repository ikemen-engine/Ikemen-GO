// This replaces the "final mix" from a beep speaker
// and wraps it in a similar interface for use with SDL
package main

import (
	"math"
	"sync"
	"time"

	"github.com/ikemen-engine/beep/v2"
	"github.com/veandco/go-sdl2/sdl"
)

type AudioSink interface {
	Init(sr beep.SampleRate, bufferSize int) error
	Play(s beep.Streamer)
	Lock()
	Unlock()
	Close()
	FillAudio()
	SampleDelayLocked(at time.Time) int64
}

var speaker AudioSink

type SDLSpeaker struct {
	dev             sdl.AudioDeviceID
	mixer           *beep.Mixer
	mu              sync.Mutex
	sampleRate      beep.SampleRate
	bufferSize      int
	chunkSize       int // frames mixed per Stream() call
	buf             [][2]float64
	pcmBuf          []byte
	mixedSamples    int64     // total audio frames mixed and queued
	scheduleLatency int64     // fixed scheduling offset (in samples)
	streamOrigin    time.Time // smoothed wall clock time of sample 0
	clockReady      bool
}

func floatToS16(v float64) int16 {
	if v > 1 {
		v = 1
	} else if v < -1 {
		v = -1
	}
	return int16(v * 32767)
}

func (s *SDLSpeaker) Init(sampleRate beep.SampleRate, bufferSize int) error {
	s.sampleRate = sampleRate
	s.mixer = &beep.Mixer{}
	s.chunkSize = min(bufferSize, 512)
	s.buf = make([][2]float64, s.chunkSize)
	s.bufferSize = bufferSize
	s.pcmBuf = make([]byte, s.chunkSize*4)
	// cover target queue + one refill chunk + one SDL pull period so targetSample >= mixedSamples
	s.scheduleLatency = int64(s.bufferSize + s.chunkSize*2)

	spec := sdl.AudioSpec{
		Freq:     int32(s.sampleRate),
		Format:   sdl.AUDIO_S16SYS,
		Channels: 2,
		Samples:  uint16(s.chunkSize),
	}

	dev, err := sdl.OpenAudioDevice("", false, &spec, nil, 0)
	if err != nil {
		return err
	}

	s.dev = dev
	sdl.ClearQueuedAudio(s.dev)
	sdl.PauseAudioDevice(s.dev, false)

	// Start the audio pushing thread
	SafeGo(func() {
		for true {
			s.FillAudio()
			time.Sleep(time.Millisecond * 17) // prevents fans from going crazy on Android handhelds
		}
	})

	return nil
}

// Updates the speaker's streamOrigin
// the caller of this should have the speaker mutex
func (s *SDLSpeaker) UpdateClockLocked(now time.Time, queuedFrames int64) {
	if s.sampleRate <= 0 {
		return // avoid divide by 0 and other weirdness
	}
	playedSamples := s.mixedSamples - queuedFrames
	if playedSamples < 0 {
		playedSamples = 0
	}
	playedDuration := time.Duration(float64(playedSamples) / float64(s.sampleRate) * float64(time.Second))
	estOrigin := now.Add(-playedDuration)
	if !s.clockReady {
		s.streamOrigin = estOrigin
		s.clockReady = true
		return
	}
	err := estOrigin.Sub(s.streamOrigin)
	if err > 100*time.Millisecond || err < -100*time.Millisecond {
		s.streamOrigin = estOrigin // actual stall/sleep-resume, resync now
	} else {
		s.streamOrigin = s.streamOrigin.Add(err / 256) // averages out the sawtooth
	}
}

// Returns how many samples from the current mix head an audio event triggered at "at" should wait before taking effect.
// The CALLER of this method MUST hold speaker lock
func (s *SDLSpeaker) SampleDelayLocked(at time.Time) int64 {
	if !s.clockReady || s.sampleRate <= 0 {
		return 0
	}
	streamSample := int64(math.Round(at.Sub(s.streamOrigin).Seconds() * float64(s.sampleRate)))
	targetSample := streamSample + s.scheduleLatency
	delay := targetSample - s.mixedSamples
	if delay < 0 {
		return 0
	}
	maxDelay := s.scheduleLatency * 2
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}

func (s *SDLSpeaker) FillAudio() {
	s.mu.Lock()

	// Convenience method to check 0 device
	devCheck := func() bool {
		if s.dev == 0 {
			s.mu.Unlock()
			return true
		}
		return false
	}
	if devCheck() {
		return
	}

	targetBytes := uint32(s.bufferSize * 4)
	queuedBytes := sdl.GetQueuedAudioSize(s.dev)
	s.UpdateClockLocked(time.Now(), int64(queuedBytes/4))
	s.mu.Unlock()

	for queuedBytes < targetBytes {
		s.mu.Lock()
		if devCheck() {
			return
		}
		n, _ := s.mixer.Stream(s.buf[:s.chunkSize])
		if n == 0 {
			s.mu.Unlock()
			return
		}

		for i := 0; i < n; i++ {
			l := floatToS16(s.buf[i][0])
			r := floatToS16(s.buf[i][1])

			s.pcmBuf[i*4] = byte(l)
			s.pcmBuf[i*4+1] = byte(l >> 8)
			s.pcmBuf[i*4+2] = byte(r)
			s.pcmBuf[i*4+3] = byte(r >> 8)
		}

		if err := sdl.QueueAudio(s.dev, s.pcmBuf[:n*4]); err != nil {
			s.mu.Unlock()
			return
		}
		s.mixedSamples += int64(n)
		queuedBytes += uint32(n * 4)
		s.mu.Unlock()
	}
}

func (s *SDLSpeaker) Play(st beep.Streamer) {
	s.mu.Lock()
	s.mixer.Add(st)
	s.mu.Unlock()
}

func (s *SDLSpeaker) Lock()   { s.mu.Lock() }
func (s *SDLSpeaker) Unlock() { s.mu.Unlock() }

func (s *SDLSpeaker) Close() {
	s.mu.Lock()
	if s.dev != 0 {
		sdl.CloseAudioDevice(s.dev)
		s.dev = 0
	}
	s.mu.Unlock()
}
