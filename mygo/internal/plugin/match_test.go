package plugin

import (
	"maps"
	"testing"
)

// Plugins can supply compact external tracks or structured catalog rows.
// Preserve aliases and the independent write decision across the bridge.
func TestMatchTracksBilingualMetadata(t *testing.T) {
	compact := obj{"id": "a", "title": "夜航 Night Flight", "artists": []any{"Nova"}, "durationMs": 121000.0, "album": "Lights"}
	native := obj{"id": "b", "name": "夜航", "aliases": []any{"Night Flight"}, "artists": []any{obj{"name": "Nova"}}, "duration": 121370.0, "album": obj{"id": "1", "name": "Lights"}}
	for _, pair := range [][2]obj{{compact, native}, {native, compact}} {
		for _, write := range []bool{true, false} {
			target := pair[0]
			if !write {
				target = maps.Clone(target)
				delete(target, "album")
			}
			result, err := matchPluginTracks(args{"target": target, "tracks": []any{pair[1]}})
			rows, ok := result.([]obj)
			if err != nil || !ok || len(rows) != 1 || rows[0]["id"] != pair[1]["id"] || rows[0]["confident"] != true || rows[0]["write"] != write {
				t.Errorf("target %v write=%t: %v %v", target["id"], write, rows, err)
			}
		}
	}
}
