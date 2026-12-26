package platform

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

const (
	// DefaultBackupIntervalHours is how often a full playlist snapshot runs
	// when the app is opened (24 hours by default; 0 disables periodic backups).
	DefaultBackupIntervalHours = 24
	// DefaultBackupMaxBytes is the combined size cap for all playlist backup
	// files (both change logs and periodic snapshots).
	DefaultBackupMaxBytes int64 = 10 << 20 // 10 MB
)

// BackupPlaylist is one playlist's minimal snapshot for lightweight text backup.
type BackupPlaylist struct {
	Source string
	ID     string
	Name   string
	Tracks []*model.Track
}

// BackupStatus summarizes the backup directory state for the Settings UI.
type BackupStatus struct {
	Dir          string
	TotalBytes   int64
	FileCount    int
	LastPeriodic time.Time
}

type backupState struct {
	LastPeriodicUnix int64 `json:"lastPeriodicUnix"`
}

// BackupManager writes lightweight UTF-8 playlist backups ("Title - Artist - Album")
// on playlist mutations and periodic intervals, enforcing a combined byte size cap.
type BackupManager struct {
	mu  sync.Mutex
	dir string
}

// NewBackupManager creates a backup manager storing files in dir.
func NewBackupManager(dir string) *BackupManager {
	return &BackupManager{dir: dir}
}

// Dir returns the directory where backups are stored.
func (m *BackupManager) Dir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dir
}

// SetDir updates the backup directory (e.g. after moving the app data root).
func (m *BackupManager) SetDir(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dir = dir
}

// FormatTrackLine formats a track in the lightweight "Title - Artist - Album"
// text representation.
func FormatTrackLine(t *model.Track) string {
	if t == nil {
		return ""
	}
	title := strings.TrimSpace(t.Title)
	artist := strings.TrimSpace(t.ArtistNames())
	album := strings.TrimSpace(t.Album.Name)
	var parts []string
	if title != "" {
		parts = append(parts, title)
	}
	if artist != "" {
		parts = append(parts, artist)
	}
	if album != "" {
		parts = append(parts, album)
	}
	return strings.Join(parts, " - ")
}

func sanitizeBackupToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "playlist"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r == '\n' || r == '\r' || r == '\t':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .-_")
	if out == "" {
		return "playlist"
	}
	if runes := []rune(out); len(runes) > 32 {
		out = string(runes[:32])
	}
	return out
}

func (m *BackupManager) statePath() string {
	return filepath.Join(m.dir, ".backup_state.json")
}

func (m *BackupManager) readStateLocked() backupState {
	var st backupState
	raw, err := os.ReadFile(m.statePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(raw, &st)
	return st
}

func (m *BackupManager) writeStateLocked(st backupState) error {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(m.statePath(), raw, 0o644)
}

// Status returns the current total backup bytes, file count, and last periodic
// backup timestamp.
func (m *BackupManager) Status() BackupStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.readStateLocked()
	var last time.Time
	if st.LastPeriodicUnix > 0 {
		last = time.Unix(st.LastPeriodicUnix, 0)
	}
	files := m.listBackupFilesLocked()
	var total int64
	for _, f := range files {
		total += f.size
	}
	return BackupStatus{
		Dir:          m.dir,
		TotalBytes:   total,
		FileCount:    len(files),
		LastPeriodic: last,
	}
}

// ShouldRunPeriodic reports whether a periodic full snapshot is due at now.
func (m *BackupManager) ShouldRunPeriodic(intervalHours int, now time.Time) bool {
	if intervalHours <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.readStateLocked()
	if st.LastPeriodicUnix <= 0 {
		return true
	}
	last := time.Unix(st.LastPeriodicUnix, 0)
	return now.Sub(last) >= time.Duration(intervalHours)*time.Hour
}

// RecordChange writes a lightweight change-log entry (with tracks snapshot when
// supplied, e.g. full playlist contents before deletion) and enforces maxBytes.
func (m *BackupManager) RecordChange(action, source, playlistID, playlistName, summary string, tracks []*model.Track, maxBytes int64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return "", err
	}
	now := time.Now()
	var b strings.Builder
	fmt.Fprintf(&b, "# Action: %s\n", action)
	fmt.Fprintf(&b, "# Time: %s\n", now.Format(time.RFC3339))
	if source != "" {
		fmt.Fprintf(&b, "# Source: %s\n", source)
	}
	if playlistName != "" || playlistID != "" {
		fmt.Fprintf(&b, "# Playlist: %s (%s)\n", playlistName, playlistID)
	}
	if summary != "" {
		fmt.Fprintf(&b, "# Summary: %s\n", summary)
	}
	if len(tracks) > 0 {
		fmt.Fprintf(&b, "# Tracks: %d\n\n", len(tracks))
		for _, t := range tracks {
			if line := FormatTrackLine(t); line != "" {
				b.WriteString(line)
				b.WriteByte('\n')
			}
		}
	}
	name := fmt.Sprintf("change-%s-%09d-%s-%s.txt",
		now.Format("20060102-150405"),
		now.Nanosecond(),
		sanitizeBackupToken(action),
		sanitizeBackupToken(playlistName),
	)
	full := filepath.Join(m.dir, name)
	if err := os.WriteFile(full, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	m.enforceSizeCapLocked(maxBytes)
	return full, nil
}

// WriteSnapshot writes a full lightweight snapshot of all playlists, updates
// the last periodic backup timestamp, and enforces maxBytes across ALL backup
// files (change logs + snapshots combined).
func (m *BackupManager) WriteSnapshot(playlists []BackupPlaylist, maxBytes int64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return "", err
	}
	now := time.Now()
	var b strings.Builder
	fmt.Fprintf(&b, "# Full Playlist Snapshot\n")
	fmt.Fprintf(&b, "# Time: %s\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "# Playlists: %d\n", len(playlists))
	for _, pl := range playlists {
		fmt.Fprintf(&b, "\n=== [%s] %s (%s) — %d ===\n", pl.Source, pl.Name, pl.ID, len(pl.Tracks))
		for _, t := range pl.Tracks {
			if line := FormatTrackLine(t); line != "" {
				b.WriteString(line)
				b.WriteByte('\n')
			}
		}
	}
	name := fmt.Sprintf("snapshot-%s-%09d.txt", now.Format("20060102-150405"), now.Nanosecond())
	full := filepath.Join(m.dir, name)
	if err := os.WriteFile(full, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	_ = m.writeStateLocked(backupState{LastPeriodicUnix: now.Unix()})
	log.Printf("backup: wrote snapshot %s (%d playlists, %d bytes)", name, len(playlists), b.Len())
	m.enforceSizeCapLocked(maxBytes)
	return full, nil
}

// EnforceSizeCap prunes the oldest backup files when total bytes exceed
// maxBytes (always keeping at least the newest 1 file).
func (m *BackupManager) EnforceSizeCap(maxBytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enforceSizeCapLocked(maxBytes)
}

type backupFileEntry struct {
	path    string
	name    string
	size    int64
	modTime time.Time
}

func (m *BackupManager) listBackupFilesLocked() []backupFileEntry {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil
	}
	var files []backupFileEntry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, backupFileEntry{
			path:    filepath.Join(m.dir, e.Name()),
			name:    e.Name(),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.Before(files[j].modTime)
		}
		return files[i].name < files[j].name
	})
	return files
}

func (m *BackupManager) enforceSizeCapLocked(maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	files := m.listBackupFilesLocked()
	var total int64
	for _, f := range files {
		total += f.size
	}
	pruned := 0
	for len(files) > 1 && total > maxBytes {
		oldest := files[0]
		if err := os.Remove(oldest.path); err == nil {
			total -= oldest.size
			pruned++
		}
		files = files[1:]
	}
	if pruned > 0 {
		log.Printf("backup: pruned %d oldest files to stay under %d bytes (remaining %d bytes)", pruned, maxBytes, total)
	}
}
