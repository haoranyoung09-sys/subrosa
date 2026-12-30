//go:build !windows

package launcher

import "errors"

// WindowConfig describes a standalone native WebView2 desktop window.
type WindowConfig struct {
	Title      string
	AppURL     string
	DataDir    string
	WebViewDLL string
	IconICO    []byte
}

// RunNativeWindow is only supported on Windows.
func RunNativeWindow(_ WindowConfig) error {
	return errors.New("native WebView2 desktop window is only supported on Windows")
}
