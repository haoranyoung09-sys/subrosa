package launcher

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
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

// NewLocalHTTPClient returns an HTTP client for local health probes that explicitly bypasses any system/env proxy.
func NewLocalHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 350 * time.Millisecond
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}
}
