package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/plugins"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/logstore"
	models "github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/pages"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/shell"
)

// appVersion is the version of the app, the one place it is written:
// plugins are checked against it and scripts/package.sh reads it from here.
const appVersion = "3.2.25"

// pick asks for a folder, or a .zip file. The e2e build answers without a
// dialog.
var pick = func(folder bool, post func(func()), done func(string)) {
	opts := mygo.OpenDialogOptions{Directory: folder}
	if !folder {
		opts.Filters = []mygo.FileFilter{{Name: "Zip", Extensions: []string{"zip"}}}
	}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		path := ""
		if err == nil && len(paths) > 0 {
			path = paths[0]
		}
		post(func() { done(path) })
	}()
}

// openURL opens a web page in the browser; the e2e build only logs it.
var openURL = func(url string) { go func() { _ = mygo.Shell.OpenExternal(url) }() }

var saveImageClient = &http.Client{Timeout: 20 * time.Second}

func fetchOriginalCover(cover string) ([]byte, error) {
	if cover == "" {
		return nil, errors.New("empty cover path")
	}
	candidates := []string{models.ImageAt(cover, models.MediumImagePixels+1)}
	if candidates[0] != cover {
		candidates = append(candidates, cover)
	}
	var lastErr error
	for _, src := range candidates {
		if src == "" {
			continue
		}
		if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
			data, err := os.ReadFile(src)
			if err == nil && len(data) > 0 {
				return data, nil
			}
			lastErr = err
			continue
		}
		req, err := http.NewRequest(http.MethodGet, src, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := saveImageClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if rerr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && len(data) > 0 {
			return data, nil
		}
		if rerr != nil {
			lastErr = rerr
		} else {
			lastErr = errors.New("http " + resp.Status)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("cover unavailable")
	}
	return nil, lastErr
}

func coverFileExt(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".jpg"
	}
}

func sanitizeCoverFileName(title, ext string) string {
	replacer := strings.NewReplacer(
		"/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-", "\n", " ", "\r", " ",
	)
	name := strings.TrimSpace(replacer.Replace(title))
	name = strings.Trim(name, ".")
	if name == "" {
		name = "cover"
	}
	if runes := []rune(name); len(runes) > 80 {
		name = strings.TrimSpace(string(runes[:80]))
	}
	return name + ext
}

// saveImage fetches the full-resolution cover image, asks the user where to
// save it via the native save dialog, and writes the original bytes there.
var saveImage = func(window func() *mygo.Window, post func(func()), cover, title string, done func(string, error)) {
	go func() {
		data, err := fetchOriginalCover(cover)
		if err != nil {
			post(func() { done("", err) })
			return
		}
		ext := coverFileExt(data)
		defaultName := sanitizeCoverFileName(title, ext)
		var parent *mygo.Window
		if window != nil {
			parent = window()
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:            parent,
			DefaultPath:       defaultName,
			CreateDirectories: true,
			Filters: []mygo.FileFilter{{
				Name:       "Image",
				Extensions: []string{"jpg", "jpeg", "png", "webp", "gif"},
			}},
		})
		if err != nil || path == "" {
			post(func() { done("", err) })
			return
		}
		if filepath.Ext(path) == "" {
			path += ext
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			post(func() { done("", err) })
			return
		}
		post(func() { done(path, nil) })
	}()
}

const maxPickedImageBytes = 10 << 20

var pickImage = func(window func() *mygo.Window, post func(func()), done func(pages.PickedImage)) {
	var parent *mygo.Window
	if window != nil {
		parent = window()
	}
	opts := mygo.OpenDialogOptions{
		Parent: parent,
		Filters: []mygo.FileFilter{{
			Name:       "Image",
			Extensions: []string{"jpg", "jpeg", "png", "webp"},
		}},
	}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			post(func() { done(pages.PickedImage{}) })
			return
		}
		p := paths[0]
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			post(func() { done(pages.PickedImage{Err: rerr}) })
			return
		}
		if len(data) > maxPickedImageBytes {
			post(func() { done(pages.PickedImage{TooLarge: true}) })
			return
		}
		post(func() {
			done(pages.PickedImage{
				FileName:    filepath.Base(p),
				PreviewPath: p,
				MimeType:    http.DetectContentType(data),
				Data:        data,
			})
		})
	}()
}

var saveShareCard = func(window func() *mygo.Window, post func(func()), t *models.Track, cover string, done func(string, error)) {
	go func() {
		var coverBytes []byte
		if cover != "" {
			coverBytes, _ = fetchOriginalCover(cover)
		}
		pngBytes, err := platform.BuildShareCardPNG(t, coverBytes)
		if err != nil {
			post(func() { done("", err) })
			return
		}
		baseTitle := "share-card"
		if t != nil && strings.TrimSpace(t.Title) != "" {
			baseTitle = t.Title
			if a := strings.TrimSpace(t.ArtistNames()); a != "" {
				baseTitle += " - " + a
			}
		}
		name := sanitizeCoverFileName(baseTitle, ".png")
		var parent *mygo.Window
		if window != nil {
			parent = window()
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:            parent,
			DefaultPath:       name,
			CreateDirectories: true,
			Filters: []mygo.FileFilter{{
				Name:       "PNG Image",
				Extensions: []string{"png"},
			}},
		})
		if err != nil || path == "" {
			post(func() { done("", err) })
			return
		}
		if !strings.EqualFold(filepath.Ext(path), ".png") {
			path += ".png"
		}
		if err := os.WriteFile(path, pngBytes, 0o644); err != nil {
			post(func() { done("", err) })
			return
		}
		post(func() { done(path, nil) })
	}()
}

func system(post func(func()), window func() *mygo.Window, dataDir string) pages.System {
	history := platform.NewSearches(dataDir)
	return pages.System{
		OpenURL:    func(url string) { openURL(url) },
		OpenPath:   func(path string) { go func() { _ = mygo.Shell.OpenPath(path) }() },
		PickFolder: func(done func(string)) { pick(true, post, done) },
		PickZip:    func(done func(string)) { pick(false, post, done) },
		PickImage:  func(done func(pages.PickedImage)) { pickImage(window, post, done) },
		SaveImage:  func(cover, title string, done func(string, error)) { saveImage(window, post, cover, title, done) },
		SaveShareCard: func(t *models.Track, cover string, done func(string, error)) {
			saveShareCard(window, post, t, cover, done)
		},
		Copy:         func(text string) { mygo.Clipboard.WriteText(text) },
		Post:         post,
		NewWebView:   func(o mygo.WebViewOptions) (*mygo.WebView, error) { return window().NewWebView(o) },
		LoadSearches: history.Load,
		SaveSearches: history.Save,
	}
}

// caches measure and clear what the app keeps, off the main thread.
// cacheRoot is where the caches are: the folder the user chose, else the
// default one.
func cacheRoot(chosen, def string) string {
	if strings.TrimSpace(chosen) == "" {
		return def
	}
	return filepath.Clean(chosen)
}

// sameDir tells whether a and b are one folder; Windows ignores case.
func sameDir(a, b string, caseInsensitive bool) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if caseInsensitive {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func caches(post func(func()), space *cache.Space, colors *cache.Colors, data *online.Data, appLog *platform.AppLog, extensions *plugins.Manager, onClearAPI, resetColors func(), prefs *settings.Settings, def string) pages.Caches {
	audio, thumbs := space.Audio, space.Thumbs
	space.Others = func() int64 {
		return data.Size() + colors.Size() + appLog.Size() + extensions.AllPluginCachesSize()
	}
	colors.Grew = space.TrimSoon
	data.Grew = space.TrimSoon
	space.ExtraEvict = func(need, headroom int64) int64 {
		freed := data.Evict(need)
		if freed < need-headroom && colors.Size() > 0 {
			n := colors.Size()
			if colors.Clear() == nil {
				freed += n
				if resetColors != nil {
					post(resetColors)
				}
			}
		}
		if freed < need-headroom {
			files := append(extensions.CacheCandidates(), appLog.Candidates()...)
			freed += logstore.Evict(files, need-freed, headroom)
		}
		return freed
	}
	if appLog != nil {
		appLog.SetOnGrow(space.TrimSoon)
	}
	space.TrimSoon()
	c := pages.Caches{
		Limit: prefs.CacheLimit,
		SetLimit: func(n int64) {
			prefs.SetCacheLimit(n)
			space.SetLimit(n)
		},
		Sizes: func(done func(models.CacheSizes)) {
			go func() {
				c := models.CacheSizes{
					models.CacheImages: thumbs.Size(), models.CacheAudio: audio.Size(),
					models.CacheAPI: data.Size(), models.CacheColors: colors.Size(),
					models.CachePlugin: extensions.AllPluginCachesSize(),
					models.CacheLogs:   appLog.Size(),
				}
				post(func() { done(c) })
			}()
		},
		Clear: func(kinds []models.CacheKind, done func(int64, error)) {
			if resetColors != nil {
				for _, k := range kinds {
					if k == models.CacheColors {
						resetColors()
						break
					}
				}
			}
			go func() {
				var freed int64
				var result error
				clear := func(size func() int64, remove func() error) {
					before := size()
					result = errors.Join(result, remove())
					freed += max(0, before-size())
				}
				for _, k := range kinds {
					switch k {
					case models.CacheImages:
						clear(thumbs.Size, thumbs.Clear)
					case models.CacheAudio:
						clear(audio.Size, audio.Clear)
					case models.CacheAPI:
						clear(data.Size, data.Clear)
						if onClearAPI != nil {
							post(onClearAPI)
						}
					case models.CacheColors:
						clear(colors.Size, colors.Clear)
					case models.CachePlugin:
						if extensions != nil {
							clear(extensions.AllPluginCachesSize, extensions.ClearCaches)
						}
					case models.CacheLogs:
						if appLog != nil {
							clear(appLog.Size, appLog.Clear)
						}
					}
				}
				if result != nil {
					log.Printf("cache: clear: %v", result)
				}
				post(func() { done(freed, result) })
			}()
		},
	}
	if runtime.GOOS == "windows" {
		root := cacheRoot(prefs.CacheDir(), def)
		c.Root = func() string { return root }
		c.Custom = func() bool { return !sameDir(root, def, true) }
		c.Move = func(dir string, done func(bool)) {
			if dir == "" {
				dir = def
			}
			dir, from := filepath.Clean(dir), root
			if resetColors != nil && !sameDir(dir, from, true) {
				resetColors()
			}
			go func() {
				if sameDir(from, dir, true) || os.MkdirAll(dir, 0o755) != nil {
					post(func() { done(false) })
					return
				}
				// The old folder's caches go, as Flutter clears them.
				_ = thumbs.Clear()
				_ = audio.Clear()
				data.Clear()
				if onClearAPI != nil {
					post(onClearAPI)
				}
				_ = colors.Clear()
				audio.SetDir(dir)
				thumbs.SetDir(dir)
				colors.SetDir(dir)
				data.SetDir(filepath.Join(dir, "requests"))
				post(func() {
					root = dir
					kept := dir
					if sameDir(dir, def, true) {
						kept = ""
					}
					prefs.SetCacheDir(kept)
					done(true)
				})
			}()
		}
	}
	return c
}

// nowPlaying shows what plays in the system's media controls; the e2e
// build only tells it, to keep the controls and the media keys of who
// uses the computer.
var nowPlaying shell.Media = systemMedia{}

type systemMedia struct{}

func (systemMedia) Show(i shell.MediaInfo) {
	state := mygo.PlaybackPaused
	if i.Playing {
		state = mygo.PlaybackPlaying
	}
	mygo.NowPlaying.Set(mygo.NowPlayingInfo{
		Title: i.Title, Artists: i.Artists, Album: i.Album, Artwork: i.Art,
		Duration: i.Duration, Position: i.Position, State: state,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaStop | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
}

func (systemMedia) Clear() { mygo.NowPlaying.Clear() }

// listenToMedia runs the commands of the media keys and the controls.
var listenToMedia = func(run func(shell.MediaCommand, time.Duration)) {
	mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) {
		switch cmd {
		case mygo.MediaPlay:
			run(shell.MediaPlay, pos)
		case mygo.MediaPause:
			run(shell.MediaPause, pos)
		case mygo.MediaStop:
			run(shell.MediaStop, pos)
		case mygo.MediaNext:
			run(shell.MediaNext, pos)
		case mygo.MediaPrevious:
			run(shell.MediaPrevious, pos)
		case mygo.MediaSeek:
			run(shell.MediaSeek, pos)
		}
	})
}

// startMedia starts what serves the media controls apart from mygo, with
// what they may ask beyond the media keys: Linux's MPRIS.
var startMedia func(app shell.App, post func(func()), raise, quit func())

// mediaArt reads a cover for the controls, as a JPEG.
func mediaArt(load func(string, int) (image.Image, error), post func(func())) func(string, func([]byte)) {
	return func(cover string, done func([]byte)) {
		if cover == "" {
			done(nil)
			return
		}
		go func() {
			var out []byte
			if img, err := load(cover, 600); err == nil {
				var b bytes.Buffer
				if jpeg.Encode(&b, img, &jpeg.Options{Quality: 88}) == nil {
					out = b.Bytes()
				}
			}
			post(func() { done(out) })
		}()
	}
}

// notifier shows the system's notifications; the e2e build only tells
// them, to keep out of the way of who uses the computer.
var notifier shell.Notifier = systemNotifier{}

type systemNotifier struct{}

// Notify shows a silent banner, which replaces the one before it, as
// Flutter's do.
func (systemNotifier) Notify(n shell.TrackNotice) {
	note := mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Title: n.Title, Body: n.Body, Image: n.Art, Silent: true})
	go func() {
		if err := note.Show(); err != nil {
			log.Printf("notification: %v", err)
		}
	}()
}

// registerAppID names the app to the system before a window opens.
var registerAppID func(dataDir string)
