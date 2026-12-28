// Package logstore shares log retention and disk eviction across writers.
package logstore

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

const RetentionDays = 3

var archive = regexp.MustCompile(`^.+-(\d{4}-\d{2}-\d{2})\.log$`)

// Candidate shares its writer's lock. Logs stay until rebuildable files are gone.
type Candidate struct {
	path string
	info os.FileInfo
	lock *sync.Mutex
	rank int
	age  time.Time
}

func File(path string, info os.FileInfo, lock *sync.Mutex, isLog bool) Candidate {
	c := Candidate{path: path, info: info, lock: lock, age: info.ModTime()}
	if isLog {
		c.rank = 2
		name := filepath.Base(path)
		if day, ok := ArchiveDate(name, time.Local); ok {
			c.rank = 1
			c.age = day
		} else if name != "app.log" && name != "crash.log" {
			// An idle plugin may have an unrotated log from an earlier day.
			now := time.Now()
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			if info.ModTime().Before(today) {
				c.rank = 1
			}
		}
	}
	return c
}

func ArchiveDate(name string, zone *time.Location) (time.Time, bool) {
	m := archive.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	day, err := time.ParseInLocation("2006-01-02", m[1], zone)
	return day, err == nil
}

// Evict compares archives across sources before touching live logs. Reserve
// headroom for rebuildable data, but stop before live logs once within budget.
func Evict(files []Candidate, need, headroom int64) int64 {
	if need <= 0 {
		return 0
	}
	slices.SortFunc(files, func(a, b Candidate) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return a.age.Compare(b.age)
	})
	var freed int64
	for _, c := range files {
		if freed >= need || (c.rank > 0 && freed >= need-headroom) {
			break
		}
		drop := need - freed
		if c.rank == 2 {
			// A large global reserve must not erase a small current log.
			drop = min(drop, drop-headroom+c.info.Size()/10)
		}
		freed += c.reclaim(drop)
	}
	return freed
}

func (c Candidate) reclaim(need int64) int64 {
	c.lock.Lock()
	defer c.lock.Unlock()
	st, err := os.Lstat(c.path)
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, c.info) || st.Size() != c.info.Size() || !st.ModTime().Equal(c.info.ModTime()) {
		return 0
	}
	if c.rank < 2 {
		if os.Remove(c.path) == nil {
			return st.Size()
		}
		return 0
	}
	// Preserve open descriptors, including the runtime's crash output. Move
	// the newest bytes down in bounded buffers before truncating the file.
	drop := min(st.Size(), need)
	if drop == 0 {
		return 0
	}
	f, err := os.OpenFile(c.path, os.O_RDWR, 0)
	if err != nil {
		return 0
	}
	defer f.Close()
	keep := st.Size() - drop
	if keep > 0 {
		if _, err := io.CopyN(f, io.NewSectionReader(f, drop, keep), keep); err != nil {
			return 0
		}
	}
	if f.Truncate(keep) != nil {
		return 0
	}
	return drop
}
