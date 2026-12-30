//go:build windows

package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	createNoWindow          = 0x08000000
	processQueryLimitedInfo = 0x1000
	stillActive             = 259
	mbOK                    = 0x00000000
	mbIconError             = 0x00000010
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procGetExitCodeProc = kernel32DLL.NewProc("GetExitCodeProcess")
	user32DLL           = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW     = user32DLL.NewProc("MessageBoxW")
)

// StartHiddenServer starts subrosa.exe silently without creating a console window.
func StartHiddenServer(exePath string, extraEnv []string) (int, error) {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start hidden server %s: %w", exePath, err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

// IsPIDAlive reports whether a Windows process with the given PID is still active.
func IsPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	var exitCode uint32
	r1, _, _ := procGetExitCodeProc.Call(uintptr(h), uintptr(unsafe.Pointer(&exitCode)))
	if r1 == 0 {
		return false
	}
	return exitCode == stillActive
}

// TerminatePID stops the given Windows process immediately.
func TerminatePID(pid int) error {
	if pid <= 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// ShowErrorDialog displays a native Windows modal error dialog (no console required).
func ShowErrorDialog(title, message string) {
	tPtr, err1 := syscall.UTF16PtrFromString(title)
	mPtr, err2 := syscall.UTF16PtrFromString(message)
	if err1 != nil || err2 != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(mPtr)),
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(mbOK|mbIconError),
	)
}
