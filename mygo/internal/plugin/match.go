package plugin

import (
	"strings"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
)

// The bridge accepts standard plugin track objects as well as the compact
// externalTracks shape. It never performs network or library operations.
func matchPluginTracks(a args) (any, error) {
	rows := objs(a["tracks"])
	if len(rows) > 200 {
		return nil, hostError("matchTracks: too many candidates")
	}
	convert := func(j obj) trackmatch.Track {
		name := str(j["name"])
		if name == "" {
			name = str(j["title"])
		}
		al := asObj(j["album"])
		album := str(al["name"])
		if name, ok := j["album"].(string); ok {
			album = name
		}
		var names []string
		artists, _ := j["artists"].([]any)
		for _, v := range artists[:min(32, len(artists))] {
			n := str(v)
			if item, ok := v.(obj); ok {
				n = str(item["name"])
			}
			if strings.TrimSpace(n) != "" && len(n) <= 512 {
				names = append(names, n)
			}
		}
		if len(name) > 1024 || len(album) > 1024 {
			return trackmatch.Track{}
		}
		return trackmatch.Track{
			ID: str(j["id"]), Title: name, Artists: names,
			Album: album, AlbumID: str(al["id"]), AlbumArtist: trackAlbumArtist(j, al),
			DurationMs: firstPositive(intOf(j["duration"]), intOf(j["durationMs"])),
			TrackNo:    firstPositive(intOf(j["trackNo"]), intOf(j["number"])),
			Disc:       firstPositive(intOf(j["disc"]), intOf(j["discNo"])),
			Year:       firstPositive(intOf(j["year"]), YearOf(str(al["released"]))),
			ISRC:       str(j["isrc"]), Aliases: trackAliases(j["aliases"]),
			ContentRating: str(j["contentRating"]), Unavailable: j["unavailable"] == true,
		}
	}
	candidates := make([]trackmatch.Track, 0, len(rows))
	for _, j := range rows {
		candidates = append(candidates, convert(j))
	}
	ranked := trackmatch.Default().RankCandidates(convert(asObj(a["target"])), candidates, 8)
	out := make([]obj, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, obj{"id": r.Track.ID, "score": r.Score.Value, "confident": r.Score.Confident, "write": r.Score.SafeForWrite(), "path": r.Score.Path})
	}
	return out, nil
}
