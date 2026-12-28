package model

import "testing"

func TestCleanTrackTitle(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		artists []ArtistRef
		want    string
	}{
		{
			name:    "multi-artist Kugou prefix",
			title:   "无限暖暖、FoldEcho - 亿万如此的星",
			artists: []ArtistRef{{Name: "无限暖暖"}, {Name: "FoldEcho"}},
			want:    "亿万如此的星",
		},
		{
			name:    "multi-artist English prefix",
			title:   "MY FIRST STORY、chelly - 1,000,000 TIMES",
			artists: []ArtistRef{{Name: "MY FIRST STORY"}, {Name: "chelly"}},
			want:    "1,000,000 TIMES",
		},
		{
			name:    "single artist prefix",
			title:   "周杰伦 - 晴天",
			artists: []ArtistRef{{Name: "周杰伦"}},
			want:    "晴天",
		},
		{
			name:    "legitimate hyphenated subtitle preserved",
			title:   "River - Acoustic Version",
			artists: []ArtistRef{{Name: "John"}},
			want:    "River - Acoustic Version",
		},
		{
			name:    "no space around hyphen preserved",
			title:   "you -Visionen im Spiegel",
			artists: []ArtistRef{{Name: "癒月"}},
			want:    "you -Visionen im Spiegel",
		},
	}
	for _, tc := range tests {
		if got := CleanTrackTitle(tc.title, tc.artists); got != tc.want {
			t.Errorf("%s: CleanTrackTitle(%q) = %q, want %q", tc.name, tc.title, got, tc.want)
		}
	}
}

func TestGroupFragmentIsNotAnArtistPrefix(t *testing.T) {
	const title = "DC - Rain"
	if got := CleanTrackTitle(title, []ArtistRef{{Name: "AC/DC"}}); got != title {
		t.Fatalf("truncated track title: %q", got)
	}
}
