//go:build windows

package launcher

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

const (
	createNoWindow          = 0x08000000
	processQueryLimitedInfo = 0x1000
	stillActive             = 259
	mbOK                    = 0x00000000
	mbIconError             = 0x00000010
	waitObject0             = 0x00000000
	waitAbandoned           = 0x00000080
	waitTimeout             = 0x00000102
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procGetExitCodeProc = kernel32DLL.NewProc("GetExitCodeProcess")
	procGetProcessTimes = kernel32DLL.NewProc("GetProcessTimes")
	procCreateMutexW    = kernel32DLL.NewProc("CreateMutexW")
	procReleaseMutex    = kernel32DLL.NewProc("ReleaseMutex")
	user32DLL           = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW     = user32DLL.NewProc("MessageBoxW")

	inProcLocksMu sync.Mutex
	inProcLocks   = map[string]*sync.Mutex{}
)

func localMutexForKey(key string) *sync.Mutex {
	inProcLocksMu.Lock()
	defer inProcLocksMu.Unlock()
	mu, ok := inProcLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		inProcLocks[key] = mu
	}
	return mu
}

// WithStateLock serializes startup and shutdown state transitions both across processes (via a named
// Windows kernel mutex Local\SubrosaDesktop-<port>) and across goroutines inside the same process.
func WithStateLock(ctx context.Context, _ string, port string, fn func() error) error {
	name := `Local\SubrosaDesktop-` + port
	localMu := localMutexForKey(name)

	// Acquire in-process mutex first (respecting ctx via a brief polling loop only if contended,
	// or simply locking directly since callers hold the lock briefly).
	localMu.Lock()
	defer localMu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return fmt.Errorf("create mutex %s: %w", name, callErr)
	}
	handle := syscall.Handle(h)
	defer func() { _ = syscall.CloseHandle(handle) }()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		ev, err := syscall.WaitForSingleObject(handle, 50)
		if err != nil {
			return fmt.Errorf("wait mutex %s: %w", name, err)
		}
		if ev == waitObject0 || ev == waitAbandoned {
			break
		}
		if ev != waitTimeout {
			return fmt.Errorf("unexpected mutex wait result %d for %s", ev, name)
		}
	}
	defer func() { _, _, _ = procReleaseMutex.Call(uintptr(handle)) }()

	return fn()
}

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

// ProcessIdentity reports whether pid is active and returns its Win32 creation FILETIME string
// so callers can distinguish the original managed process from a later unrelated process reusing the PID.
func ProcessIdentity(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return "", false
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	var exitCode uint32
	r1, _, _ := procGetExitCodeProc.Call(uintptr(h), uintptr(unsafe.Pointer(&exitCode)))
	if r1 == 0 || exitCode != stillActive {
		return "", false
	}

	var createTime, exitTime, kernelTime, userTime syscall.Filetime
	r2, _, _ := procGetProcessTimes.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&createTime)),
		uintptr(unsafe.Pointer(&exitTime)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	)
	if r2 == 0 {
		return "", true
	}
	ticks := uint64(createTime.HighDateTime)<<32 | uint64(createTime.LowDateTime)
	return strconv.FormatUint(ticks, 10), true
}

// IsPIDAlive reports whether a Windows process with the given PID is still active.
func IsPIDAlive(pid int) bool {
	_, alive := ProcessIdentity(pid)
	return alive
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
