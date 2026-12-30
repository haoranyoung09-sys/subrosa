package launcher

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const defaultLoopbackAddr = "127.0.0.1:8080"

// Endpoint describes how the desktop launcher spawns and probes the local Subrosa server.
type Endpoint struct {
	ChildEnvAddr string
	Port         string
	HealthURL    string
	AppURL       string
}

// ResolveEndpoint converts SUBROSA_ADDR into a loopback health/app URL and the child SUBROSA_ADDR value.
// When envAddr is empty, ChildEnvAddr defaults to 127.0.0.1:8080 to avoid triggering Windows Firewall prompts.
func ResolveEndpoint(envAddr string) (Endpoint, error) {
	trimmed := strings.TrimSpace(envAddr)
	childAddr := trimmed
	if childAddr == "" {
		childAddr = defaultLoopbackAddr
	}

	host, portStr, err := net.SplitHostPort(childAddr)
	if err != nil {
		return Endpoint{}, fmt.Errorf("invalid SUBROSA_ADDR %q: %w", envAddr, err)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return Endpoint{}, fmt.Errorf("invalid port in SUBROSA_ADDR %q", envAddr)
	}

	probeHost := strings.TrimSpace(host)
	switch probeHost {
	case "", "0.0.0.0", "::", "*":
		probeHost = "127.0.0.1"
	}
	hostPort := net.JoinHostPort(probeHost, portStr)
	baseURL := "http://" + hostPort

	return Endpoint{
		ChildEnvAddr: childAddr,
		Port:         portStr,
		HealthURL:    baseURL + "/api/health",
		AppURL:       baseURL,
	}, nil
}

// DefaultBrowserCandidates returns Chromium-family browser executable paths ordered by preference on Windows:
// Microsoft Edge -> Google Chrome -> Brave.
func DefaultBrowserCandidates() []string {
	pf86 := os.Getenv("ProgramFiles(x86)")
	pf := os.Getenv("ProgramFiles")
	localApp := os.Getenv("LOCALAPPDATA")

	var out []string
	addIfBase := func(base string, parts ...string) {
		if strings.TrimSpace(base) == "" {
			return
		}
		out = append(out, filepath.Join(append([]string{base}, parts...)...))
	}

	// Microsoft Edge
	addIfBase(pf86, "Microsoft", "Edge", "Application", "msedge.exe")
	addIfBase(pf, "Microsoft", "Edge", "Application", "msedge.exe")
	addIfBase(localApp, "Microsoft", "Edge", "Application", "msedge.exe")

	// Google Chrome
	addIfBase(pf, "Google", "Chrome", "Application", "chrome.exe")
	addIfBase(pf86, "Google", "Chrome", "Application", "chrome.exe")
	addIfBase(localApp, "Google", "Chrome", "Application", "chrome.exe")

	// Brave
	addIfBase(pf, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")
	addIfBase(pf86, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")
	addIfBase(localApp, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")

	return out
}

// FindChromiumBrowser returns the first existing non-directory executable path from candidates.
func FindChromiumBrowser(candidates []string, statFn func(string) (os.FileInfo, error)) (string, bool) {
	if statFn == nil {
		statFn = os.Stat
	}
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		info, err := statFn(candidate)
		if err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}
