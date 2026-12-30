package online

import "time"

const CommentFresh = 10 * time.Minute

var commentPolicy = Policy{Fresh: CommentFresh, MaxAge: CommentFresh}

// CommentScope separates native IDs, provider settings and accounts. Generation
// fences requests started before a cache clear but is not persisted.
type CommentScope struct {
	Key        string
	generation uint64
}

func (c *Content) commentPrefix(source string) string {
	scope := c.Space(source)
	if c.Plugin != nil && source != "" {
		if s := c.Plugin(source); s != nil {
			scope = c.MatchScope(s)
		}
	}
	return c.key(source, "comment-count/"+matchDigest(scope)+"/")
}

func (c *Content) CommentScope(source, id string) CommentScope {
	scope := CommentScope{Key: c.commentPrefix(source) + matchDigest(id)}
	if d := c.Data; d != nil {
		d.mu.Lock()
		scope.generation = d.clearGeneration
		d.mu.Unlock()
	}
	return scope
}

// CommentCount returns -1 when no fresh listing has established the total.
func (c *Content) CommentCount(k CommentScope) int {
	if v, ok := peekMatch[int](c.Data, k.Key, commentPolicy); ok && *v >= 0 {
		return *v
	}
	return -1
}

func (c *Content) SaveCommentCount(k CommentScope, total int) {
	d := c.Data
	if total < 0 || d == nil {
		return
	}
	d.mu.Lock()
	epoch, gen := d.clearGeneration, d.gen
	d.mu.Unlock()
	if epoch == k.generation {
		matchStore(d, k.Key, commentPolicy, total, gen)
	}
}
