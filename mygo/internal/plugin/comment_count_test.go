package plugin

import "testing"

func TestCommentTotalPresence(t *testing.T) {
	for _, v := range []any{nil, "", "bad", false, -1.0, 1.5, "-1", 0.0, "0", "365"} {
		p := (&Source{}).commentPage(map[string]any{"total": v})
		if p.TotalKnown != (v == 0.0 || v == "0" || v == "365") {
			t.Fatalf("%v: %+v", v, p)
		}
	}
}
