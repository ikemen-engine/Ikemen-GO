//go:build js

// The pinned FLAC dependency imports terminal syscalls unavailable on js.
package main

import (
	"io"

	"github.com/ikemen-engine/beep/v2"
)

func flacDecode(f io.ReadSeekCloser) (beep.StreamSeekCloser, beep.Format, error) {
	return nil, beep.Format{}, Error("FLAC audio is not supported in the browser build")
}
