package cache

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// AudioFacts contains measurements of a single file, never catalog estimates.
type AudioFacts struct {
	Size                          int64
	SampleRate, BitDepth, BitRate int
}

func (v AudioFacts) Apply(s *model.AudioStream) {
	if v.Size > 0 {
		s.Size, s.SizeVerified = int(v.Size), true
	}
	if v.SampleRate > 0 {
		s.SampleRate = v.SampleRate
	}
	if v.BitDepth > 0 {
		s.BitDepth = v.BitDepth
	}
	if v.BitRate > 0 {
		s.BitRate = v.BitRate
	}
}

// FLAC STREAMINFO stores sample rate, channels, bit depth and sample count
// together in eight bytes. Bit rate alone cannot establish bit depth.
func audioFacts(r io.ReaderAt, size int64) AudioFacts {
	v := AudioFacts{Size: max(size, 0)}
	var h [42]byte
	if _, err := r.ReadAt(h[:], 0); err != nil {
		return v
	}
	if string(h[:3]) == "ID3" {
		var n int64
		for _, b := range h[6:10] {
			if b >= 128 {
				return v
			}
			n = n<<7 | int64(b)
		}
		if h[3] == 4 && h[5]&0x10 != 0 {
			n += 10
		}
		if _, err := r.ReadAt(h[:], 10+n); err != nil {
			return v
		}
	}
	// An MPEG Layer III frame identifies its sample rate but carries no
	// PCM bit depth. Reject reserved version, rate and bit rate indices.
	if h[0] == 0xff && h[1]&0xe6 == 0xe2 {
		version, rate := h[1]>>3&3, h[2]>>2&3
		if version != 1 && rate < 3 && h[2]>>4 != 15 {
			base := [...]int{44100, 48000, 32000}
			divisor := [...]int{4, 0, 2, 1}
			v.SampleRate = base[rate] / divisor[version]
		}
		return v
	}
	if string(h[:4]) != "fLaC" || h[4]&127 != 0 || h[5] != 0 || h[6] != 0 || h[7] != 34 {
		return v
	}
	info := binary.BigEndian.Uint64(h[18:26])
	hz, bits := int(info>>44), int((info>>36)&31)+1
	if hz == 0 || hz > 655350 || bits < 4 {
		return v
	}
	v.SampleRate, v.BitDepth = hz, bits
	samples := info & ((1 << 36) - 1)
	if samples > 0 && size > 0 {
		kbps := math.Round(float64(size) * 8 * float64(hz) / float64(samples) / 1000)
		if kbps > 0 && kbps <= 1000000 {
			v.BitRate = int(kbps) * 1000
		}
	}
	return v
}

func fileFacts(path string) AudioFacts {
	f, err := os.Open(path)
	if err != nil {
		return AudioFacts{}
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return AudioFacts{}
	}
	return audioFacts(f, fi.Size())
}

// Only the total after the slash is a file size for a partial response.
func responseSize(resp *http.Response) int64 {
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return 0
	}
	cr := strings.TrimSpace(resp.Header.Get("Content-Range"))
	if resp.StatusCode == http.StatusOK && cr == "" {
		return max(0, resp.ContentLength)
	}
	if resp.StatusCode != http.StatusPartialContent {
		return 0
	}
	span, total, ok := strings.Cut(strings.ToLower(cr), "/")
	end, valid := strings.CutPrefix(span, "bytes 0-")
	if !ok || !valid {
		return 0
	}
	last, err1 := strconv.ParseInt(end, 10, 64)
	size, err2 := strconv.ParseInt(total, 10, 64)
	if err1 != nil || err2 != nil || last < 0 || size <= last || (resp.ContentLength >= 0 && last+1 != resp.ContentLength) {
		return 0
	}
	return size
}

// Inspect reads a bounded prefix only for competing streams. Never treat
// Content-Length on a 206, or the length of the prefix, as the file size.
func (a *Audio) Inspect(ctx context.Context, s *model.AudioStream) AudioFacts {
	if strings.HasPrefix(s.URL, "file://") {
		return fileFacts(s.Path())
	}
	if !Cacheable(s) {
		return AudioFacts{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return AudioFacts{}
	}
	for k, v := range s.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", "bytes=0-2047")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := a.client().Do(req)
	if err != nil {
		return AudioFacts{}
	}
	defer resp.Body.Close()
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if (resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent) ||
		strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") {
		return AudioFacts{}
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if err != nil || !audioPrefix(head) {
		return AudioFacts{}
	}
	return audioFacts(bytes.NewReader(head), responseSize(resp))
}

// A successful HTTP status can still carry an error page or a playlist.
func audioPrefix(h []byte) bool {
	if len(h) < 4 {
		return false
	}
	switch string(h[:4]) {
	case "fLaC", "OggS", "wvpk", "MAC ", "FORM", "caff":
		return true
	}
	return string(h[:3]) == "ID3" || h[0] == 0xff && h[1]&0xe0 == 0xe0 ||
		len(h) >= 8 && string(h[4:8]) == "ftyp" ||
		len(h) >= 12 && string(h[:4]) == "RIFF" && string(h[8:12]) == "WAVE"
}

func (ls *liveStream) observe(f *os.File, size int64) {
	facts := audioFacts(f, size)
	facts.Apply(&ls.streamMeta)
	if ls.audio.Observed != nil && facts != (AudioFacts{}) {
		ls.audio.Observed(ls.key, facts)
	}
}
