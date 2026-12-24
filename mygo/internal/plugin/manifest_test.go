package plugin

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestManifestIconIsAnImageInThePlugin(t *testing.T) {
	parse := func(icon string) (*Manifest, error) {
		return ParseManifest([]byte(`{"id": "x", "name": "X", "main": "index.js", "icon": ` + icon + `}`))
	}
	for icon, want := range map[string]string{`"assets/icon.png"`: "assets/icon.png", `"Logo.PNG"`: "Logo.PNG", `null`: ""} {
		if m, err := parse(icon); err != nil || m.Icon != want {
			t.Errorf("%s: %v, %v", icon, m, err)
		}
	}
	for _, bad := range []string{`"../icon.png"`, `"/tmp/icon.png"`, `"index.js"`, `"icon.svg"`} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestManifestPlayerPermissions(t *testing.T) {
	parse := func(player any) (*Manifest, error) {
		b, _ := json.Marshal(map[string]any{"id": "bridge.test", "name": "Bridge", "permissions": map[string]any{"player": player}})
		return ParseManifest(b)
	}
	if m, err := parse([]any{"state", "control", "lyrics", "state"}); err != nil || !reflect.DeepEqual(m.Player, []string{"state", "control", "lyrics"}) {
		t.Errorf("dedupe: %v, %v", m, err)
	}
	if m, err := parse([]any{}); err != nil || len(m.Player) != 0 {
		t.Errorf("empty: %v, %v", m, err)
	}
	if m, err := ParseManifest([]byte(`{"id":"bridge.test","name":"Bridge"}`)); err != nil || len(m.Player) != 0 {
		t.Errorf("missing: %v, %v", m, err)
	}
	for _, v := range []any{"statee", "queue", "", 1, nil} {
		if _, err := parse([]any{v}); err == nil {
			t.Errorf("[%v] was accepted", v)
		}
	}
	for _, v := range []any{"state", true, 1} {
		if _, err := parse(v); err == nil {
			t.Errorf("%v was accepted", v)
		}
	}
}

func TestManifestChecksIDNameAndMain(t *testing.T) {
	for text, kind := range map[string]ManifestErrorKind{
		`{`:                                      BadJSON,
		`[]`:                                     NotObject,
		`{"id":"Bad","name":"x"}`:                BadID,
		`{"id":"local","name":"x"}`:              LocalID,
		`{"id":"x"}`:                             NoName,
		`{"id":"x","name":"X","main":"../a.js"}`: BadMain,
		`{"id":"x","name":"X","main":"main.ts"}`: BadMain,
	} {
		_, err := ParseManifest([]byte(text))
		if e, ok := err.(*ManifestError); !ok || e.Kind != kind {
			t.Errorf("%s: %v", text, err)
		}
	}
	m, err := ParseManifest([]byte(`{"id":"x","name":"X","main":"./src/m.mjs","author":{"name":" A "},
		"repository":{"url":"u"},"permissions":{"process":true},"playback":"remote",
		"searchKinds":["albums","nope","albums"],"settings":[{"key":"k","default":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Main != "src/m.mjs" || m.Author != "A" || m.Repository != "u" || !reflect.DeepEqual(m.Process, []string{"*"}) ||
		m.Info.Playback != "remote" || len(m.Info.SearchKinds) != 1 || m.Info.Settings[0].Default != "true" || m.Info.Settings[0].Type != "text" {
		t.Errorf("parsed %+v", m)
	}
}

func TestHostAllowed(t *testing.T) {
	cases := []struct {
		host    string
		allowed []string
		want    bool
	}{
		{"api.example.com", []string{"api.example.com"}, true},
		{"API.Example.com", []string{" api.example.COM "}, true},
		{"other.example.com", []string{"api.example.com"}, false},
		{"a.example.com", []string{"*.example.com"}, true},
		{"a.b.example.com", []string{"*.example.com"}, true},
		{"example.com", []string{"*.example.com"}, false},
		{"evilexample.com", []string{"*.example.com"}, false},
		{"example.com.evil.net", []string{"*.example.com"}, false},
		{"anything.net", []string{"*"}, true},
		{"", []string{"*"}, false},
		{"example.com", nil, false},
	}
	for _, c := range cases {
		if got := HostAllowed(c.host, c.allowed, nil); got != c.want {
			t.Errorf("%q in %q = %v", c.host, c.allowed, got)
		}
	}
	lookup := func(k string) string {
		if k == "server" {
			return "Music.Local"
		}
		return ""
	}
	if !HostAllowed("music.local", []string{"{setting:server}"}, lookup) ||
		HostAllowed("other.local", []string{"{setting:server}"}, lookup) ||
		HostAllowed("music.local", []string{"{setting:missing}"}, lookup) ||
		HostAllowed("music.local", []string{"{setting:server}"}, nil) {
		t.Error("{setting:key} matched wrongly")
	}
}

func TestParseManifestQualitiesValidation(t *testing.T) {
	longID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" // 65 chars
	raw := `{
		"id": "q.test",
		"name": "Q",
		"qualities": [
			{"id": "", "label": "Empty"},
			{"id": ".", "label": "Dot"},
			{"id": "..", "label": "DotDot"},
			{"id": " high ", "label": "Padded"},
			{"id": "bad/id", "label": "Slash"},
			{"id": "bad id", "label": "Space"},
			{"id": "` + longID + `", "label": "TooLong"},
			{"id": "high", "label": "极高 320k", "shortLabel": "320k", "description": "320 kbps", "group": "音质", "default": true},
			{"id": "high", "label": "Duplicate"},
			{"id": "lossless", "label": "无损 FLAC", "group": "音质"},
			{"id": "hires"}
		]
	}`
	m, err := ParseManifest([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	got := m.Info.Qualities
	if len(got) != 3 {
		t.Fatalf("len(Qualities) = %d, want 3: %+v", len(got), got)
	}
	if got[0].ID != "high" || got[0].Label != "极高 320k" || got[0].ShortLabel != "320k" ||
		got[0].Description != "320 kbps" || got[0].Group != "音质" || !got[0].Default {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].ID != "lossless" || got[1].Label != "无损 FLAC" || got[1].ShortLabel != "无损 FLAC" || got[1].Group != "音质" {
		t.Errorf("got[1] = %+v", got[1])
	}
	if got[2].ID != "hires" || got[2].Label != "hires" || got[2].ShortLabel != "hires" {
		t.Errorf("got[2] = %+v", got[2])
	}
}

func TestParseManifestAcceptExternalTracks(t *testing.T) {
	mDefault, err := ParseManifest([]byte(`{"id":"a.src","name":"A"}`))
	if err != nil {
		t.Fatal(err)
	}
	if mDefault.Info.AcceptExternalTracks {
		t.Fatal("AcceptExternalTracks should default to false")
	}
	mTrue, err := ParseManifest([]byte(`{"id":"b.src","name":"B","acceptExternalTracks":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !mTrue.Info.AcceptExternalTracks {
		t.Fatal("AcceptExternalTracks should be true when declared")
	}
}
