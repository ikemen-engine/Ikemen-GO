//go:build !js

package main

import (
	"io"

	"github.com/ikemen-engine/beep/v2"
	"github.com/ikemen-engine/beep/v2/flac"
)

func flacDecode(f io.ReadSeekCloser) (beep.StreamSeekCloser, beep.Format, error) {
	return flac.Decode(f)
}
