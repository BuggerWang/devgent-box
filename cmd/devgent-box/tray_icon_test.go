package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestBuildTrayIconPNG(t *testing.T) {
	data := buildTrayIconPNG()
	if len(data) < 100 {
		t.Fatalf("expected non-empty PNG icon, got %d bytes", len(data))
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("failed to decode generated tray icon PNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("expected 32x32 icon, got %dx%d", b.Dx(), b.Dy())
	}
	// Verify center pixel is bright white highlight
	r, g, bl, a := img.At(16, 16).RGBA()
	if a == 0 || r < 0xC000 || g < 0xC000 || bl < 0xC000 {
		t.Fatalf("expected bright center node pixel, got rgba=(%d,%d,%d,%d)", r, g, bl, a)
	}
}

func TestFormatUIURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:7420": "http://127.0.0.1:7420",
		"0.0.0.0:7420":   "http://127.0.0.1:7420",
		":7420":          "http://127.0.0.1:7420",
		"[::]:7420":      "http://127.0.0.1:7420",
		"localhost:8080": "http://localhost:8080",
	}
	for in, want := range cases {
		if got := formatUIURL(in); got != want {
			t.Fatalf("formatUIURL(%q) = %q, want %q", in, got, want)
		}
	}
}
