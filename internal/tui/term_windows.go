//go:build windows

package tui

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procSetConsoleOutputCP         = kernel32.NewProc("SetConsoleOutputCP")
	procGetConsoleOutputCP         = kernel32.NewProc("GetConsoleOutputCP")
)

const (
	enableProcessedInput      = 0x0001
	enableLineInput           = 0x0002
	enableEchoInput           = 0x0004
	enableVirtualTerminalIn   = 0x0200
	enableProcessedOutput     = 0x0001
	enableVirtualTerminalProc = 0x0004
)

type coord struct{ x, y int16 }
type smallRect struct{ left, top, right, bottom int16 }
type consoleScreenBufferInfo struct {
	size              coord
	cursorPosition    coord
	attributes        uint16
	window            smallRect
	maximumWindowSize coord
}

func getMode(h syscall.Handle) (uint32, bool) {
	var m uint32
	r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&m)))
	return m, r != 0
}

func setMode(h syscall.Handle, m uint32) bool {
	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(m))
	return r != 0
}

func enableRaw() (func(), error) {
	hin, hout := syscall.Handle(os.Stdin.Fd()), syscall.Handle(os.Stdout.Fd())
	inMode, ok1 := getMode(hin)
	outMode, ok2 := getMode(hout)
	if !ok1 || !ok2 {
		return nil, ErrNotTerminal
	}
	var oldCP uintptr
	oldCP, _, _ = procGetConsoleOutputCP.Call()
	procSetConsoleOutputCP.Call(65001)

	newOut := outMode | enableProcessedOutput | enableVirtualTerminalProc
	if !setMode(hout, newOut) {
		procSetConsoleOutputCP.Call(oldCP)
		return nil, &vtError{}
	}
	newIn := (inMode &^ (enableLineInput | enableEchoInput | enableProcessedInput)) | enableVirtualTerminalIn
	if !setMode(hin, newIn) {
		setMode(hout, outMode)
		procSetConsoleOutputCP.Call(oldCP)
		return nil, &vtError{}
	}
	return func() {
		setMode(hin, inMode)
		setMode(hout, outMode)
		if oldCP != 0 {
			procSetConsoleOutputCP.Call(oldCP)
		}
	}, nil
}

type vtError struct{}

func (*vtError) Error() string {
	return "this console does not support ANSI escape sequences (Windows 10 or newer is required)"
}

func termSize() (int, int) {
	var info consoleScreenBufferInfo
	r, _, _ := procGetConsoleScreenBufferInfo.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 0, 0
	}
	return int(info.window.right-info.window.left) + 1, int(info.window.bottom-info.window.top) + 1
}
