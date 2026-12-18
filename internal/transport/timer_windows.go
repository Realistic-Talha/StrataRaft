//go:build windows

package transport

import "syscall"

// Raise the Windows timer resolution to 1 ms. Without it time.Sleep overshoots
// by up to tens of milliseconds at the tail, which would swamp the emulated
// wide-area delays.
func init() {
	syscall.NewLazyDLL("winmm.dll").NewProc("timeBeginPeriod").Call(1)
}
