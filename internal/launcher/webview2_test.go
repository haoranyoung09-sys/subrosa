package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"subrosa/assets"
)

func TestFindWebView2DLLPicksHighestVersion(t *testing.T) {
	base := t.TempDir()
	oldDLL := filepath.Join(base, "158.0.10.2", "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
	newDLL := filepath.Join(base, "159.0.4402.78", "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
	incompleteDir := filepath.Join(base, "160.0.0.1", "EBWebView", "x64")

	for _, p := range []string{oldDLL, newDLL} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("dll"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Version 160 folder without the actual DLL must be skipped
	if err := os.MkdirAll(incompleteDir, 0o700); err != nil {
		t.Fatal(err)
	}

	got, ok := FindWebView2DLL([]string{filepath.Join(t.TempDir(), "missing"), base}, "x64")
	if !ok || got != newDLL {
		t.Fatalf("FindWebView2DLL = (%q, %v), want (%q, true)", got, ok, newDLL)
	}

	if gotNone, okNone := FindWebView2DLL([]string{filepath.Join(t.TempDir(), "none")}, "x64"); okNone || gotNone != "" {
		t.Fatalf("expected empty result when missing, got (%q, %v)", gotNone, okNone)
	}
}

func TestParseICOFrameExtractsEmbeddedSubrosaPNGFrames(t *testing.T) {
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

	for _, sz := range []int{16, 32, 48, 256} {
		frame, err := ParseICOFrame(assets.IconICO, sz)
		if err != nil {
			t.Fatalf("ParseICOFrame(%d): %v", sz, err)
		}
		if !bytes.HasPrefix(frame, pngSig) {
			t.Fatalf("frame for size %d does not start with PNG signature", sz)
		}
	}

	if _, err := ParseICOFrame([]byte{0, 0, 1}, 32); err == nil {
		t.Fatalf("expected error for truncated ICO header")
	}
}
