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
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// A request lives until the last interested caller leaves. A short playback
// deadline must not cancel a simultaneous manual search.
type matchRequests struct {
	mu        sync.Mutex
	running   map[string]*matchRequest
	slots     map[string]chan struct{}
	cooldown  map[string]matchCooldown
	catalogMu sync.Mutex
	recovery  chan struct{}
}
type matchCooldown struct {
	until  time.Time
	reason error
}

// Caller holds mu. Keep only the reason needed by the UI.
func (g *matchRequests) blocked(scope string) error {
	if state, ok := g.cooldown[scope]; ok {
		if time.Now().Before(state.until) {
			return state.reason
		}
		delete(g.cooldown, scope)
	}
	return nil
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

func inputKey(t *model.Track) string { return matchDigest([]any{t.Source, t.Artists, toMatchTrack(t)}) }

// These are derived identities, not statements about current playback rights.
// They share request storage, age limits, invalidation and quota eviction.
func diskPolicy(p Policy) Policy { p.DiskOnly = true; return p }

var (
	identityPolicy    = diskPolicy(PolicyAlbum)
	artistMatchPolicy = diskPolicy(PolicyArtist)
)

// MatchScope invalidates a live menu and the auto-best decision together
// when a plugin switches its search catalog without switching accounts.
func (c *Content) MatchScope(s *plugin.Source) string {
	return strings.Join([]string{c.Space(s.ID()), s.Info().Version, s.Setting("searchMode"), s.Setting("activeProvider")}, "\x00")
}

// Include both catalogs. Track and album IDs are local to their provider.
func (c *Content) matchSpace(source, origin, provider string) string {
	if c == nil {
		return ""
	}
	scope := []string{c.Space(origin), provider}
	if c.Plugin != nil {
		for _, id := range []string{origin, source} {
			if id != "" && id != model.SourceLocal {
				if s := c.Plugin(id); s != nil {
					scope = append(scope, s.Info().Version, s.Setting("searchMode"), s.Setting("activeProvider"))
				}
			}
		}
	}
	return c.key(source, "match12/"+matchDigest(scope)+"/")
}

func sharedMatchRequest[T any](ctx context.Context, c *Content, source, key string, fetch func(context.Context) (*T, error)) (*T, error) {
	return sharedProviderRequest(ctx, c, source, "", key, fetch)
}

func sharedProviderRequest[T any](ctx context.Context, c *Content, source, provider, key string, fetch func(context.Context) (*T, error)) (*T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil {
		return fetch(ctx)
	}
	scope := c.Space(source)
	if source == "multisource" {
		if provider == "" && c.Plugin != nil {
			if s := c.Plugin(source); s != nil {
				provider = s.Setting("searchMode")
			}
		}
		if provider == "netease" || provider == "qq" {
			scope += "/" + provider
		}
	}
	group := &c.requests
	key = scope + "\x00" + key + "\x00" + fmt.Sprint(matchGeneration(c.Data))
	group.mu.Lock()
	if err := group.blocked(scope); err != nil {
		group.mu.Unlock()
		return nil, err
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
					limited := group.blocked(scope)
					group.mu.Unlock()
					if limited != nil {
						call.err = limited
					} else {
						call.value, call.err = fetch(work)
						if call.err != nil {
							var se *model.SourceError
							switch {
							case errors.As(call.err, &se) && se.Kind == model.SourceUnsupported:
								call.err = trackmatch.ErrUnsupported
							case errors.Is(call.err, model.ErrSourceVerification), errors.Is(call.err, trackmatch.ErrRateLimited), strings.Contains(call.err.Error(), "HTTP 429"), strings.Contains(call.err.Error(), "rate_limited"):
								reason := trackmatch.ErrRateLimited
								if errors.Is(call.err, model.ErrSourceVerification) {
									reason = errors.Join(reason, model.ErrSourceVerification)
								}
								call.err = fmt.Errorf("%w: %w", trackmatch.ErrRateLimited, call.err)
								group.mu.Lock()
								if group.cooldown == nil {
									group.cooldown = map[string]matchCooldown{}
								}
								if !errors.Is(group.blocked(scope), model.ErrSourceVerification) {
									group.cooldown[scope] = matchCooldown{time.Now().Add(15 * time.Second), reason}
								}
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
	IDs    map[string]bool
	Counts map[string]int
}

// Merge at most once per recall so pagination does not rewrite the file for
// every query. Lock just the read-modify-write, never the network request.
func (c *Content) learn(space string, tracks []*model.Track, gen uint64) {
	if len(tracks) == 0 || c.Data == nil || c.Data.dir() == "" {
		return
	}
	c.requests.catalogMu.Lock()
	defer c.requests.catalogMu.Unlock()
	key := space + "tokens"
	data, _ := peekMatch[titleCatalog](c.Data, key, identityPolicy)
	changed := false
	for _, t := range tracks {
		if t == nil || t.ID == "" || len(t.Title) > 512 {
			continue
		}
		id := matchDigest(t.ID)
		if data != nil && data.IDs[id] {
			continue
		}
		if data == nil || data.IDs == nil || data.Counts == nil || len(data.IDs) >= 2048 || len(data.Counts) >= 8192 {
			data = &titleCatalog{IDs: map[string]bool{}, Counts: map[string]int{}}
		}
		data.IDs[id] = true
		changed = true
		seen := map[string]bool{}
		for _, token := range trackMatcher.SubstantiveTokens(t.Title) {
			if !seen[token] {
				data.Counts[token]++
				seen[token] = true
			}
		}
	}
	if changed {
		matchStore(c.Data, key, identityPolicy, data, gen)
	}
}

// One lazy snapshot per search. Most successful first queries never need it.
func (c *Content) frequency(space string) func(string) float64 {
	load := sync.OnceValue(func() *titleCatalog {
		d, _ := peekMatch[titleCatalog](c.Data, space+"tokens", identityPolicy)
		return d
	})
	return func(token string) float64 {
		d := load()
		if d == nil || len(d.IDs) < 64 {
			return 0
		}
		return float64(d.Counts[token]) / float64(len(d.IDs))
	}
}
