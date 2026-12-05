//go:build windows

package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// osPreferredLanguage returns a BCP-47-like tag via Win32, e.g. "en-US".
func osPreferredLanguage() string {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetUserDefaultLocaleName")
	const LOCALE_NAME_MAX_LENGTH = 85
	buf := make([]uint16, LOCALE_NAME_MAX_LENGTH)
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return ""
	}
	n := int(r) // includes NUL
	if n <= 1 || n > len(buf) {
		return ""
	}
	return string(utf16.Decode(buf[:n-1])) // strip NUL
}

// Returns the Windows ANSI code page, which Mugen uses for file names
func systemCodePage() encoding.Encoding {
	acp, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetACP").Call()
	switch acp {
	case 874:
		return charmap.Windows874
	case 932:
		return japanese.ShiftJIS
	case 936:
		return simplifiedchinese.GBK
	case 949:
		return korean.EUCKR
	case 950:
		return traditionalchinese.Big5
	case 1250:
		return charmap.Windows1250
	case 1251:
		return charmap.Windows1251
	case 1252:
		return charmap.Windows1252
	case 1253:
		return charmap.Windows1253
	case 1254:
		return charmap.Windows1254
	case 1255:
		return charmap.Windows1255
	case 1256:
		return charmap.Windows1256
	case 1257:
		return charmap.Windows1257
	case 1258:
		return charmap.Windows1258
	}
	return nil
}
