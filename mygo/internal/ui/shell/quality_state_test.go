package shell

import (
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestMenuQualityOnlyMarksPlayableOptions(t *testing.T) {
	lossless := model.QualityOption{ID: "lossless", Label: "FLAC", BitRate: 1709000}
	hires := model.QualityOption{ID: "hires", Label: "Hi-Res"}
	disabled := hires
	disabled.Unavailable = true
	available := []model.QualityOption{lossless, hires}
	restricted := []model.QualityOption{lossless, disabled}
	for _, tc := range []struct {
		name                                   string
		opts                                   []model.QualityOption
		requested, delivered, marked, fallback string
	}{
		{"higher than catalog", restricted, "lossless", "hires", "lossless", ""},
		{"unlisted stream", restricted[:1], "lossless", "hires", "lossless", ""},
		{"available upgrade", available, "lossless", "hires", "hires", ""},
		{"normal Hi-Res", available, "hires", "hires", "hires", ""},
		{"lower stream", available, "hires", "lossless", "lossless", "FLAC"},
		{"no stream yet", restricted, "lossless", "", "lossless", ""},
		{"disabled preference", restricted, "hires", "", "", ""},
		{"no selectable match", restricted, "hires", "hires", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opt, fallback := menuQuality(tc.opts, tc.requested, tc.delivered)
			if opt.ID != tc.marked || opt.Unavailable || fallback != tc.fallback {
				t.Fatalf("option = %+v, fallback = %q, want %q, %q", opt, fallback, tc.marked, tc.fallback)
			}
		})
	}
}
