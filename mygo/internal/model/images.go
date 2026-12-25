package model

import (
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
)

// maxImageSets is how many images are known in sizes; songs, albums and
// artists seen again are known again.
const maxImageSets = 20000

// imageSets are the sizes of the online images seen, by their canonical URL:
// what shows a cover knows its URL and how large it draws it.
var imageSets = struct {
	sync.RWMutex
	now, before map[string]ImageSet // before goes once now is full
}{now: map[string]ImageSet{}}

// KnowImage remembers the sizes there are of the image at url.
func KnowImage(url string, set ImageSet) {
	if url == "" || set == (ImageSet{}) {
		return
	}
	m := &imageSets
	m.Lock()
	defer m.Unlock()
	if m.now[url] == set {
		return
	}
	if len(m.now) >= maxImageSets/2 {
		m.before, m.now = m.now, map[string]ImageSet{}
	}
	m.now[url] = set
}

// SizesOf is the sizes known of the image at url, falling back to inferred
// CDN size tiers for well-known music platforms so small lists stay fast while
// large covers (Now Playing, album detail) always load high-resolution art.
func SizesOf(rawURL string) (set ImageSet, known bool) {
	m := &imageSets
	m.RLock()
	if set, known = m.now[rawURL]; !known {
		set, known = m.before[rawURL]
	}
	m.RUnlock()
	if known {
		return set, true
	}
	return inferredImageSet(rawURL)
}

var (
	kugouSizedPathRE = regexp.MustCompile(`^/(stdmusic|uploadpic/softhead|soft/collection)/(?:(\d+)/)?(\d{6,8}/.+)$`)
	qqPhotoRE        = regexp.MustCompile(`^(/music/photo_new/T00[12])R\d+x\d+(M000.+)$`)
	kuwoCoverRE      = regexp.MustCompile(`^(/star/(?:albumcover|starheads)/)(?:\d+/)(.+)$`)
	mzStaticRE       = regexp.MustCompile(`^(.+/)\d+x\d+(bb\.\w+)$`)
)

// inferredImageSet derives Small / Medium / Large URLs for known music CDN
// URL patterns (Kugou, NetEase, QQ Music, Kuwo, Apple/iTunes).
func inferredImageSet(rawURL string) (ImageSet, bool) {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return ImageSet{}, false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ImageSet{}, false
	}
	host := strings.ToLower(u.Hostname())
	scheme := "https"

	switch {
	case host == "imge.kugou.com" || host == "singerimg.kugou.com" || strings.HasSuffix(host, ".kugou.com"):
		m := kugouSizedPathRE.FindStringSubmatch(u.Path)
		if m == nil {
			return ImageSet{}, false
		}
		prefix, rest := m[1], m[3]
		makeURL := func(size string) string {
			cp := *u
			cp.Scheme = scheme
			if size == "" {
				cp.Path = "/" + prefix + "/" + rest
			} else {
				cp.Path = "/" + prefix + "/" + size + "/" + rest
			}
			return cp.String()
		}
		return ImageSet{
			Small:  makeURL("240"),
			Medium: makeURL("480"),
			Large:  makeURL(""),
		}, true

	case strings.HasSuffix(host, ".music.126.net"):
		// Strip any existing param= resize query to obtain the full-resolution original.
		q := u.Query()
		q.Del("param")
		base := *u
		base.Scheme = scheme
		base.RawQuery = q.Encode()
		large := base.String()
		withParam := func(px string) string {
			q2 := base.Query()
			q2.Set("param", px+"y"+px)
			cp := base
			cp.RawQuery = q2.Encode()
			return cp.String()
		}
		return ImageSet{
			Small:  withParam("256"),
			Medium: withParam("512"),
			Large:  large,
		}, true

	case host == "y.gtimg.cn" || host == "y.qq.com":
		m := qqPhotoRE.FindStringSubmatch(u.Path)
		if m == nil {
			return ImageSet{}, false
		}
		makeURL := func(sz string) string {
			cp := *u
			cp.Scheme = scheme
			cp.Path = m[1] + "R" + sz + "x" + sz + m[2]
			return cp.String()
		}
		return ImageSet{
			Small:  makeURL("300"),
			Medium: makeURL("500"),
			Large:  makeURL("1500"),
		}, true

	case strings.HasSuffix(host, ".kuwo.cn"):
		m := kuwoCoverRE.FindStringSubmatch(u.Path)
		if m == nil {
			return ImageSet{}, false
		}
		makeURL := func(sz string) string {
			cp := *u
			cp.Scheme = scheme
			cp.Path = m[1] + sz + "/" + m[2]
			return cp.String()
		}
		return ImageSet{
			Small:  makeURL("240"),
			Medium: makeURL("500"),
			Large:  makeURL("0"),
		}, true

	case strings.HasSuffix(host, ".mzstatic.com"):
		m := mzStaticRE.FindStringSubmatch(u.Path)
		if m == nil {
			return ImageSet{}, false
		}
		makeURL := func(sz string) string {
			cp := *u
			cp.Scheme = scheme
			cp.Path = m[1] + sz + "x" + sz + m[2]
			return cp.String()
		}
		return ImageSet{
			Small:  makeURL("256"),
			Medium: makeURL("512"),
			Large:  makeURL("1500"),
		}, true
	}
	return ImageSet{}, false
}

// ImageAt is the URL to load of the image at url for showing it px pixels
// wide: the smallest size that is enough, url itself when it has no sizes.
func ImageAt(rawURL string, px int) string {
	if set, known := SizesOf(rawURL); known {
		return set.Pick(px, rawURL)
	}
	return rawURL
}

// KnowImages remembers the sizes of the images in what was read from disk:
// those of the structs in v that have Images, by their Cover or Image.
func KnowImages(v any) { knowImages(reflect.ValueOf(v)) }

func knowImages(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			knowImages(v.Elem())
		}
	case reflect.Slice:
		switch v.Type().Elem().Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Struct, reflect.Slice:
			for i := range v.Len() {
				knowImages(v.Index(i))
			}
		}
	case reflect.Struct:
		var url string
		var set ImageSet
		for i := range v.NumField() {
			f, is := v.Field(i), v.Type().Field(i)
			switch {
			case !is.IsExported():
			case f.Kind() == reflect.String:
				if is.Name == "Cover" || is.Name == "Image" {
					url = f.String()
				}
			case f.Type() == reflect.TypeFor[ImageSet]():
				set = f.Interface().(ImageSet)
			default:
				knowImages(f)
			}
		}
		KnowImage(url, set)
	}
}
