//go:build !android && !ios

package main

func platformInit() bool {
	sys.baseDir = "./"
	return true
}

func platformInitSubSystems() {}
