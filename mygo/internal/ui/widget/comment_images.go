package widget

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/artwork"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// CommentImages renders clickable rounded thumbnails for images attached to a
// comment. Clicking a thumbnail opens it full-size via preview when provided.
func CommentImages(art *artwork.Artwork, images []string, singleSide, multiSide, radius float32, preview func(cover, title string), title string) {
	if len(images) == 0 {
		return
	}
	tileSide := multiSide
	if len(images) == 1 {
		tileSide = singleSide
	}
	caption := strings.TrimSpace(title)
	if caption == "" {
		caption = l10n.CommentImage()
	}
	sideFn := func() float32 { return tileSide }
	radFn := func() float32 { return radius }

	ui.Row().Style(s.MarginTop(8), s.Gap(8), s.Wrap(true)).Children(func() {
		for _, raw := range images {
			url := strings.TrimSpace(raw)
			if url == "" {
				continue
			}
			boxStyle := s.Of(s.Size(tileSide), s.Radius(radius), s.NoShrink(true), s.Overflow(s.Clip))
			if preview != nil {
				imgURL := url
				ui.ButtonBase().Label(l10n.CommentImage()).OnClick(func() {
					preview(imgURL, caption)
				}).Style(
					boxStyle,
					Press(0.97),
					s.Hover(s.Opacity(0.9)),
					theme.FadeOpacity,
				).Children(func() {
					if art != nil {
						Card(art, imgURL, sideFn, radFn)
					} else {
						ui.Box().Style(s.Size(s.Fill), s.Radius(radius), s.Background(theme.Raised))
					}
				})
			} else {
				ui.Box().Style(boxStyle).Children(func() {
					if art != nil {
						Card(art, url, sideFn, radFn)
					} else {
						ui.Box().Style(s.Size(s.Fill), s.Radius(radius), s.Background(theme.Raised))
					}
				})
			}
		}
	})
}

// CommentQuoteDisplay returns the text to display for a quoted or collapsed
// preview comment, falling back to a localized image placeholder when the
// comment contains only images.
func CommentQuoteDisplay(text string, images []string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed != "" {
		return trimmed
	}
	if len(images) > 0 {
		return l10n.CommentImagePlaceholder()
	}
	return ""
}
