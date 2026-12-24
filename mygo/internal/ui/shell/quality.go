package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// QualityController coordinates audio quality options, per-track dynamic
// loading, and mid-track switching across the player bar, Now Playing, and
// General Settings.
type QualityController struct {
	app   App
	toast func(string)

	trackKey *ui.Signal[string]
	options  *ui.Signal[[]model.QualityOption]
	loading  *ui.Signal[bool]
	fetched  string // track key whose dynamic query was already started
}

func newQualityController(app App, toast func(string)) *QualityController {
	return &QualityController{
		app:      app,
		toast:    toast,
		trackKey: ui.NewSignal(""),
		options:  ui.NewSignalFunc([]model.QualityOption(nil), slices.Equal),
		loading:  ui.NewSignal(false),
	}
}

// standardQualities are the default three tiers offered for sources that
// declare no manifest qualities.
func standardQualities() []model.QualityOption {
	return []model.QualityOption{
		{ID: "standard", Label: l10n.QualityStandard(), ShortLabel: l10n.QualityStandardShort(), Description: l10n.QualityStandardDesc()},
		{ID: "high", Label: l10n.QualityHigh(), ShortLabel: l10n.QualityHighShort(), Description: l10n.QualityHighDesc(), Default: true},
		{ID: "lossless", Label: l10n.QualityLossless(), ShortLabel: l10n.QualityLosslessShort(), Description: l10n.QualityLosslessDesc()},
	}
}

// SourceOptions returns the static options for a plugin source, falling back
// to the standard three tiers when the plugin declares none.
func (q *QualityController) SourceOptions(source string) []model.QualityOption {
	if q.app.Content != nil {
		if declared := q.app.Content.SourceQualities(source); len(declared) > 0 {
			return declared
		}
	}
	return standardQualities()
}

// Preferred returns the effective preferred quality ID for source.
func (q *QualityController) Preferred(source string) string {
	var declared []model.QualityOption
	if q.app.Content != nil {
		declared = q.app.Content.SourceQualities(source)
	}
	saved := ""
	if q.app.Settings != nil {
		saved = q.app.Settings.StreamQuality(source)
	}
	return settings.ResolveQuality(saved, declared)
}

// Reset drops cached dynamic options (e.g., when accounts or plugin caches
// change).
func (q *QualityController) Reset() {
	q.fetched = ""
	q.trackKey.Set("")
	q.options.Set(nil)
	q.loading.Set(false)
}

// playbackSource returns the source plugin ID that handles qualities and
// streaming for t (following t.Fallback when its target plugin is running).
func (q *QualityController) playbackSource(t *model.Track) string {
	if t == nil {
		return ""
	}
	if q.app.Content != nil {
		if src, _ := q.app.Content.PlaybackSource(t); src != "" {
			return src
		}
	}
	return t.Source
}

// EnsureLoaded fetches per-track qualities for t if not already loaded in the
// current UI language and active playback source.
func (q *QualityController) EnsureLoaded(t *model.Track) {
	if t == nil || !t.FromPlugin() {
		q.Reset()
		return
	}
	key := t.Key()
	src := q.playbackSource(t)
	fetchKey := l10n.Current() + "|" + src + "|" + key
	if q.fetched == fetchKey {
		return
	}
	q.fetched = fetchKey
	q.trackKey.Set(key)
	q.options.Set(nil)
	if q.app.Content == nil || !q.app.Content.SourceCan(src, "qualities") {
		q.loading.Set(false)
		return
	}
	q.loading.Set(true)
	q.app.Content.TrackQualities(t, func(opts []model.QualityOption, err error) {
		if q.fetched != fetchKey {
			return
		}
		q.loading.Set(false)
		if err != nil {
			// Allow reopening the menu to retry after a transient error.
			q.fetched = ""
			return
		}
		if len(opts) > 0 {
			q.options.Set(opts)
		}
	})
}

// Open is called when the quality menu opens.
func (q *QualityController) Open() {
	q.EnsureLoaded(q.app.Playback.Current().Peek())
}

// State builds the reactive state for the quality button and popover menu.
func (q *QualityController) State() widget.QualityMenuState {
	t := q.app.Playback.Current().Get()
	if t == nil || !t.FromPlugin() {
		return widget.QualityMenuState{}
	}
	// Subscribe to plugin/content revisions so manifest qualities stay fresh.
	if q.app.Plugins != nil {
		q.app.Plugins.Watch()
	}
	if q.app.Content != nil {
		q.app.Content.Revision().Get()
	}
	src := q.playbackSource(t)
	opts := q.SourceOptions(src)
	if q.trackKey.Get() == t.Key() {
		if dyn := q.options.Get(); len(dyn) > 0 {
			opts = dyn
		}
	}
	preferred := q.Preferred(src)
	info := q.app.Playback.Stream().Get()
	actual := ""
	requested := preferred
	if info.TrackKey == t.Key() {
		actual = info.Quality
		if info.Requested != "" {
			requested = info.Requested
		}
	}
	// Pick display option: actual delivered tier when recognized, else preferred.
	displayID := preferred
	if actual != "" {
		if _, ok := findQuality(opts, actual); ok {
			displayID = actual
		}
	}
	shortLabel, fullLabel := displayID, displayID
	if opt, ok := findQuality(opts, displayID); ok {
		shortLabel = opt.ShortLabel
		if shortLabel == "" {
			shortLabel = opt.Label
		}
		fullLabel = opt.Label
	}
	spec := formatStreamSpec(info, t.Key())
	tip := l10n.AudioQuality() + " · " + fullLabel
	if info.TrackKey == t.Key() {
		if br := l10n.BitRate(info.BitRate); br != "" {
			tip += " · " + br
		}
	}
	fallbackLabel := ""
	if actual != "" && requested != "" && actual != requested {
		if opt, ok := findQuality(opts, actual); ok {
			fallbackLabel = opt.Label
		} else {
			fallbackLabel = actual
		}
	}
	return widget.QualityMenuState{
		ShortLabel:    shortLabel,
		Tooltip:       tip,
		Preferred:     preferred,
		Actual:        actual,
		Spec:          spec,
		FallbackLabel: fallbackLabel,
		Loading:       q.loading.Get(),
		Switching:     info.TrackKey == t.Key() && info.Switching,
		Options:       opts,
	}
}

// SelectCurrent switches quality for the currently playing online track.
func (q *QualityController) SelectCurrent(id string) {
	t := q.app.Playback.Current().Peek()
	if t == nil || !t.FromPlugin() {
		return
	}
	q.SelectSource(q.playbackSource(t), id)
}

// SelectSource saves and applies quality id for source, seamlessly switching
// the current track if its playback source is source.
func (q *QualityController) SelectSource(source, id string) {
	if source == "" || source == model.SourceLocal || !model.ValidQualityID(id) {
		return
	}
	t := q.app.Playback.Current().Peek()
	info := q.app.Playback.Stream().Peek()
	if t != nil && q.playbackSource(t) == source && info.TrackKey == t.Key() && !info.Switching &&
		q.Preferred(source) == id && (info.Quality == "" || info.Quality == id) {
		return
	}
	commit := func() {
		if q.app.Settings != nil {
			q.app.Settings.SetStreamQuality(source, id)
		}
		q.refreshAhead()
	}
	q.app.Playback.SwitchQuality(source, id, commit, func(_ playback.StreamInfo, err error) {
		if err != nil && q.toast != nil {
			q.toast(l10n.Why(err, l10n.AudioQualitySwitchFailed()))
		}
	})
}

func (q *QualityController) refreshAhead() {
	if q.app.Ahead == nil {
		return
	}
	cur := q.app.Playback.Current().Peek()
	entries := q.app.Playback.UpNext().Peek()
	upcoming := make([]*model.Track, 0, len(entries))
	for _, e := range entries {
		upcoming = append(upcoming, e.Track)
	}
	q.app.Ahead(cur, upcoming, q.app.Playback.Playing().Peek())
}

func findQuality(opts []model.QualityOption, id string) (model.QualityOption, bool) {
	for _, o := range opts {
		if o.ID == id {
			return o, true
		}
	}
	return model.QualityOption{}, false
}

func formatStreamSpec(info playback.StreamInfo, trackKey string) string {
	if info.TrackKey != trackKey {
		return ""
	}
	var parts []string
	if info.Type != "" {
		parts = append(parts, strings.ToUpper(info.Type))
	}
	if br := l10n.BitRate(info.BitRate); br != "" {
		parts = append(parts, br)
	}
	if info.Size > 0 {
		parts = append(parts, l10n.Bytes(info.Size))
	}
	return strings.Join(parts, " · ")
}
