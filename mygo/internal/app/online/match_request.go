package online

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// A request lives until the last interested caller leaves. A short playback
// deadline must not cancel a simultaneous manual search.
type matchRequests struct {
	mu       sync.Mutex
	running  map[string]*matchRequest
	slots    map[string]chan struct{}
	cooldown map[string]time.Time
	catalogs map[string]*titleCatalog
	recovery chan struct{}
}
type matchRequest struct {
	done   chan struct{}
	cancel context.CancelFunc
	users  int
	value  any
	err    error
}

func matchDigest(v any) string {
	data, _ := json.Marshal(v)
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:16])
}

func inputKey(t *model.Track) string { return matchDigest(toMatchTrack(t)) }

func sharedMatchRequest[T any](ctx context.Context, c *Content, source, key string, fetch func(context.Context) (*T, error)) (*T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil {
		return fetch(ctx)
	}
	group := &c.requests
	key = source + "\x00" + key + "\x00" + fmt.Sprint(matchGeneration(c.Data))
	group.mu.Lock()
	if time.Now().Before(group.cooldown[source]) {
		group.mu.Unlock()
		return nil, trackmatch.ErrRateLimited
	}
	if group.running == nil {
		group.running = map[string]*matchRequest{}
		group.slots = map[string]chan struct{}{}
	}
	call := group.running[key]
	if call == nil {
		slots := group.slots[source]
		if slots == nil {
			slots = make(chan struct{}, 3)
			group.slots[source] = slots
		}
		work, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		call = &matchRequest{done: make(chan struct{}), cancel: cancel}
		group.running[key] = call
		go func() {
			defer cancel()
			select {
			case slots <- struct{}{}:
				if work.Err() == nil {
					group.mu.Lock()
					limited := time.Now().Before(group.cooldown[source])
					group.mu.Unlock()
					if limited {
						call.err = trackmatch.ErrRateLimited
					} else {
						call.value, call.err = fetch(work)
						if call.err != nil {
							var se *model.SourceError
							switch {
							case errors.As(call.err, &se) && se.Kind == model.SourceUnsupported:
								call.err = trackmatch.ErrUnsupported
							case strings.Contains(call.err.Error(), "HTTP 429") || strings.Contains(call.err.Error(), "rate_limited"):
								call.err = fmt.Errorf("%w: %w", trackmatch.ErrRateLimited, call.err)
								group.mu.Lock()
								if group.cooldown == nil {
									group.cooldown = map[string]time.Time{}
								}
								group.cooldown[source] = time.Now().Add(15 * time.Second)
								group.mu.Unlock()
							}
						}
					}
				} else {
					call.err = work.Err()
				}
				<-slots
			case <-work.Done():
				call.err = work.Err()
			}
			group.mu.Lock()
			if group.running[key] == call {
				delete(group.running, key)
			}
			close(call.done)
			group.mu.Unlock()
		}()
	}
	call.users++
	group.mu.Unlock()
	select {
	case <-ctx.Done():
		group.mu.Lock()
		call.users--
		if call.users == 0 && group.running[key] == call {
			delete(group.running, key)
			call.cancel()
		}
		group.mu.Unlock()
		return nil, ctx.Err()
	case <-call.done:
		v, _ := call.value.(*T)
		return v, call.err
	}
}

func peekMatch[T any](d *Data, key string, policy Policy) (*T, bool) {
	if d == nil {
		return nil, false
	}
	raw, age, ok := d.Peek(key, policy)
	if !ok || age >= policy.Fresh {
		return nil, false
	}
	var v T
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	return &v, true
}

// Invalidation of the app cache also fences late search responses.
func matchStore(d *Data, key string, policy Policy, value any, gen uint64) {
	if d == nil {
		return
	}
	if raw, err := json.Marshal(value); err == nil {
		d.store(key, policy, raw, gen)
	}
}
func matchGeneration(d *Data) uint64 {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gen
}

// Sample distinct tracks within an account and source. Keep only token counts
// and ID digests. Small samples are too biased to change query priority.
type titleCatalog struct {
	ids    map[string]bool
	counts map[string]int
}

func (g *matchRequests) learn(space string, tracks []*model.Track) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.catalogs == nil || len(g.catalogs) >= 16 && g.catalogs[space] == nil {
		g.catalogs = map[string]*titleCatalog{}
	}
	data := g.catalogs[space]
	for _, t := range tracks {
		if t == nil || t.ID == "" || len(t.Title) > 512 {
			continue
		}
		if data == nil || len(data.ids) >= 2048 || len(data.counts) >= 8192 {
			data = &titleCatalog{ids: map[string]bool{}, counts: map[string]int{}}
			g.catalogs[space] = data
		}
		id := matchDigest(t.ID)
		if data.ids[id] {
			continue
		}
		data.ids[id] = true
		seen := map[string]bool{}
		for _, token := range trackMatcher.SubstantiveTokens(t.Title) {
			if !seen[token] {
				data.counts[token]++
				seen[token] = true
			}
		}
	}
}

func (g *matchRequests) frequency(space string) func(string) float64 {
	return func(token string) float64 {
		g.mu.Lock()
		defer g.mu.Unlock()
		d := g.catalogs[space]
		if d == nil || len(d.ids) < 64 {
			return 0
		}
		return float64(d.counts[token]) / float64(len(d.ids))
	}
}
