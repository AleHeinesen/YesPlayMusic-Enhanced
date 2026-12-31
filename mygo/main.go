// YesPlayMusic is a desktop music player.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/about"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/artwork"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/library"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/likes"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/lyrics"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/mcpserver"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playlists"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/plugins"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/shortcuts"
	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	files "github.com/qier222/YesPlayMusic/mygo/internal/library"
	"github.com/qier222/YesPlayMusic/mygo/internal/mcp"
	models "github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
	"github.com/qier222/YesPlayMusic/mygo/internal/player"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/agent"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/pages"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/shell"
)

// newWindow opens the window. The e2e build opens one that stays out of the way.
var newWindow = mygo.NewWindow

// globalShortcuts registers the global shortcuts; the e2e build only tells
// them, to take no keys from who uses the computer.
var globalShortcuts shortcuts.Registrar = mygo.GlobalShortcut

// latestRelease asks for the latest release; the e2e build asks nobody.
var latestRelease = func() (string, string, bool, error) {
	return platform.LatestRelease(context.Background(), appVersion)
}

func main() {
	// Collect once the memory in use grew by half, not doubled: pages of covers
	// leave much behind, and collecting sooner costs nothing one can measure.
	debug.SetGCPercent(50)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run makes the services, connects them and shows the window until the app
// quits.
func run() error {
	if runBridge(os.Args[1:]) {
		return nil
	}
	mygo.App.SetName(l10n.AppName)
	// One instance runs, as Flutter's: a second launch brings its window
	// back instead. On mygo.App.Relaunch, RequestSingleInstanceLock waits
	// automatically for the exiting instance to release the lock.
	if singleInstance && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	platform.CleanupOldBinary()
	if release != "" {
		platform.UseReleaseDirs()
	}
	dirs, err := platform.UserDirs()
	if err != nil {
		return err
	}
	if err := setPaths(dirs); err != nil {
		return err
	}
	if registerAppID != nil {
		registerAppID(dirs.Data)
	}
	if err := assets.RegisterFonts(); err != nil {
		return err
	}
	logDir := ""
	var appLog *platform.AppLog
	if l, err := platform.OpenLog(filepath.Join(dirs.Data, "logs")); err == nil {
		appLog = l
		log.SetFlags(0)
		log.SetOutput(logOutput(l, os.Stderr))
		logDir = l.Dir()
		defer l.Close()
		log.Printf("app: start v%s (%s/%s) pid=%d args=%v dataRoot=%s custom=%v", appVersion, runtime.GOOS, runtime.GOARCH, os.Getpid(), os.Args[1:], dirs.Data, dirs.Custom)
	}
	platform.UseSystemProxy()
	importFlutter(dirs)
	prefs := settings.New(platform.NewPrefsFile(dirs.Data))
	chosen := prefs.Prefs()
	l10n.SystemLanguages = mygo.App.PreferredLanguages
	speak(prefs.Lang())
	islandChoice(prefs, chosen.DynamicIsland)
	live := settings.NewLive(prefs)

	var window *mygo.Window
	opened := make(chan struct{})
	// post runs a function on the main thread. It is called on others, which
	// may be ahead of the window.
	post := func(fn func()) {
		<-opened
		window.Update(fn)
	}

	// Plugins are made after playback, which finds streams through them.
	var extensions *plugins.Manager
	source := func(id string) *plugin.Source { return extensions.Plugin(id) }
	caching := cacheRoot(prefs.CacheDir(), dirs.Cache)
	smartTransport := platform.SharedSmartTransport()
	smartClient := &http.Client{Transport: smartTransport}
	audio := cache.NewAudio(caching)
	audio.Client = smartClient
	colors := cache.NewColors(caching)
	streams := &online.Streams{
		Audio: audio,
		Quality: func(src string) string {
			s := source(src)
			var declared []models.QualityOption
			if s != nil {
				declared = s.Info().Qualities
			}
			saved := prefs.StreamQuality(src)
			if saved == "" && s != nil {
				if legacy := legacyPluginQuality(s); legacy != "" {
					saved = legacy
					post(func() { migrateLegacyQuality(live, s) })
				}
			}
			return settings.ResolveQuality(saved, declared)
		},
		Selected: func(src, id, quality string) {
			if s := source(src); s != nil && s.Can(plugin.OpStreamSelected) {
				go s.StreamSelected(id, quality)
			}
		},
		Preview: func(src, id, quality string) (*models.AudioStream, error) {
			if s := source(src); s != nil {
				return s.PreviewStream(id, quality)
			}
			return nil, errors.New("no source " + src)
		},
		Stream: func(src, id, quality string) (*models.AudioStream, error) {
			if s := source(src); s != nil {
				return s.Stream(id, quality)
			}
			return nil, errors.New("no source " + src)
		},
	}
	thumbs := cache.NewThumbs(caching)
	thumbs.Client = &http.Client{Timeout: 20 * time.Second, Transport: smartTransport}
	space := cache.NewSpace(audio, thumbs, prefs.CacheLimit())
	content := &online.Content{
		Data:           &online.Data{Dir: filepath.Join(caching, "requests")},
		Plugin:         source,
		Sources:        func() []*plugin.Source { return extensions.Running() },
		TrackOverride:  prefs.TrackSource,
		QualityStreams: streams,
		AutoBest:       func() bool { return prefs.On(settings.AutoBestQuality) },
		Chosen:         prefs.Source,
		Post:           post,
		Account:        prefs.AccountID,
	}
	content.SetLanguage(l10n.BCP47())
	audio.Observed = content.ObserveAudio
	streams.Space = content.Space
	streams.Delegate = content.PlaybackSource
	streams.OverrideQuality = content.PlaybackQualityOverride
	streams.AutoBestEnabled = content.AutoBest
	streams.ResolveBest = content.ResolveBestTarget
	streams.OpenPlayback = content.OpenPlayback
	streams.FallbackTarget = content.ResolveAlternativeTarget
	ahead := &online.Prefetch{
		Streams: streams,
		Lyrics:  func(t *models.Track) { content.Lyrics(t) },
		// What shows small as the song begins, and what shows large.
		Cover: func(url string) {
			for _, px := range []int{models.SmallImagePixels, models.MediumImagePixels + 1} {
				_ = thumbs.Keep(models.ImageAt(url, px))
			}
		},
		Can: content.SourceCan,
	}
	content.Busy = streams.Busy
	songLyrics := lyricsFor(content.Lyrics)

	var playing *playback.Playback
	engine := player.New(func(e player.Event) { post(func() { playing.Handle(e) }) })
	if runtime.GOOS == "linux" {
		// GTK sets the process locale during initialization. Open libmpv only
		// afterwards so its C numeric locale survives for the entire session.
		mygo.App.WhenReady(engine.Start)
	} else {
		engine.Start()
	}
	playing = playback.New(engine, playback.Options{
		Sound: playback.Sound{
			Volume: chosen.Volume, Muted: chosen.Muted, Gain: chosen.Gain, Equalizer: chosen.Equalizer,
		},
		SaveSound: func(s playback.Sound) {
			prefs.SetVolume(s.Volume, s.Muted)
			prefs.SetTone(s.Gain, s.Equalizer)
		},
		Session: platform.NewSessionFile(dirs.Data),
		Post:    post,
		Streams: streams,
		Station: content.MoreOfStation,
		CanPlay: content.TrackPlayable,
	})
	songs := library.New(files.New(dirs.Data, dirs.Cache), post)
	songs.Save = prefs.SetMusicFolders
	original := func(t *models.Track) *models.Lyrics {
		if (t.Source == "" || t.Source == models.SourceLocal) && prefs.LyricsProvider() != "" {
			return files.LyricsWithText(t.ID)
		}
		return songLyrics(t)
	}
	words := lyrics.New(withLyricsProvider(original, func(t *models.Track) *models.Lyrics {
		id := prefs.LyricsProvider()
		if id == "" || strings.TrimSpace(t.Title) == "" {
			return nil
		}
		s := source(id)
		if s == nil || !s.Can(plugin.OpLookupLyrics) {
			return nil
		}
		got, err := s.LookupLyrics(t)
		if err != nil || prefs.LyricsProvider() != id || source(id) != s {
			return nil
		}
		return got
	}), post)
	words.Enrich = func(ctx context.Context, song *models.Track, base *models.Lyrics) *models.Lyrics {
		if p := prefs.Prefs(); p.LyricsProvider != "" || p.LyricDisplay.Valid() == models.LyricOriginal {
			return base
		}
		return content.TranslateLyrics(ctx, song, base)
	}
	var lists *playlists.Playlists
	host := &online.PluginHost{
		Content: content,
		Audio:   audio,
		Streams: streams,
		Player: func(op string) any {
			answer := make(chan any, 1)
			post(func() { answer <- shell.PlayerAnswer(op, playing, words) })
			return <-answer
		},
		Changed: func() {
			content.Forgot()
			post(func() { lists.Load() })
		},
	}

	// Plugins tell the user things before the window can show them; those
	// wait for it.
	var showToast func(string)
	toast := func(text string) {
		post(func() {
			if showToast != nil {
				showToast(text)
			}
		})
	}
	autoCheck := platform.NewFlagFile(dirs.Data, "updater.json", "autoCheck")
	stats := newStats(dirs.Data, appVersion)
	extensions = plugins.New(plugins.Options{
		Root:        filepath.Join(dirs.Data, "plugins"),
		DataRoot:    filepath.Join(dirs.Data, "plugin-data"),
		AppVersion:  appVersion,
		Language:    l10n.BCP47(),
		Client:      smartClient,
		Prefs:       prefs,
		Post:        post,
		Toast:       toast,
		AutoUpdated: l10n.PluginAutoUpdatedToast,
		Explain:     l10n.Explain,
		Ask:         host.Ask,
		SetPlaying:  playing.SetCurrentPlaying,
		// Songs of the source left don't stay in the queue.
		SourceChanged: playing.Leave,
		AccountChanged: func(id string) {
			content.Forgot()
			post(func() { lists.Forget(id) })
		},
		Dropped:     host.Dropped,
		OnCacheGrow: space.TrimSoon,
		Event:       stats.Event,
	})
	stopUpdates := make(chan struct{})
	live.OnLang = append(live.OnLang, func(code string) {
		speak(code)
		extensions.SetLanguage(l10n.BCP47())
		content.SetLanguage(l10n.BCP47())
	})

	mygo.Theme.SetSource(mygo.ThemeDark)
	stopAdopting := func() {}
	mygo.App.OnQuit(func() {
		close(stopUpdates)
		stopAdopting()
		ahead.Stop()
		host.Close()
		extensions.Close()
		songs.Close()
		playing.Close()
		engine.Close()
		prefs.Flush()
		log.Printf("app: OnQuit complete (pid=%d)", os.Getpid())
	})

	lists = playlists.NewOf(playlists.FromPlugins(extensions.Chosen, extensions.Plugin), post)
	lists.Cache = content.PlaylistCache()
	lists.Space = content.Space
	lists.Enrich = content.EnrichPlaylistDetail
	lists.NeedsEnrich = online.NeedsFallbackEnrich
	lists.SavedChanged = content.PlaylistChanged
	backupMgr := platform.NewBackupManager(filepath.Join(dirs.Data, "backups"))
	lists.OnChange = func(ev playlists.ChangeEvent) {
		go func() {
			if _, err := backupMgr.RecordChange(ev.Action, ev.Source, ev.PlaylistID, ev.PlaylistName, ev.Summary, ev.Tracks, prefs.BackupMaxBytes()); err != nil {
				log.Printf("backup change: %v", err)
			}
		}()
	}
	content.OnPlaylistChange = func(action, src, pid, pname, summary string, tracks []*models.Track) {
		go func() {
			if _, err := backupMgr.RecordChange(action, src, pid, pname, summary, tracks, prefs.BackupMaxBytes()); err != nil {
				log.Printf("backup change: %v", err)
			}
		}()
	}
	runSnapshot := func() error {
		var snaps []platform.BackupPlaylist
		for _, src := range extensions.Running() {
			if !src.Can(plugin.OpPlaylists) || !src.Can(plugin.OpPlaylist) {
				continue
			}
			pls, err := src.Playlists()
			if err != nil {
				continue
			}
			for _, pl := range pls {
				if pl == nil || !pl.Mine {
					continue
				}
				var tracks []*models.Track
				if detail, derr := src.Playlist(pl.ID); derr == nil && detail != nil {
					for _, r := range detail.Rows {
						if r.Track != nil {
							tracks = append(tracks, r.Track)
						}
					}
				}
				snaps = append(snaps, platform.BackupPlaylist{
					Source: src.ID(),
					ID:     pl.ID,
					Name:   pl.Name,
					Tracks: tracks,
				})
			}
		}
		if len(snaps) == 0 {
			return nil
		}
		_, err := backupMgr.WriteSnapshot(snaps, prefs.BackupMaxBytes())
		return err
	}
	go func() {
		select {
		case <-time.After(12 * time.Second):
		case <-stopUpdates:
			return
		}
		checkPeriodic := func() {
			if backupMgr.ShouldRunPeriodic(prefs.BackupIntervalHours(), time.Now()) {
				if err := runSnapshot(); err != nil {
					log.Printf("backup snapshot: %v", err)
				}
			}
		}
		checkPeriodic()
		tick := time.NewTicker(30 * time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				checkPeriodic()
			case <-stopUpdates:
				return
			}
		}
	}()
	folders := chosen.MusicFolders
	if folders == nil {
		folders = files.DefaultFolders(dirs.Home)
	}
	nav := navigation.New()
	nav.SetLibraryTab(prefs.LibraryDefaultTab())
	keys := shortcuts.New(chosen.Shortcuts, runtime.GOOS == "darwin", func(b json.RawMessage) { prefs.SetRaw("shortcuts", b) })
	updater := about.NewUpdater(appVersion, autoCheck.Get(true))
	updater.Latest, updater.Post = latestRelease, post
	updater.LatestRelease = func() (string, string, string, string, bool, error) {
		info, ok, err := platform.FetchLatestRelease(context.Background(), appVersion)
		return info.Version, info.Page, info.AssetName, info.AssetURL, ok, err
	}
	updater.InstallReleaseWithProgress = func(version, assetName, assetURL string, onProgress func(models.DownloadProgress)) error {
		return platform.DownloadAndInstallReleaseWithProgress(context.Background(), platform.ReleaseInfo{
			Version:   version,
			AssetName: assetName,
			AssetURL:  assetURL,
		}, appVersion, onProgress)
	}
	updater.Save = func(on bool) { _ = autoCheck.Set(on) }
	updater.OnInstalled = func(version string) {
		if version != "" {
			toast(l10n.UpdaterReleaseInstalled(version))
		}
	}
	updater.OnInstallFailed = func(err error) {
		if err != nil {
			toast(l10n.UpdaterCheckFailed() + ": " + err.Error())
		}
	}
	updater.Restart = func() {
		log.Printf("updater: relaunch requested via mygo.App.Relaunch (pid=%d)", os.Getpid())
		mygo.App.Relaunch("--relaunch")
	}
	analytics := about.NewAnalytics(stats.Enabled(), stats.SetEnabled)
	liked := likes.New()
	covers := artwork.New(thumbs.Load, post)
	covers.Hold = thumbs.Hold
	toolsOver := &agent.App{
		Playlists: lists, Lyrics: songLyrics,
		Playback: playing, Library: songs, Likes: liked, Content: content, Plugins: extensions, Navigation: nav,
		Post: post, Art: mediaArt(thumbs.Load, post), Rescan: songs.Rescan,
	}
	mcpCore := mcp.NewServer(mcp.NewRegistry(agent.Tools(toolsOver)), toolsOver, appVersion)
	mcpCore.Stats = stats
	mcpHTTP := mcp.NewFollower(&mcp.HTTPServer{Core: mcpCore})
	mcpService := mcpserver.New(mcp.ParseConfig(prefs.Raw("mcp")), mcpHTTP,
		func(c mcp.Config) { prefs.SetRaw("mcp", c) },
		func(c mcp.Config) (int, int) { return mcpCore.Registry.Counts(toolsOver.Here(), c) })
	mcpHTTP.HTTPServer.Changed = func() { post(mcpService.Changed) }
	mcpService.OnTools = mcpCore.ToolsChanged
	mcpService.Bridge = bridgeCommand()
	palettes := artwork.NewPalettes(thumbs.Sample, post, colors)
	shellApp := shell.App{
		MCP:        mcpService,
		Updater:    updater,
		Analytics:  analytics,
		Stats:      shellStats{stats, streams},
		AppVersion: appVersion,
		LogDir:     logDir,
		Media:      nowPlaying,
		Notifier:   notifier,
		Dock:       newDock(),
		MediaArt:   mediaArt(thumbs.Load, post),
		Settings:   live,
		Shortcuts:  keys,
		Navigation: nav,
		Library:    songs,
		Playback:   playing,
		Artwork:    covers,
		Tone:       artwork.NewTone(thumbs.Sample, post),
		Palettes:   palettes,
		// Playlists come from an online source, as in the Flutter version.
		Playlists: lists,
		Plugins:   extensions,
		System:    system(post, func() *mygo.Window { return window }, dirs.Data),
		Toasts:    func(show func(string)) { showToast = show },
		Lyrics:    words,
		Likes:     liked,
		Ahead:     ahead.Follow,
		Content:   content,
		Caches: caches(post, space, colors, content.Data, appLog, extensions, func() {
			lists.ClearCache()
			content.Forgot()
		}, palettes.Reset, prefs, dirs.Cache),
		DataRoot: func() pages.DataRoot {
			activeRoot := dirs.Data
			activeCustom := dirs.Custom
			return pages.DataRoot{
				Path:   func() string { return activeRoot },
				Custom: func() bool { return activeCustom },
				Move: func(dir string, done func(string, error)) {
					from := activeRoot
					go func() {
						prefs.Flush()
						next, err := platform.SetCustomDataRoot(from, dir)
						post(func() {
							if err == nil {
								activeRoot = next
								activeCustom = dir != "" && filepath.Clean(next) != filepath.Clean(dirs.Default)
							}
							done(next, err)
						})
					}()
				},
			}
		}(),
		Backups: pages.Backups{
			Status: func(done func(string, int64, int, time.Time)) {
				go func() {
					st := backupMgr.Status()
					post(func() { done(st.Dir, st.TotalBytes, st.FileCount, st.LastPeriodic) })
				}()
			},
			IntervalHours:    prefs.BackupIntervalHours,
			SetIntervalHours: prefs.SetBackupIntervalHours,
			MaxBytes:         prefs.BackupMaxBytes,
			SetMaxBytes: func(n int64) {
				prefs.SetBackupMaxBytes(n)
				go backupMgr.EnforceSizeCap(n)
			},
			BackupNow: func(done func(error)) {
				go func() {
					err := runSnapshot()
					post(func() { done(err) })
				}()
			},
		},
	}
	shellApp.ShowMainWindow = func() { showWindow(window) }
	shellApp.NaturalScrolling = platform.NaturalScrolling
	shellApp.Island = newIsland(platform.IslandOptions{
		Command: func(cmd platform.IslandCommand, to time.Duration) {
			post(func() { islandDoes(shellApp, func() { showWindow(window) }, cmd, to) })
		},
		Levels: playing.Levels,
	})
	appTray := newTray(&systemTray{
		run: func(a shell.TrayAction) {
			switch a {
			case shell.TrayShowWindow:
				shellApp.ShowMainWindow()
			case shell.TrayQuit:
				mygo.App.Quit()
			default:
				shell.RunTray(shellApp, a)
			}
		},
		restore: func() { showWindow(window) },
		hidden:  func() bool { return window != nil && !window.IsVisible() },
	})
	if appTray != nil {
		shellApp.Tray = appTray
	}
	buttons := newTaskbar(func(a shell.TrayAction) { shell.RunTray(shellApp, a) })
	if buttons != nil {
		shellApp.Taskbar = buttons
	}
	shellApp.MenuBar = newMenuBar()
	shellApp.CloseWindow = func() {
		if window != nil {
			window.Close()
		}
	}
	maximized := ui.NewSignal(false)
	fullscreen := ui.NewSignal(false)
	shellApp.FullScreen = fullscreen
	shellApp.ToggleFullScreen = func() {
		if window != nil {
			window.ToggleFullScreen()
		}
	}
	if runtime.GOOS == "windows" {
		shellApp.Caption = &shell.Caption{
			Minimize: func() { window.Minimize() }, Close: func() { window.Close() }, Maximized: maximized,
			Zoom: func() {
				if window.IsMaximized() {
					window.Unmaximize()
				} else {
					window.Maximize()
				}
			},
		}
	}
	// On Linux the desktop draws the title bar, as for the Flutter app.
	titleBar := mygo.TitleBarHidden
	if runtime.GOOS == "linux" {
		titleBar = mygo.TitleBarDefault
		// Themes without a dark variant for GTK 4, as Ubuntu's, would leave
		// it light over the dark window.
		if err := mygo.Theme.SetGTKCSS(darkTitleBar); err != nil {
			log.Printf("title bar: %v", err)
		}
	}
	view := ui.View(shell.View(shellApp))
	mygo.App.WhenReady(func() {
		// The size and position fit the primary display's work area, which a
		// saved frame overrides; fitWindow keeps that frame on a display. The
		// window shows once it is there, not before: mygo shows a window left
		// to show as anything asks it its frame.
		window = newWindow(firstWindowOptions(mygo.WindowOptions{
			Title:         l10n.AppName,
			Hidden:        true,
			StateKey:      "main",
			TitleBarStyle: titleBar,
			// The app draws its own there.
			HideWindowButtons: shellApp.Caption != nil,
			BackgroundColor:   "#0b0b0d",
			Content:           view,
		}, mygo.Screen.Displays()))
		fitWindow(window)
		window.Show()
		watchWindowDisplays(window)
		window.OnMaximize(func() { maximized.Set(true) })
		window.OnUnmaximize(func() { maximized.Set(false) })
		maximized.Set(window.IsMaximized())
		window.OnEnterFullScreen(func() { fullscreen.Set(true) })
		window.OnLeaveFullScreen(func() { fullscreen.Set(false) })
		fullscreen.Set(window.IsFullScreen())
		if buttons != nil {
			buttons.attach(window)
		}
		close(opened)
		keepRunning(window, prefs, appTray)
		mygo.App.OnSecondInstance(func([]string, string) { showWindow(window) })
		opening(window)
		keys.Attach(globalShortcuts, func(a shortcuts.Action) { shell.RunShortcut(shellApp, a) })
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { keys.Detach() })
		updater.Native = systemUpdater(updater.AutoCheck())
		updater.Start()
		stats.Start(func() []analyticsEvent {
			events := make(chan []analyticsEvent, 1)
			post(func() {
				events <- daily{
					window: func() *mygo.Window { return window }, prefs: prefs, updater: updater, songs: songs,
					plugins: extensions, mcp: mcpService, language: live.Lang,
				}.events()
			})
			return <-events
		})
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			stats.Stop()
			stats.Flush(2 * time.Second)
		})
		mcpService.Start()
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { mcpHTTP.Close() })
		listenToMedia(func(cmd shell.MediaCommand, pos time.Duration) { shell.RunMedia(shellApp, cmd, pos) })
		if startMedia != nil {
			startMedia(shellApp, post, func() { showWindow(window) }, mygo.App.Quit)
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { nowPlaying.Clear() })
		if i, ok := shellApp.Island.(io.Closer); ok {
			mygo.App.OnWillQuit(func(*mygo.QuitEvent) { _ = i.Close() })
		}
		songs.Open(folders, extensions.Chosen() != models.SourceLocal)
		go content.Data.Trim()
		// Retry after the fresh-file grace period and count out-of-process writes.
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-stopUpdates:
					return
				case now := <-ticker.C:
					appLog.Maintain()
					extensions.MaintainCaches(now)
					space.Trim()
				}
			}
		}()
		stopAdopting = adoptSongs(dirs, audio)
		go func() {
			extensions.Load()
			post(func() {
				for _, s := range extensions.State().Plugins {
					migrateLegacyQuality(live, s)
				}
			})
			extensions.Schedule(stopUpdates)
		}()
	})
	return mygo.App.Run()
}

// lyricsFor reads a song's lyrics: a library song's from its files, another's
// from online.
func lyricsFor(online func(*models.Track) *models.Lyrics) func(*models.Track) *models.Lyrics {
	return func(t *models.Track) *models.Lyrics {
		if t.Source == "" || t.Source == models.SourceLocal {
			return files.Lyrics(t.ID)
		}
		return online(t)
	}
}

// withLyricsProvider runs only for the current song, never for prefetch or MCP.
func withLyricsProvider(original, lookup func(*models.Track) *models.Lyrics) func(*models.Track) *models.Lyrics {
	return func(t *models.Track) *models.Lyrics {
		if t.Source == "" || t.Source == models.SourceLocal {
			if l := original(t); l != nil && len(l.Lines) > 0 {
				return l
			}
			return lookup(t)
		}
		if l := lookup(t); l != nil {
			return l
		}
		return original(t)
	}
}

// setPaths gives mygo folders of its own in the app's. It would name them
// after the app, as the Flutter version's data folder is, and write the
// language and crash.log there. It has to come before anything asks for them.
func setPaths(dirs platform.Dirs) error {
	for name, dir := range map[mygo.PathName]string{
		mygo.PathUserData: filepath.Join(dirs.Data, "window"),
		mygo.PathLogs:     filepath.Join(dirs.Data, "logs"),
		mygo.PathCache:    dirs.Cache,
	} {
		// mygo says nothing when one is missing.
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		mygo.App.SetPath(name, dir)
	}
	return nil
}

// logOutput writes to the log file and to stderr. The file goes first: a
// Windows app without a console can't write to stderr, which ends the write.
func logOutput(file *platform.AppLog, stderr io.Writer) io.Writer {
	return io.MultiWriter(file, stderr)
}

func legacyPluginQuality(s *plugin.Source) string {
	if s == nil {
		return ""
	}
	legacy := strings.TrimSpace(s.Setting("quality"))
	if legacy == "" || !models.ValidQualityID(legacy) {
		return ""
	}
	declared := s.Info().Qualities
	if len(declared) == 0 {
		if legacy == "standard" || legacy == "high" || legacy == "lossless" {
			return legacy
		}
		return ""
	}
	for _, opt := range declared {
		if opt.ID == legacy {
			return legacy
		}
	}
	return ""
}

// migrateLegacyQuality copies a legacy plugin settings.json "quality" value
// into live settings once when no per-source StreamQuality has been saved yet.
// Main thread only.
func migrateLegacyQuality(live *settings.Live, s *plugin.Source) string {
	if live == nil || s == nil {
		return ""
	}
	id := s.ID()
	if saved := live.Settings.StreamQuality(id); saved != "" {
		return saved
	}
	if legacy := legacyPluginQuality(s); legacy != "" {
		live.SetStreamQuality(id, legacy)
		return legacy
	}
	return ""
}
