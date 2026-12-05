//go:build linux

package main

import (
	"os"
	"strings"

	"golang.org/x/text/encoding"
)

// osPreferredLanguage returns a locale-ish tag from env (Linux).
func osPreferredLanguage() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Linux has no ANSI code page
func systemCodePage() encoding.Encoding { return nil }
