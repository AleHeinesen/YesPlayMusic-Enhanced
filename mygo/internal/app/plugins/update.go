package plugins

import (
	"context"
	"log"
	"strings"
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

// pluginDir returns the installed folder on disk for plugin id, if found.
func (m *Manager) pluginDir(id string) string {
	st := m.State()
	for _, s := range st.Plugins {
		if s.ID() == id {
			return s.Dir()
		}
	}
	for dir, man := range st.Disabled {
		if man != nil && man.ID() == id {
			return dir
		}
	}
	return ""
}

// IsGitUpstream reports whether plugin id lives in a git working tree with an
// "upstream" remote configured for automatic rebase updates.
func (m *Manager) IsGitUpstream(id string) bool {
	return platform.HasUpstreamRepo(m.pluginDir(id))
}

// CanCheckUpdate reports whether the plugin with id updates from a GitHub
// repository's releases or from a local git repo's "upstream" remote.
func (m *Manager) CanCheckUpdate(id string) bool {
	if g := plugin.ParseGitHub(m.UpdateOrigin(id)); g != nil && g.Ref == "" {
		return true
	}
	return m.IsGitUpstream(id)
}

// CheckGitUpdate runs a manual upstream rebase check for a git-backed plugin
// and reports whether it was already up to date (updated/conflict/dirty toasts
// are surfaced directly by SyncGitPlugin).
func (m *Manager) CheckGitUpdate(id string) (upToDate bool, err error) {
	res, err := m.SyncGitPlugin(id, true)
	if err != nil {
		return false, err
	}
	return res.Outcome == platform.SyncUpToDate, nil
}

// SyncGitPlugin checks a git-backed plugin's "upstream" remote and rebases
// cleanly onto it. On conflict (or post-rebase load failure), the rebase is
// aborted/rolled back and a toast is shown without modifying the plugin.
func (m *Manager) SyncGitPlugin(id string, manual bool) (platform.SyncResult, error) {
	dir := m.pluginDir(id)
	if dir == "" || !platform.HasUpstreamRepo(dir) {
		return platform.SyncResult{Outcome: platform.SyncNoUpstream}, nil
	}
	if !manual && m.plays(id) {
		return platform.SyncResult{Outcome: platform.SyncUpToDate}, nil
	}
	name := id
	if cur := m.ManifestOf(id); cur != nil && cur.Info.Name != "" {
		name = plugin.Translate(dir, m.lang(), cur.Info.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := platform.SyncUpstream(ctx, dir)
	if err != nil {
		return res, err
	}
	switch res.Outcome {
	case platform.SyncConflict:
		if m.o.Toast != nil && m.o.GitConflict != nil {
			msg := m.o.GitConflict(name)
			if len(res.ConflictFiles) > 0 {
				msg += " (" + strings.Join(res.ConflictFiles, ", ") + ")"
			}
			m.o.Toast(msg)
		}
		return res, nil
	case platform.SyncDirty:
		if manual && m.o.Toast != nil && m.o.GitDirty != nil {
			m.o.Toast(m.o.GitDirty(name))
		}
		return res, nil
	case platform.SyncUpdated:
		m.Load()
		if _, failed := m.State().Failed[dir]; failed {
			// Roll back cleanly if the rebased plugin fails to load.
			_ = platform.RollbackRepo(ctx, dir, res.BeforeHead)
			m.Load()
			res.Outcome = platform.SyncConflict
			if m.o.Toast != nil && m.o.GitConflict != nil {
				m.o.Toast(m.o.GitConflict(name))
			}
			return res, nil
		}
		if m.o.Toast != nil && m.o.GitUpdated != nil {
			m.o.Toast(m.o.GitUpdated(name, res.BehindCount))
		}
		return res, nil
	default:
		return res, nil
	}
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

func (m *Manager) gitAutoEnabled() bool {
	return m.o.AutoCheckGit == nil || m.o.AutoCheckGit()
}

func (m *Manager) hasGitUpstreamPlugins() bool {
	st := m.State()
	for _, s := range st.Plugins {
		if platform.HasUpstreamRepo(s.Dir()) {
			return true
		}
	}
	for dir := range st.Disabled {
		if platform.HasUpstreamRepo(dir) {
			return true
		}
	}
	return false
}

// CheckUpdates checks every plugin that can be, then installs the updates
// of those that update themselves (and rebases git-upstream plugins).
func (m *Manager) CheckUpdates() {
	st := m.State()
	ids := map[string]bool{}
	for _, s := range st.Plugins {
		ids[s.ID()] = true
	}
	for _, x := range st.Disabled {
		ids[x.ID()] = true
	}
	for id := range ids {
		if m.IsGitUpstream(id) {
			if m.gitAutoEnabled() {
				if _, err := m.SyncGitPlugin(id, false); err != nil {
					log.Printf("plugin %s: git upstream sync: %v", id, err)
				}
			}
			continue
		}
		if !m.CanCheckUpdate(id) {
			continue
		}
		if _, err := m.CheckUpdate(id); err != nil {
			log.Printf("plugin %s: update check: %v", id, err)
		}
	}
	m.autoUpdate()
}

// autoUpdate installs available updates of plugins that update themselves,
// except versions that ask for more permissions or a newer app, and the plugin
// whose song plays. One runs at a time.
func (m *Manager) autoUpdate() {
	if !m.updating.CompareAndSwap(false, true) {
		return
	}
	defer m.updating.Store(false)
	for _, id := range m.AutoUpdates() {
		if m.IsGitUpstream(id) {
			continue
		}
		m.mu.Lock()
		_, has := m.st.Updates[id]
		m.mu.Unlock()
		origin, cur := m.UpdateOrigin(id), m.ManifestOf(id)
		if !has || origin == "" || cur == nil || m.plays(id) {
			continue
		}
		p, err := m.Installer.Fetch(origin)
		if err != nil {
			log.Printf("plugin %s: auto update: %v", id, err)
			continue
		}
		_, conflict := m.Conflict(p)
		if p.Blocked(m.o.AppVersion) != "" || p.Manifest.ID() != id || conflict || plugin.PermissionsGrow(cur, p.Manifest) || m.plays(id) {
			p.Discard()
			continue
		}
		if err := m.Install(p); err != nil {
			log.Printf("plugin %s: auto update: %v", id, err)
			p.Discard()
			continue
		}
		if m.o.Toast != nil && m.o.AutoUpdated != nil {
			m.o.Toast(m.o.AutoUpdated(cur.Info.Name, p.Manifest.Info.Version))
		}
	}
}

// Schedule checks plugins that update themselves (and git-upstream plugins)
// shortly after start, then every UpdateInterval (24h), until stop is closed.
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
			if len(m.AutoUpdates()) > 0 || (m.gitAutoEnabled() && m.hasGitUpstreamPlugins()) {
				m.CheckUpdates()
			}
		}
	}()
}
