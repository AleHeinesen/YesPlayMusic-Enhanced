package platform

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/skip2/go-qrcode"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

var (
	shareFontOnce sync.Once
	shareFontRaw  *opentype.Font
)

func loadSystemShareFont() *opentype.Font {
	shareFontOnce.Do(func() {
		var paths []string
		switch runtime.GOOS {
		case "darwin":
			paths = []string{
				"/System/Library/Fonts/PingFang.ttc",
				"/System/Library/Fonts/Hiragino Sans GB.ttc",
				"/System/Library/Fonts/STHeiti Medium.ttc",
				"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
				"/System/Library/Fonts/Helvetica.ttc",
			}
		case "windows":
			paths = []string{
				`C:\Windows\Fonts\msyh.ttc`,
				`C:\Windows\Fonts\msyhbd.ttc`,
				`C:\Windows\Fonts\simhei.ttf`,
				`C:\Windows\Fonts\segoeui.ttf`,
			}
		default:
			paths = []string{
				"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			}
		}
		for _, p := range paths {
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if col, err := opentype.ParseCollection(raw); err == nil && col.NumFonts() > 0 {
				if f, err := col.Font(0); err == nil {
					shareFontRaw = f
					return
				}
			}
			if f, err := opentype.Parse(raw); err == nil {
				shareFontRaw = f
				return
			}
		}
	})
	return shareFontRaw
}

func shareFace(size float64) font.Face {
	if f := loadSystemShareFont(); f != nil {
		if face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingFull,
		}); err == nil {
			return face
		}
	}
	return basicfont.Face7x13
}

// BuildShareCardPNG renders a clean high-resolution share poster PNG for t
// containing its cover art, title, artist, album, and a scannable QR code
// (when a share URL exists).
func BuildShareCardPNG(t *model.Track, coverBytes []byte) ([]byte, error) {
	const (
		cardW  = 900
		cardH  = 1240
		pad    = 70
		coverS = 760
	)

	var coverImg image.Image
	if len(coverBytes) > 0 {
		if img, _, err := image.Decode(bytes.NewReader(coverBytes)); err == nil {
			coverImg = img
		}
	}

	bgTop, bgBot := deriveCardGradient(coverImg)
	dst := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
	for y := 0; y < cardH; y++ {
		f := float64(y) / float64(cardH-1)
		c := lerpColor(bgTop, bgBot, f)
		for x := 0; x < cardW; x++ {
			dst.SetRGBA(x, y, c)
		}
	}

	// Draw cover image centered in rounded square at (pad, pad).
	coverRect := image.Rect(pad, pad, pad+coverS, pad+coverS)
	if coverImg != nil {
		scaled := image.NewRGBA(image.Rect(0, 0, coverS, coverS))
		srcBounds := squareCrop(coverImg.Bounds())
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), coverImg, srcBounds, draw.Src, nil)
		drawRounded(dst, coverRect, scaled, 32)
	} else {
		fillRounded(dst, coverRect, color.RGBA{R: 48, G: 48, B: 56, A: 255}, 32)
	}

	// Bottom info area: text on left, QR code box on right (when URL exists).
	shareURL := model.TrackShareURL(t)
	qrBoxSize := 180
	textRight := cardW - pad
	if shareURL != "" {
		textRight = cardW - pad - qrBoxSize - 28
		if q, err := qrcode.New(shareURL, qrcode.Medium); err == nil {
			q.DisableBorder = true
			qrX := cardW - pad - qrBoxSize
			qrY := pad + coverS + 56
			qrOuter := image.Rect(qrX, qrY, qrX+qrBoxSize, qrY+qrBoxSize)
			fillRounded(dst, qrOuter, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 20)
			qrInner := 148
			qrImg := q.Image(qrInner)
			off := (qrBoxSize - qrInner) / 2
			draw.Draw(dst, image.Rect(qrX+off, qrY+off, qrX+off+qrInner, qrY+off+qrInner), qrImg, image.Point{}, draw.Src)
		}
	}

	maxTextW := textRight - pad
	titleFace := shareFace(40)
	artistFace := shareFace(26)
	albumFace := shareFace(20)
	brandFace := shareFace(18)

	y := pad + coverS + 94
	title := ""
	artist := ""
	album := ""
	if t != nil {
		title = strings.TrimSpace(t.Title)
		artist = strings.TrimSpace(t.ArtistNames())
		album = strings.TrimSpace(t.Album.Name)
	}
	if title != "" {
		lines := wrapText(titleFace, title, maxTextW, 2)
		for _, line := range lines {
			drawString(dst, titleFace, pad, y, color.RGBA{R: 255, G: 255, B: 255, A: 255}, line)
			y += 50
		}
	}
	if artist != "" {
		y += 6
		drawString(dst, artistFace, pad, y, color.RGBA{R: 235, G: 235, B: 245, A: 215}, truncateText(artistFace, artist, maxTextW))
		y += 38
	}
	if album != "" {
		drawString(dst, albumFace, pad, y, color.RGBA{R: 210, G: 210, B: 225, A: 165}, truncateText(albumFace, album, maxTextW))
	}

	// Subtle bottom divider & watermark.
	divY := cardH - 86
	for x := pad; x < cardW-pad; x++ {
		dst.SetRGBA(x, divY, color.RGBA{R: 255, G: 255, B: 255, A: 28})
	}
	drawString(dst, brandFace, pad, cardH-42, color.RGBA{R: 255, G: 255, B: 255, A: 140}, "YesPlayMusic Enhanced")

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func deriveCardGradient(img image.Image) (color.RGBA, color.RGBA) {
	if img == nil {
		return color.RGBA{R: 32, G: 32, B: 40, A: 255}, color.RGBA{R: 16, G: 16, B: 20, A: 255}
	}
	b := img.Bounds()
	stepX := max(1, b.Dx()/24)
	stepY := max(1, b.Dy()/24)
	var sumR, sumG, sumB, n uint64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			sumR += uint64(r >> 8)
			sumG += uint64(g >> 8)
			sumB += uint64(bl >> 8)
			n++
		}
	}
	if n == 0 {
		return color.RGBA{R: 32, G: 32, B: 40, A: 255}, color.RGBA{R: 16, G: 16, B: 20, A: 255}
	}
	avgR := float64(sumR) / float64(n)
	avgG := float64(sumG) / float64(n)
	avgB := float64(sumB) / float64(n)
	// Darken average color strongly so white typography is always crisp.
	top := color.RGBA{
		R: uint8(math.Min(82, avgR*0.38+16)),
		G: uint8(math.Min(82, avgG*0.38+16)),
		B: uint8(math.Min(92, avgB*0.42+20)),
		A: 255,
	}
	bot := color.RGBA{
		R: uint8(math.Min(36, avgR*0.16+10)),
		G: uint8(math.Min(36, avgG*0.16+10)),
		B: uint8(math.Min(42, avgB*0.18+12)),
		A: 255,
	}
	return top, bot
}

func lerpColor(a, b color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
		A: 255,
	}
}

func squareCrop(r image.Rectangle) image.Rectangle {
	w, h := r.Dx(), r.Dy()
	if w == h {
		return r
	}
	if w > h {
		off := (w - h) / 2
		return image.Rect(r.Min.X+off, r.Min.Y, r.Min.X+off+h, r.Max.Y)
	}
	off := (h - w) / 2
	return image.Rect(r.Min.X, r.Min.Y+off, r.Max.X, r.Min.Y+off+w)
}

func roundedMaskAlpha(x, y, w, h, r int) uint8 {
	dx, dy := 0, 0
	if x < r && y < r {
		dx, dy = r-x, r-y
	} else if x >= w-r && y < r {
		dx, dy = x-(w-r-1), r-y
	} else if x < r && y >= h-r {
		dx, dy = r-x, y-(h-r-1)
	} else if x >= w-r && y >= h-r {
		dx, dy = x-(w-r-1), y-(h-r-1)
	} else {
		return 255
	}
	dist := math.Hypot(float64(dx), float64(dy))
	if dist <= float64(r)-0.5 {
		return 255
	}
	if dist >= float64(r)+0.5 {
		return 0
	}
	return uint8(math.Round((float64(r) + 0.5 - dist) * 255))
}

func drawRounded(dst *image.RGBA, rect image.Rectangle, src *image.RGBA, radius int) {
	w, h := rect.Dx(), rect.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := roundedMaskAlpha(x, y, w, h, radius)
			if a == 0 {
				continue
			}
			sc := src.RGBAAt(x, y)
			if a == 255 {
				dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, sc)
				continue
			}
			dc := dst.RGBAAt(rect.Min.X+x, rect.Min.Y+y)
			fa := float64(a) / 255.0
			dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, color.RGBA{
				R: uint8(float64(sc.R)*fa + float64(dc.R)*(1-fa)),
				G: uint8(float64(sc.G)*fa + float64(dc.G)*(1-fa)),
				B: uint8(float64(sc.B)*fa + float64(dc.B)*(1-fa)),
				A: 255,
			})
		}
	}
}

func fillRounded(dst *image.RGBA, rect image.Rectangle, c color.RGBA, radius int) {
	w, h := rect.Dx(), rect.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := roundedMaskAlpha(x, y, w, h, radius)
			if a == 0 {
				continue
			}
			if a == 255 {
				dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, c)
				continue
			}
			dc := dst.RGBAAt(rect.Min.X+x, rect.Min.Y+y)
			fa := float64(a) / 255.0
			dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, color.RGBA{
				R: uint8(float64(c.R)*fa + float64(dc.R)*(1-fa)),
				G: uint8(float64(c.G)*fa + float64(dc.G)*(1-fa)),
				B: uint8(float64(c.B)*fa + float64(dc.B)*(1-fa)),
				A: 255,
			})
		}
	}
}

func drawString(dst *image.RGBA, face font.Face, x, y int, c color.RGBA, text string) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(c),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

func truncateText(face font.Face, s string, maxPx int) string {
	if font.MeasureString(face, s).Ceil() <= maxPx {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		cand := string(runes) + "…"
		if font.MeasureString(face, cand).Ceil() <= maxPx {
			return cand
		}
		runes = runes[:len(runes)-1]
	}
	return "…"
}

func wrapText(face font.Face, s string, maxPx, maxLines int) []string {
	if maxLines <= 1 {
		return []string{truncateText(face, s, maxPx)}
	}
	var lines []string
	rest := []rune(s)
	for len(rest) > 0 && len(lines) < maxLines {
		if len(lines) == maxLines-1 {
			lines = append(lines, truncateText(face, string(rest), maxPx))
			break
		}
		if font.MeasureString(face, string(rest)).Ceil() <= maxPx {
			lines = append(lines, string(rest))
			break
		}
		cut := len(rest)
		for cut > 1 && font.MeasureString(face, string(rest[:cut])).Ceil() > maxPx {
			cut--
		}
		lines = append(lines, strings.TrimSpace(string(rest[:cut])))
		rest = []rune(strings.TrimSpace(string(rest[cut:])))
	}
	return lines
}
