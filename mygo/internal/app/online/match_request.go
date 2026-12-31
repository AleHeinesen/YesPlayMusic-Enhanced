package online

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
	delay  time.Duration
	probe  chan struct{}
	reason error
}

func (m matchCooldown) Error() string { return m.reason.Error() }
func (m matchCooldown) Unwrap() error { return m.reason }

// MatchIssue is safe to display and compare in a reactive view. A zero value
// means the lookup completed, even if it returned no suitable recording.
type MatchIssue struct {
	Incomplete   bool
	Failed       bool
	Verification bool
	CheckOnly    bool
	RetryAt      time.Time
}

// A combined retry must wait for the slowest provider. An explicit
// verification request takes precedence over a generic security check.
func MatchIssueFor(err error) MatchIssue {
	if err == nil {
		return MatchIssue{}
	}
	issue := MatchIssue{Failed: true}
	switch e := err.(type) {
	case matchCooldown:
		issue = MatchIssueFor(e.reason)
		issue.RetryAt = e.until
		return issue
	case interface{ Unwrap() []error }:
		for _, cause := range e.Unwrap() {
			sub := MatchIssueFor(cause)
			if sub.RetryAt.After(issue.RetryAt) {
				issue.RetryAt = sub.RetryAt
			}
			if sub.Verification && (!issue.Verification || !sub.CheckOnly) {
				issue.Verification, issue.CheckOnly = true, sub.CheckOnly
			}
		}
		return issue
	case interface{ Unwrap() error }:
		if err != model.ErrSourceSecurityCheck && e.Unwrap() != nil {
			return MatchIssueFor(e.Unwrap())
		}
	}
	issue.Verification = errors.Is(err, model.ErrSourceVerification)
	issue.CheckOnly = errors.Is(err, model.ErrSourceSecurityCheck)
	return issue
}

// Caller holds mu. Retain a recent delay past its deadline so only a new
// response from the provider can increase it.
func (g *matchRequests) blocked(scope string) error {
	if state, ok := g.cooldown[scope]; ok {
		now := time.Now()
		if now.Before(state.until) {
			return state
		}
		if now.Sub(state.until) >= 5*time.Minute {
			delete(g.cooldown, scope)
		}
	}
	return nil
}

// Only real plugin responses reach this point. A burst of in-flight failures
// counts once. A late success cannot undo a sibling's active restriction.
func (g *matchRequests) finish(scope, source string, err error) error {
	if err == nil {
		g.mu.Lock()
		if state, ok := g.cooldown[scope]; ok && !time.Now().Before(state.until) {
			delete(g.cooldown, scope)
		}
		g.mu.Unlock()
		return nil
	}
	var se *model.SourceError
	if errors.As(err, &se) && se.Kind == model.SourceUnsupported {
		return trackmatch.ErrUnsupported
	}
	verification := errors.Is(err, model.ErrSourceVerification)
	if !verification && !errors.Is(err, trackmatch.ErrRateLimited) && !strings.Contains(err.Error(), "HTTP 429") && !strings.Contains(err.Error(), "rate_limited") {
		return err
	}

	g.mu.Lock()
	if g.cooldown == nil {
		g.cooldown = map[string]matchCooldown{}
	}
	state := g.cooldown[scope]
	now := time.Now()
	if !now.Before(state.until) {
		delay := min(2*time.Minute, max(15*time.Second, 2*state.delay))
		state = matchCooldown{until: now.Add(delay), delay: delay, probe: make(chan struct{}, 1), reason: trackmatch.ErrRateLimited}
	}
	checkOnly := errors.Is(err, model.ErrSourceSecurityCheck)
	if verification && !checkOnly {
		state.reason = errors.Join(trackmatch.ErrRateLimited, model.ErrSourceVerification)
	} else if checkOnly && !errors.Is(state.reason, model.ErrSourceVerification) {
		state.reason = errors.Join(trackmatch.ErrRateLimited, model.ErrSourceSecurityCheck)
	}
	g.cooldown[scope] = state
	g.mu.Unlock()
	log.Printf("match: source=%s restricted=true verification=%t check_only=%t cooldown=%s", source, verification, checkOnly, state.delay)
	state.reason = errors.Join(state.reason, err)
	return state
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

func inputKey(t *model.Track) string {
	return matchDigest([]any{t.Source, t.Fallback, t.Artists, toMatchTrack(t)})
}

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
	return c.key(source, "match15/"+matchDigest(scope)+"/")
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
		if provider != "netease" && provider != "qq" && c.Plugin != nil {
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
		// When a restriction expires, let one pending lookup test the
		// provider first. Wait outside the plugin slots so a restricted
		// catalog cannot occupy its sibling's capacity.
		probe := group.cooldown[scope].probe
		go func() {
			defer cancel()
			defer func() {
				group.mu.Lock()
				if group.running[key] == call {
					delete(group.running, key)
				}
				close(call.done)
				group.mu.Unlock()
			}()
			if probe != nil {
				select {
				case probe <- struct{}{}:
					defer func() { <-probe }()
				case <-work.Done():
					call.err = work.Err()
					return
				}
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-work.Done():
				call.err = work.Err()
				return
			}
			group.mu.Lock()
			call.err = group.blocked(scope)
			group.mu.Unlock()
			if call.err != nil {
				return
			}
			if call.err = work.Err(); call.err != nil {
				return
			}
			call.value, call.err = fetch(work)
			call.err = group.finish(scope, source, call.err)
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
