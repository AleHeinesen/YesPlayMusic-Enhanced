package shell

import (
	"maps"
	"slices"
	"strings"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// QualityController coordinates audio quality options, per-track dynamic
// loading, on-demand cross-source discovery, and mid-track switching across
// the player bar, Now Playing, and General Settings.
type QualityController struct {
	app   App
	toast func(string)

	trackKey    *ui.Signal[string]
	sourceOpts  *ui.Signal[map[string][]model.QualityOption]
	loading     *ui.Signal[bool]
	alts        *ui.Signal[[]online.AlternativeSource]
	loadingAlts *ui.Signal[bool]
	altIssue    *ui.Signal[online.MatchIssue]

	fetched     string // lang|baseSrc|activeSrc|activeID|trackKey
	altsFetched string // lang|runningIDs|exclude|trackKey
	retryAlts   bool
	altRequest  uint64
}

func newQualityController(app App, toast func(string)) *QualityController {
	return &QualityController{
		app:      app,
		toast:    toast,
		trackKey: ui.NewSignal(""),
		sourceOpts: ui.NewSignalFunc(map[string][]model.QualityOption(nil), func(a, b map[string][]model.QualityOption) bool {
			return maps.EqualFunc(a, b, slices.Equal)
		}),
		loading: ui.NewSignal(false),
		alts: ui.NewSignalFunc([]online.AlternativeSource(nil), func(a, b []online.AlternativeSource) bool {
			return slices.EqualFunc(a, b, func(x, y online.AlternativeSource) bool {
				return x.Source == y.Source && x.SourceName == y.SourceName && x.TrackID == y.TrackID && x.Approximate == y.Approximate && x.Evidence == y.Evidence && x.MatchSummary == y.MatchSummary && slices.Equal(x.Options, y.Options)
			})
		}),
		loadingAlts: ui.NewSignal(false),
		altIssue:    ui.NewSignal(online.MatchIssue{}),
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

func (q *QualityController) sourceName(source string) string {
	if q.app.Content != nil {
		return q.app.Content.SourceName(source)
	}
	return source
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

// Reset drops cached dynamic options and discovered alternative sources (e.g.,
// when accounts or plugin caches change).
func (q *QualityController) Reset() {
	q.fetched = ""
	q.altsFetched = ""
	q.altRequest++
	q.retryAlts = false
	q.altIssue.Set(online.MatchIssue{})
	q.trackKey.Set("")
	q.sourceOpts.Set(nil)
	q.loading.Set(false)
	q.alts.Set(nil)
	q.loadingAlts.Set(false)
}

func (q *QualityController) basePlaybackSource(t *model.Track) (source, id string) {
	if t == nil {
		return "", ""
	}
	if q.app.Content != nil {
		return q.app.Content.BasePlaybackSource(t)
	}
	return t.Source, t.ID
}

func (q *QualityController) playbackTarget(t *model.Track) (source, id, overrideQ string) {
	if t == nil {
		return "", "", ""
	}
	if q.app.Content != nil {
		return q.app.Content.PlaybackTarget(t)
	}
	return t.Source, t.ID, ""
}

// playbackSource returns the source plugin ID that handles qualities and
// streaming for t (following any saved override or t.Fallback when running).
func (q *QualityController) playbackSource(t *model.Track) string {
	src, _, _ := q.playbackTarget(t)
	return src
}

// EnsureLoaded fetches per-track qualities for t's base source (and any active
// per-track override source) if not already loaded in the current UI language.
func (q *QualityController) EnsureLoaded(t *model.Track) {
	if t == nil || !t.FromPlugin() {
		q.Reset()
		return
	}
	key := t.Key()
	baseSrc, baseID := q.basePlaybackSource(t)
	activeSrc, activeID, _ := q.playbackTarget(t)
	fetchKey := l10n.Current() + "|" + baseSrc + "|" + activeSrc + "|" + activeID + "|" + key
	if q.fetched == fetchKey {
		return
	}
	if q.trackKey.Peek() != key {
		q.altsFetched = ""
		q.altRequest++
		q.retryAlts = false
		q.altIssue.Set(online.MatchIssue{})
		q.alts.Set(nil)
		q.loadingAlts.Set(false)
	}
	q.fetched = fetchKey
	q.trackKey.Set(key)
	q.sourceOpts.Set(nil)

	type target struct{ src, id string }
	var targets []target
	if q.app.Content != nil && q.app.Content.SourceCan(baseSrc, "qualities") {
		targets = append(targets, target{baseSrc, baseID})
	}
	if activeSrc != baseSrc && q.app.Content != nil && q.app.Content.SourceCan(activeSrc, "qualities") {
		targets = append(targets, target{activeSrc, activeID})
	}
	if len(targets) == 0 {
		q.loading.Set(false)
		return
	}
	q.loading.Set(true)
	remaining := len(targets)
	hadErr := false
	for _, tg := range targets {
		src, tid := tg.src, tg.id
		q.app.Content.QualitiesFor(src, tid, func(opts []model.QualityOption, err error) {
			if q.fetched != fetchKey {
				return
			}
			if err != nil {
				hadErr = true
			} else if len(opts) > 0 {
				next := maps.Clone(q.sourceOpts.Peek())
				if next == nil {
					next = map[string][]model.QualityOption{}
				}
				next[src] = opts
				q.sourceOpts.Set(next)
			}
			remaining--
			if remaining == 0 {
				q.loading.Set(false)
				if hadErr {
					// Allow reopening the menu to retry after a transient error.
					q.fetched = ""
				}
			}
		})
	}
}

// EnsureAlternatives searches other enabled music source plugins on demand
// when the user opens the quality menu.
func (q *QualityController) EnsureAlternatives(t *model.Track) {
	if t == nil || !t.FromPlugin() || q.app.Content == nil || q.app.Content.Sources == nil {
		return
	}
	baseSrc, _ := q.basePlaybackSource(t)
	exclude := []string{baseSrc}
	if t.Source != "" && !slices.Contains(exclude, t.Source) {
		exclude = append(exclude, t.Source)
	}
	// Switching sources must not invalidate the current song's discoveries.
	// State merges the active row by both provider and recording ID.
	slices.Sort(exclude)

	var running []string
	hasCandidate := false
	for _, s := range q.app.Content.Sources() {
		if s == nil {
			continue
		}
		running = append(running, q.app.Content.MatchScope(s))
		if !slices.Contains(exclude, s.ID()) && q.app.Content.SourceCan(s.ID(), "search") && q.app.Content.SourceCan(s.ID(), "stream") {
			hasCandidate = true
		}
	}
	slices.Sort(running)
	altKey := l10n.Current() + "|" + strings.Join(running, ",") + "|" + strings.Join(exclude, ",") + "|" + online.MatchKey(t)
	var saved []online.AlternativeSource
	if q.altsFetched == altKey {
		if q.loadingAlts.Peek() {
			return
		}
		retry := q.retryAlts
		for _, alt := range q.alts.Peek() {
			// Another view may have completed verification since the
			// last opening. Recheck rights for its ID before showing it.
			if alt.Approximate {
				if _, verified := q.app.Content.PeekMatchMeta(alt.Source, t); verified || online.VerificationIncomplete(alt.Evidence) {
					retry = true
					continue
				}
			}
			saved = append(saved, alt)
			exclude = append(exclude, alt.Source)
		}
		if !retry {
			return
		}
	}
	q.altsFetched = altKey
	q.retryAlts = false
	q.altIssue.Set(online.MatchIssue{})
	q.altRequest++
	request := q.altRequest
	q.alts.Set(saved)
	q.loadingAlts.Set(hasCandidate)
	if !hasCandidate {
		return
	}
	// Retry failed providers without blanking successful rows. Invalidate
	// late callbacks even if the user has returned to the same song.
	publish := func(alts []online.AlternativeSource) {
		if request != q.altRequest {
			return
		}
		merged := slices.Concat(saved, alts)
		slices.SortFunc(merged, func(a, b online.AlternativeSource) int { return strings.Compare(a.Source, b.Source) })
		q.alts.Set(merged)
	}
	q.app.Content.AlternativeQualityUpdates(t, exclude, publish, func(alts []online.AlternativeSource, err error) {
		if request != q.altRequest {
			return
		}
		publish(alts)
		q.loadingAlts.Set(false)
		q.altIssue.Set(online.MatchIssueFor(err))
		q.retryAlts = err != nil || len(saved)+len(alts) == 0
	})
}

// Open is called when the quality menu opens.
func (q *QualityController) Open() {
	run := func() {
		t := q.app.Playback.Current().Peek()
		q.EnsureLoaded(t)
		q.EnsureAlternatives(t)
	}
	if q.app.System.Post != nil {
		q.app.System.Post(run)
		return
	}
	run()
}

// Surface missing credits and subtitles without replacing the original
// listing or labeling a verified recording as an approximate match.
func catalogSummary(score trackmatch.Score, summary string) string {
	if !score.Confident || score.Path == "partial-credits" || score.Path == "attribution" || score.Path == "release-credits" || score.Path == "release-live" {
		return summary
	}
	return ""
}

func matchReason(score trackmatch.Score) string {
	switch {
	case score.Confident:
		return ""
	case online.VerificationIncomplete(score):
		return l10n.MatchUnavailable()
	case score.Ambiguous:
		return l10n.MatchAmbiguous()
	case score.Path == "translation":
		return l10n.MatchTranslation()
	case !score.ArtistKnown || !score.DurationKnown:
		return l10n.MatchIncomplete()
	case score.ArtistRatio < 1:
		return l10n.MatchCreditsDiffer()
	default:
		return l10n.MatchVersionUncertain()
	}
}

// State builds the reactive state for the quality button and popover menu.
func (q *QualityController) State() widget.QualityMenuState {
	t := q.app.Playback.Current().Get()
	if t == nil || !t.FromPlugin() {
		return widget.QualityMenuState{}
	}
	// Subscribe to plugin, content, and settings revisions so options and
	// per-track overrides stay fresh.
	if q.app.Plugins != nil {
		q.app.Plugins.Watch()
	}
	if q.app.Content != nil {
		q.app.Content.Revision().Get()
	}
	if q.app.Settings != nil {
		q.app.Settings.TrackSource(t.Key())
		q.app.Settings.On(settings.AutoBestQuality)
	}

	autoBestOn := q.autoBestEnabled()
	hasOverride := q.app.Content != nil && q.app.Content.HasTrackOverride(t)
	autoBestActive := autoBestOn && !hasOverride

	baseSrc, baseID := q.basePlaybackSource(t)
	activeSrc, activeID, overrideQ := q.playbackTarget(t)

	sameTrack := q.trackKey.Get() == t.Key()
	var dynBySrc map[string][]model.QualityOption
	if sameTrack {
		dynBySrc = q.sourceOpts.Get()
	}
	optsFor := func(src string) []model.QualityOption {
		if dyn := dynBySrc[src]; len(dyn) > 0 {
			return dyn
		}
		return q.SourceOptions(src)
	}

	sections := []widget.QualitySection{{
		Source:     baseSrc,
		SourceName: q.sourceName(baseSrc),
		TrackID:    baseID,
		Primary:    true,
		Options:    optsFor(baseSrc),
	}}
	seen := map[string]bool{baseSrc: true}
	if activeSrc != "" && !seen[activeSrc] {
		seen[activeSrc] = true
		sec := widget.QualitySection{
			Source:     activeSrc,
			SourceName: q.sourceName(activeSrc),
			TrackID:    activeID,
			Primary:    false,
			Options:    optsFor(activeSrc),
		}
		if q.app.Content != nil {
			if m, ok := q.app.Content.PlaybackMatch(activeSrc, activeID, t); ok {
				sec.Approximate = m.Approximate
				sec.Incomplete = online.VerificationIncomplete(m.Evidence)
				sec.MatchSummary = catalogSummary(m.Evidence, m.Summary())
				sec.MatchReason = matchReason(m.Evidence)
			}
		}
		if sameTrack {
			for _, alt := range q.alts.Get() {
				if alt.Source == activeSrc && alt.TrackID == activeID {
					sec.Approximate = alt.Approximate
					sec.Incomplete = online.VerificationIncomplete(alt.Evidence)
					sec.MatchSummary = catalogSummary(alt.Evidence, alt.MatchSummary)
					sec.MatchReason = matchReason(alt.Evidence)
					if len(dynBySrc[activeSrc]) == 0 && len(alt.Options) > 0 {
						sec.Options = alt.Options
					}
					break
				}
			}
		}
		sections = append(sections, sec)
	}
	if sameTrack {
		for _, alt := range q.alts.Get() {
			if alt.Source == "" || seen[alt.Source] {
				continue
			}
			seen[alt.Source] = true
			opts := alt.Options
			if len(opts) == 0 {
				opts = q.SourceOptions(alt.Source)
			}
			name := alt.SourceName
			if name == "" {
				name = q.sourceName(alt.Source)
			}
			sections = append(sections, widget.QualitySection{
				Source:       alt.Source,
				SourceName:   name,
				TrackID:      alt.TrackID,
				Primary:      false,
				Approximate:  alt.Approximate,
				Incomplete:   online.VerificationIncomplete(alt.Evidence),
				MatchSummary: catalogSummary(alt.Evidence, alt.MatchSummary),
				MatchReason:  matchReason(alt.Evidence),
				Options:      opts,
			})
		}
	}

	preferred := overrideQ
	if preferred == "" {
		preferred = q.Preferred(activeSrc)
	}
	info := q.app.Playback.Stream().Get()
	displaySource, requested, delivered := activeSrc, preferred, ""
	if info.TrackKey == t.Key() {
		if info.Source != "" {
			displaySource = info.Source
		}
		delivered = info.Quality
		if info.Requested != "" || displaySource != activeSrc {
			requested = info.Requested
		}
	}
	var opts []model.QualityOption
	var displayID string
	for _, sec := range sections {
		if sec.Source == displaySource {
			opts, displayID = sec.Options, sec.TrackID
			break
		}
	}
	if len(opts) == 0 {
		opts = q.SourceOptions(displaySource)
	}
	option, fallbackLabel := menuQuality(opts, requested, delivered)
	if displaySource != activeSrc {
		fallbackLabel = ""
	}
	shortLabel := option.ShortLabel
	if shortLabel == "" {
		shortLabel = option.Label
	}
	displaySourceName := q.sourceName(displaySource)
	alternateSource := displaySource != "" && displaySource != t.Source

	var spec, playingSpec string
	if info.TrackKey == t.Key() {
		// A higher-resolution file can arrive under a lower requested
		// tier. The cache is keyed by the request, not the delivered tier.
		if q.app.Content != nil && displayID != "" {
			facts := q.app.Content.MeasuredAudio(displaySource, displayID, requested)
			if facts.Size > 0 {
				info.Size, info.SizeVerified = facts.Size, true
			}
			if facts.SampleRate > 0 {
				info.SampleRate = facts.SampleRate
			}
			if facts.BitDepth > 0 {
				info.BitDepth = facts.BitDepth
			}
			if facts.BitRate > 0 {
				info.BitRate = facts.BitRate
			}
		}
		if info.Size <= 0 {
			info.Size, info.SizeVerified = option.Size, option.SizeVerified
		}
		spec = formatStreamSpec(strings.ToUpper(info.Type), info)
		// Show measured specs only on the playing row. The catalog may
		// describe a different file, especially for a fallback provider.
		if resolution := l10n.AudioResolution(info.BitDepth, info.SampleRate); resolution != "" {
			playingSpec = formatStreamSpec(resolution, info)
		} else if info.SizeVerified || delivered != "" && delivered != option.ID {
			playingSpec = spec
		}
	}
	q.applyMeasurements(sections, displaySource, requested, option.ID)
	if displaySourceName != "" {
		if spec != "" {
			spec = displaySourceName + " · " + spec
		} else if alternateSource {
			spec = displaySourceName
		}
	}
	tip := l10n.AudioQuality()
	if displaySourceName != "" {
		tip += " · " + displaySourceName
	}
	if option.Label != "" {
		tip += " · " + option.Label
	}
	if info.TrackKey == t.Key() {
		if br := l10n.BitRate(info.BitRate); br != "" {
			tip += " · " + br
		}
	}
	return widget.QualityMenuState{
		ShortLabel:        shortLabel,
		AlternateSource:   alternateSource,
		AutoBestAvailable: q.app.Settings != nil,
		AutoBestActive:    autoBestActive,
		ActiveSource:      activeSrc,
		Tooltip:           tip,
		Preferred:         preferred,
		PlayingSource:     displaySource,
		PlayingOption:     option.ID,
		PlayingSpec:       playingSpec,
		Spec:              spec,
		FallbackLabel:     fallbackLabel,
		Loading:           q.loading.Get(),
		LoadingOthers:     q.loadingAlts.Get(),
		MatchIssue:        q.altIssue.Get(),
		Switching:         info.TrackKey == t.Key() && info.Switching,
		Sections:          sections,
	}
}

// applyMeasurements copies only the rows for which a file was observed.
// When a request delivers a different selectable tier, the playing row
// already shows the result. Keep the original request's description intact.
func (q *QualityController) applyMeasurements(sections []widget.QualitySection, displaySource, requested, playing string) {
	if q.app.Content == nil {
		return
	}
	for i := range sections {
		sec := &sections[i]
		var updated []model.QualityOption
		for j, opt := range sec.Options {
			if opt.Unavailable || sec.Source == displaySource && opt.ID == requested && playing != requested {
				continue
			}
			facts := q.app.Content.MeasuredAudio(sec.Source, sec.TrackID, opt.ID)
			if facts.Size > 0 {
				opt.Size, opt.SizeVerified = facts.Size, true
			}
			if facts.SampleRate > 0 || facts.BitDepth > 0 {
				opt.Description = ""
				opt.SampleRate, opt.BitDepth = facts.SampleRate, facts.BitDepth
			}
			if facts.BitRate > 0 {
				opt.BitRate = facts.BitRate
			}
			if opt != sec.Options[j] {
				if updated == nil {
					updated = slices.Clone(sec.Options)
				}
				updated[j] = opt
			}
		}
		if updated != nil {
			sec.Options = updated
		}
	}
}

func (q *QualityController) autoBestEnabled() bool {
	return q.app.Settings != nil && q.app.Settings.On(settings.AutoBestQuality)
}

// SelectCurrent switches quality (and optionally playback source) for the
// currently playing online track. Passing source=="" and qualityID=="auto"
// enables automatic multi-platform highest-quality selection for the track.
func (q *QualityController) SelectCurrent(source, trackID, qualityID string) {
	t := q.app.Playback.Current().Peek()
	if t == nil || !t.FromPlugin() {
		return
	}
	if source == "" && qualityID == "auto" {
		q.selectAutoBest(t)
		return
	}
	if source == "" || source == model.SourceLocal || !model.ValidQualityID(qualityID) {
		return
	}
	baseSrc, baseID := q.basePlaybackSource(t)
	activeSrc, activeID, overrideQ := q.playbackTarget(t)
	if trackID == "" {
		switch source {
		case baseSrc:
			trackID = baseID
		case activeSrc:
			trackID = activeID
		default:
			for _, alt := range q.alts.Peek() {
				if alt.Source == source {
					trackID = alt.TrackID
					break
				}
			}
		}
	}
	if trackID == "" {
		return
	}

	autoBestOn := q.autoBestEnabled()
	hasOverride := q.app.Content != nil && q.app.Content.HasTrackOverride(t)
	curPreferred := overrideQ
	if curPreferred == "" {
		curPreferred = q.Preferred(activeSrc)
	}
	info := q.app.Playback.Stream().Peek()
	curStreamSrc := info.Source
	if curStreamSrc == "" {
		curStreamSrc = activeSrc
	}
	// If auto-best is currently active and the user explicitly clicks the
	// currently playing tier, allow pinning it as a per-track override.
	alreadyPinned := !autoBestOn || hasOverride
	if alreadyPinned && info.TrackKey == t.Key() && !info.Switching &&
		activeSrc == source && activeID == trackID && curPreferred == qualityID &&
		curStreamSrc == source && (info.Quality == "" || info.Quality == qualityID) {
		return
	}

	approximate := false
	if source != baseSrc && q.app.Content != nil {
		m, _ := q.app.Content.PlaybackMatch(source, trackID, t)
		approximate = m.Approximate
		if q.trackKey.Peek() == t.Key() {
			for _, alt := range q.alts.Peek() {
				if alt.Source == source && alt.TrackID == trackID {
					approximate = alt.Approximate
					break
				}
			}
		}
	}
	prevSource := activeSrc
	commit := func() {
		if q.app.Settings != nil {
			if !autoBestOn && source == baseSrc && trackID == baseID {
				q.app.Settings.ClearTrackSource(t.Key())
				q.app.Settings.SetStreamQuality(source, qualityID)
			} else {
				q.app.Settings.SetTrackSource(t.Key(), model.TrackSourceChoice{
					Source:      source,
					ID:          trackID,
					Quality:     qualityID,
					Approximate: approximate,
				})
			}
		}
		q.refreshAhead()
		if prevSource != source && q.app.Lyrics != nil {
			q.app.Lyrics.Reload()
		}
	}
	q.app.Playback.SwitchTrackQuality(t.Key(), source, trackID, qualityID, commit, func(_ playback.StreamInfo, err error) {
		if err != nil && q.toast != nil {
			q.toast(l10n.Why(err, l10n.AudioQualitySwitchFailed()))
		}
	})
}

func (q *QualityController) selectAutoBest(t *model.Track) {
	if t == nil || !t.FromPlugin() {
		return
	}
	key := t.Key()
	prevSource, _, _ := q.playbackTarget(t)
	if q.app.Settings != nil {
		q.app.Settings.ClearTrackSource(key)
		q.app.Settings.Set(settings.AutoBestQuality, true)
	}
	if q.app.Content == nil {
		q.refreshAhead()
		return
	}
	// An explicit reset should also reconsider a previous downgrade.
	q.app.Content.ClearBestTarget(t)
	q.app.Playback.SwitchAutoQuality(key, func() {
		q.refreshAhead()
		if prevSource != q.playbackSource(t) && q.app.Lyrics != nil {
			q.app.Lyrics.Reload()
		}
	}, func(_ playback.StreamInfo, err error) {
		if err != nil && q.toast != nil {
			q.toast(l10n.Why(err, l10n.AudioQualitySwitchFailed()))
		}
	})
}

// SelectSource saves and applies quality id for source (used by General
// Settings), seamlessly switching the current track if it uses source without
// an explicit per-track cross-source override.
func (q *QualityController) SelectSource(source, id string) {
	if source == "" || source == model.SourceLocal || !model.ValidQualityID(id) {
		return
	}
	t := q.app.Playback.Current().Peek()
	commit := func() {
		if q.app.Settings != nil {
			q.app.Settings.SetStreamQuality(source, id)
		}
		q.refreshAhead()
	}
	// If auto-best is active or the currently playing track has a pinned
	// per-track override, update the source's fallback quality without
	// disturbing the active track.
	if t != nil && t.FromPlugin() && (q.autoBestEnabled() || (q.app.Content != nil && q.app.Content.HasTrackOverride(t))) {
		commit()
		return
	}
	info := q.app.Playback.Stream().Peek()
	if t != nil && q.playbackSource(t) == source && info.TrackKey == t.Key() && !info.Switching &&
		q.Preferred(source) == id && (info.Quality == "" || info.Quality == id) {
		return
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

// A source can deliver higher resolution through a lower, selectable tier.
// Keep the menu tied to a playable option and leave the stream metadata intact.
func menuQuality(opts []model.QualityOption, requested, delivered string) (model.QualityOption, string) {
	want, _ := findQuality(opts, requested)
	got, ok := findQuality(opts, delivered)
	if ok && !got.Unavailable {
		if rank := online.QualityRank(got); rank > 0 && rank < online.QualityRank(want) {
			return got, got.Label
		}
		return got, ""
	}
	if !want.Unavailable {
		return want, ""
	}
	return model.QualityOption{}, ""
}

func findQuality(opts []model.QualityOption, id string) (model.QualityOption, bool) {
	for _, o := range opts {
		if o.ID == id {
			return o, true
		}
	}
	return model.QualityOption{}, false
}

func formatStreamSpec(description string, info playback.StreamInfo) string {
	var parts []string
	if description != "" {
		parts = append(parts, description)
	}
	if br := l10n.BitRate(info.BitRate); br != "" {
		parts = append(parts, br)
	}
	if info.Size > 0 {
		parts = append(parts, l10n.AudioSize(info.Size, info.SizeVerified))
	}
	return strings.Join(parts, " · ")
}
