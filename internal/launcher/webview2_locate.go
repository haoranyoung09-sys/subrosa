package launcher

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const webView2CoreDLL = "EmbeddedBrowserWebView.dll"

// WebView2Arch maps Go's GOARCH to Microsoft Edge WebView2's EBWebView architecture folder name.
func WebView2Arch() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64"
	case "386":
		return "x86"
	default:
		return "x64"
	}
}

// DefaultWebView2SearchDirs returns standard Windows installation directories for the
// Microsoft Edge WebView2 Runtime (falling back to installed Microsoft Edge application folders).
func DefaultWebView2SearchDirs() []string {
	pf86 := os.Getenv("ProgramFiles(x86)")
	pf := os.Getenv("ProgramFiles")
	localApp := os.Getenv("LOCALAPPDATA")

	var dirs []string
	addIfBase := func(base string, parts ...string) {
		if strings.TrimSpace(base) == "" {
			return
		}
		dirs = append(dirs, filepath.Join(append([]string{base}, parts...)...))
	}

	// Dedicated Evergreen WebView2 Runtime (preferred)
	addIfBase(pf86, "Microsoft", "EdgeWebView", "Application")
	addIfBase(pf, "Microsoft", "EdgeWebView", "Application")
	addIfBase(localApp, "Microsoft", "EdgeWebView", "Application")

	// Fallback: Chromium Edge runtime shares the identical EBWebView DLL
	addIfBase(pf86, "Microsoft", "Edge", "Application")
	addIfBase(pf, "Microsoft", "Edge", "Application")
	addIfBase(localApp, "Microsoft", "Edge", "Application")

	return dirs
}

// FindWebView2DLL scans candidate Application directories for version subfolders containing
// EBWebView/<arch>/EmbeddedBrowserWebView.dll and returns the highest semantic version found.
func FindWebView2DLL(searchDirs []string, arch string) (string, bool) {
	if strings.TrimSpace(arch) == "" {
		arch = WebView2Arch()
	}

	var bestPath string
	var bestVer []int

	for _, root := range searchDirs {
		if strings.TrimSpace(root) == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			ver, ok := parseNumericVersion(entry.Name())
			if !ok {
				continue
			}
			candidate := filepath.Join(root, entry.Name(), "EBWebView", arch, webView2CoreDLL)
			info, sErr := os.Stat(candidate)
			if sErr != nil || info.IsDir() {
				continue
			}
			if bestPath == "" || compareVersion(ver, bestVer) > 0 {
				bestPath = candidate
				bestVer = ver
			}
		}
		// Prefer the first search root that actually yields a valid runtime (e.g., EdgeWebView before Edge).
		if bestPath != "" {
			return bestPath, true
		}
	}

	return "", false
}

func parseNumericVersion(name string) ([]int, bool) {
	parts := strings.Split(name, ".")
	if len(parts) < 2 {
		return nil, false
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func compareVersion(a, b []int) int {
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		var av, bv int
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}
