package plugins

import (
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Plugins that update themselves are checked FirstUpdate after the start, then
// every UpdateInterval (24 hours).
const (
	FirstUpdate    = 30 * time.Second
	UpdateInterval = 24 * time.Hour
)

// CanCheckUpdate reports whether the plugin with id updates from a GitHub
// repository's releases.
func (m *Manager) CanCheckUpdate(id string) bool {
	g := plugin.ParseGitHub(m.UpdateOrigin(id))
	return g != nil && g.Ref == ""
}

// CheckUpdate looks for a newer release of the plugin with id and returns
// its version, or "" when it is up to date.
func (m *Manager) CheckUpdate(id string) (string, error) {
	g := plugin.ParseGitHub(m.UpdateOrigin(id))
	cur := m.ManifestOf(id)
	if g == nil || g.Ref != "" || cur == nil {
		return "", nil
	}
	v, err := m.Installer.LatestGitHubVersion(g)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	if v != "" && plugin.CompareVersions(v, cur.Info.Version) > 0 {
		m.st.Updates[id] = v
	} else {
		delete(m.st.Updates, id)
		v = ""
	}
	m.mu.Unlock()
	m.changed()
	return v, nil
}

// AutoUpdates are the plugins that install their new versions themselves.
func (m *Manager) AutoUpdates() []string { return m.o.Prefs.Plugins().AutoUpdatePlugins }

// SetAutoUpdate has a plugin install its new versions itself, or no longer. One
// known already is installed now.
func (m *Manager) SetAutoUpdate(id string, on bool) {
	m.o.Prefs.EditPlugins(func(p *platform.PluginPrefs) { p.AutoUpdatePlugins = toggle(p.AutoUpdatePlugins, id, on) })
	m.changed()
	if on {
		go m.autoUpdate()
	}
}

// SetPlaying tells the manager which plugin's song plays, "" for none: that
// plugin isn't updated under the song.
func (m *Manager) SetPlaying(source string) { m.playing.Store(&source) }

func (m *Manager) plays(id string) bool {
	at := m.playing.Load()
	return at != nil && *at == id
}

// UpdateReport groups plugin display names by the outcome of a manual run.
type UpdateReport struct {
	Current                                       int
	Updated, Failed, Unsupported, Review, Playing []string
}

// Updating reports whether a batch is underway. Views subscribe via Watch.
func (m *Manager) Updating() bool { return m.updating.Load() }

// UpdateAll checks and updates all eligible plugins without changing their
// automatic update preferences. A nil result means a batch is already running.
func (m *Manager) UpdateAll() *UpdateReport { return m.runUpdates(true, true) }

// CheckUpdates refreshes badges for everyone, but only installs opted-in updates.
func (m *Manager) CheckUpdates() { m.runUpdates(true, false) }

// autoUpdate applies already known updates when automatic updates are enabled.
func (m *Manager) autoUpdate() { m.runUpdates(false, false) }

type updateCandidate struct {
	card            Card
	origin, version string
	err             error
	pkg             *plugin.Package
}

func (m *Manager) runUpdates(check, manual bool) *UpdateReport {
	if !m.updating.CompareAndSwap(false, true) {
		return nil
	}
	m.changed()
	defer func() { m.updating.Store(false); m.changed() }()
	report := &UpdateReport{}
	var candidates []*updateCandidate
	seen := map[string]bool{}
	var checks sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, c := range m.Cards() {
		if !c.CanCheckUpdate {
			report.Unsupported = append(report.Unsupported, c.Name)
			continue
		}
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		item := &updateCandidate{card: c, origin: m.UpdateOrigin(c.ID), version: c.Update}
		candidates = append(candidates, item)
		if check {
			slots <- struct{}{}
			checks.Go(func() {
				defer func() { <-slots }()
				item.version, item.err = m.CheckUpdate(c.ID)
			})
		}
	}
	checks.Wait()
	// Stage downloads before taking the installation lock. Never hold it
	// during network I/O or reload the whole plugin set once per download.
	var staged []*updateCandidate
	for _, item := range candidates {
		c := item.card
		switch {
		case item.err != nil:
			log.Printf("plugin %s: update check: %v", c.ID, item.err)
			report.Failed = append(report.Failed, c.Name)
		case item.version == "":
			report.Current++
		case !manual && !slices.Contains(m.AutoUpdates(), c.ID):
			continue
		case m.plays(c.ID):
			report.Playing = append(report.Playing, c.Name)
		case c.Linked:
			report.Unsupported = append(report.Unsupported, c.Name)
		default:
			pkg, err := m.Installer.Fetch(item.origin)
			if err != nil {
				log.Printf("plugin %s: download update: %v", c.ID, err)
				report.Failed = append(report.Failed, c.Name)
				continue
			}
			defer pkg.Discard()
			item.pkg = pkg
			staged = append(staged, item)
		}
	}
	if len(staged) > 0 {
		m.applyUpdates(staged, manual, report)
	}
	return report
}

func (m *Manager) applyUpdates(staged []*updateCandidate, manual bool, report *UpdateReport) {
	m.work.Lock()
	defer m.work.Unlock()
	var installed []*updateCandidate
	reload := false
	for _, item := range staged {
		c, p := item.card, item.pkg
		cur := m.ManifestOf(c.ID)
		// Revalidate after downloads. A removed or replaced plugin must never
		// be resurrected, downgraded or granted new permissions by a batch.
		switch {
		case !manual && !slices.Contains(m.AutoUpdates(), c.ID):
			continue
		case cur == nil || m.UpdateOrigin(c.ID) != item.origin || m.installedDir(c.ID) != c.Dir || m.IsLinked(c.ID) ||
			!plugin.SameOrigin(item.origin, p.Origin) || p.Manifest.ID() != c.ID ||
			strings.TrimPrefix(p.Release, "v") != item.version || plugin.CompareVersions(p.Manifest.Info.Version, item.version) != 0 ||
			plugin.CompareVersions(p.Manifest.Info.Version, cur.Info.Version) <= 0:
			log.Printf("plugin %s: update source or version changed", c.ID)
			report.Failed = append(report.Failed, c.Name)
		case p.Blocked(m.o.AppVersion) != "" || plugin.PermissionsGrow(cur, p.Manifest):
			report.Review = append(report.Review, c.Name)
		case m.plays(c.ID):
			report.Playing = append(report.Playing, c.Name)
		default:
			reload = true
			if err := m.installLocked(p); err != nil {
				log.Printf("plugin %s: install update: %v", c.ID, err)
				report.Failed = append(report.Failed, c.Name)
				continue
			}
			installed = append(installed, item)
		}
	}
	if reload {
		m.load()
	}
	for _, item := range installed {
		c := item.card
		if cur := m.ManifestOf(c.ID); cur == nil || cur.Info.Version != item.pkg.Manifest.Info.Version {
			report.Failed = append(report.Failed, c.Name)
			continue
		}
		report.Updated = append(report.Updated, c.Name)
		if !manual && m.o.Toast != nil && m.o.AutoUpdated != nil {
			m.o.Toast(m.o.AutoUpdated(c.Name, item.version))
		}
	}
}

// Schedule checks plugins that update themselves shortly after start, then
// every UpdateInterval (24h), until stop is closed.
func (m *Manager) Schedule(stop <-chan struct{}) {
	go func() {
		wait := FirstUpdate
		for {
			select {
			case <-stop:
				return
			case <-time.After(wait):
			}
			wait = UpdateInterval
			if len(m.AutoUpdates()) > 0 {
				m.CheckUpdates()
			}
		}
	}()
}
