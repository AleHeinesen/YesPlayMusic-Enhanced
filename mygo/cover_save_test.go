package main

import "testing"

func TestSanitizeCoverFileNameAndExt(t *testing.T) {
	if got := sanitizeCoverFileName(`A/B:C*?"<>|D`, ".png"); got != "A-B-C-D.png" {
		t.Fatalf("sanitizeCoverFileName = %q, want A-B-C-D.png", got)
	}
	if got := sanitizeCoverFileName("   ...  ", ".jpg"); got != "cover.jpg" {
		t.Fatalf("empty sanitizeCoverFileName = %q, want cover.jpg", got)
	}
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if got := coverFileExt(pngHeader); got != ".png" {
		t.Fatalf("coverFileExt(png) = %q, want .png", got)
	}
	if got := coverFileExt([]byte{0xff, 0xd8, 0xff, 0xe0}); got != ".jpg" {
		t.Fatalf("coverFileExt(jpg) = %q, want .jpg", got)
	}
}
