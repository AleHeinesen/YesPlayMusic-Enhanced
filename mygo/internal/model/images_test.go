package model

import "testing"

func TestImageAtUpgradesKnownMusicCDNs(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantSmall string
		wantMed   string
		wantLarge string
	}{
		{
			name:      "kugou stdmusic 400",
			raw:       "https://imge.kugou.com/stdmusic/400/20250101/20250101125602399565.jpg",
			wantSmall: "https://imge.kugou.com/stdmusic/240/20250101/20250101125602399565.jpg",
			wantMed:   "https://imge.kugou.com/stdmusic/480/20250101/20250101125602399565.jpg",
			wantLarge: "https://imge.kugou.com/stdmusic/20250101/20250101125602399565.jpg",
		},
		{
			name:      "kugou artist avatar 240",
			raw:       "http://singerimg.kugou.com/uploadpic/softhead/240/20260319/20260319101233443.jpg",
			wantSmall: "https://singerimg.kugou.com/uploadpic/softhead/240/20260319/20260319101233443.jpg",
			wantMed:   "https://singerimg.kugou.com/uploadpic/softhead/480/20260319/20260319101233443.jpg",
			wantLarge: "https://singerimg.kugou.com/uploadpic/softhead/20260319/20260319101233443.jpg",
		},
		{
			name:      "netease with small param",
			raw:       "https://p1.music.126.net/abc/123.jpg?param=400y400",
			wantSmall: "https://p1.music.126.net/abc/123.jpg?param=256y256",
			wantMed:   "https://p1.music.126.net/abc/123.jpg?param=512y512",
			wantLarge: "https://p1.music.126.net/abc/123.jpg",
		},
		{
			name:      "qq album cover 300x300",
			raw:       "https://y.gtimg.cn/music/photo_new/T002R300x300M000000MkMni19ClKG.jpg",
			wantSmall: "https://y.gtimg.cn/music/photo_new/T002R300x300M000000MkMni19ClKG.jpg",
			wantMed:   "https://y.gtimg.cn/music/photo_new/T002R500x500M000000MkMni19ClKG.jpg",
			wantLarge: "https://y.gtimg.cn/music/photo_new/T002R1500x1500M000000MkMni19ClKG.jpg",
		},
		{
			name:      "kuwo album cover 240",
			raw:       "https://img4.kuwo.cn/star/albumcover/240/12/34/56.jpg",
			wantSmall: "https://img4.kuwo.cn/star/albumcover/240/12/34/56.jpg",
			wantMed:   "https://img4.kuwo.cn/star/albumcover/500/12/34/56.jpg",
			wantLarge: "https://img4.kuwo.cn/star/albumcover/0/12/34/56.jpg",
		},
		{
			name:      "apple mzstatic 300x300",
			raw:       "https://is1-ssl.mzstatic.com/image/thumb/Music/v4/aa/bb/300x300bb.jpg",
			wantSmall: "https://is1-ssl.mzstatic.com/image/thumb/Music/v4/aa/bb/256x256bb.jpg",
			wantMed:   "https://is1-ssl.mzstatic.com/image/thumb/Music/v4/aa/bb/512x512bb.jpg",
			wantLarge: "https://is1-ssl.mzstatic.com/image/thumb/Music/v4/aa/bb/1500x1500bb.jpg",
		},
		{
			name:      "unknown domain untouched",
			raw:       "https://example.test/cover/400/pic.jpg",
			wantSmall: "https://example.test/cover/400/pic.jpg",
			wantMed:   "https://example.test/cover/400/pic.jpg",
			wantLarge: "https://example.test/cover/400/pic.jpg",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ImageAt(tc.raw, 128); got != tc.wantSmall {
				t.Errorf("small (128): got %q, want %q", got, tc.wantSmall)
			}
			if got := ImageAt(tc.raw, 400); got != tc.wantMed {
				t.Errorf("medium (400): got %q, want %q", got, tc.wantMed)
			}
			if got := ImageAt(tc.raw, 1536); got != tc.wantLarge {
				t.Errorf("large (1536): got %q, want %q", got, tc.wantLarge)
			}
		})
	}
}
