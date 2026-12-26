package plugins

import (
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// ErrSignInClosed is a web sign-in the user closed before it was done.
var ErrSignInClosed = errors.New("the sign-in window was closed")

// ErrSignInBusy is a web sign-in asked while another plugin's is open.
var ErrSignInBusy = errors.New("another plugin is signing in")

// WebSignIn is a sign-in page a plugin asked to show with host.webSignIn. It
// is done once every cookie in Until is one a request to CookiesOf sends.
type WebSignIn struct {
	owner                *plugin.Source
	PluginID, PluginName string
	URL, CookiesOf       string
	Until                []string
	UserAgent            string
	KeepSignIn           bool // if true, closing webSignIn lets the plugin stay in its interactive sign-in flow

	once sync.Once
	done chan webResult
}

type webResult struct {
	cookie string
	err    error
}

// SignInOption is a tab or platform group choice inside an interactive sign-in prompt.
type SignInOption struct {
	ID    string
	Label string
}

// SignInAction is a button shown inline next to a field or beside submit.
type SignInAction struct {
	ID           string
	Label        string
	Disabled     bool
	CooldownEnds time.Time
}

// SignInField is a text, password, or multiline input inside an interactive sign-in prompt.
type SignInField struct {
	Key         string
	Label       string
	Placeholder string
	Type        string // "text" (default), "password", "multiline"
	Value       string
	Action      *SignInAction
}

// SignInEvent is a user interaction delivered back to a plugin awaiting host.signInWait.
type SignInEvent struct {
	Type   string            // "tab", "group", "action", "submit", "cancel"
	ID     string            // tab/group/action ID
	Values map[string]string // field values at the time of the event
}

// SignInPrompt is what a plugin shows while it signs in (host.signInPrompt):
// a code to scan, optional method tabs/groups, form inputs, and status/error text.
type SignInPrompt struct {
	PluginID, PluginName string
	QR, Text             string
	Error                string
	SubmitText           string
	Busy                 bool
	Groups               []SignInOption
	ActiveGroup          string
	Tabs                 []SignInOption
	ActiveTab            string
	Fields               []SignInField
	Actions              []SignInAction
}

// accounts are who is signed in to each plugin, and the sign-ins under way.
type accounts struct {
	mu     sync.Mutex
	by     map[string]*model.Account
	gen    map[string]int // a cancelled sign-in's late answer no longer counts
	busy   map[string]bool
	events map[string]chan SignInEvent
	web    *WebSignIn
	// prompt is the sign-in prompt to show, nil for none.
	prompt *SignInPrompt
}

// Account is who is signed in to the plugin id, or nil.
func (m *Manager) Account(id string) *model.Account {
	m.acct.mu.Lock()
	defer m.acct.mu.Unlock()
	return m.acct.by[id]
}

// SigningIn reports whether the plugin id is signing in.
func (m *Manager) SigningIn(id string) bool {
	m.acct.mu.Lock()
	defer m.acct.mu.Unlock()
	return m.acct.busy[id]
}

func (m *Manager) setAccount(id string, a *model.Account) {
	who := ""
	if a != nil {
		who = a.ID
	}
	if m.o.Prefs.AccountID(id) != who {
		m.o.Prefs.SetAccountID(id, who)
		if m.o.AccountChanged != nil {
			m.o.AccountChanged(id)
		}
	}
	m.acct.mu.Lock()
	if m.acct.by == nil {
		m.acct.by = map[string]*model.Account{}
	}
	if a == nil {
		delete(m.acct.by, id)
	} else {
		m.acct.by[id] = a
	}
	m.acct.mu.Unlock()
	m.changed()
}

// refreshAccounts asks each running plugin that knows who is signed in.
func (m *Manager) refreshAccounts(list []*plugin.Source) {
	m.acct.mu.Lock()
	m.acct.by = nil
	m.acct.mu.Unlock()
	for _, s := range list {
		m.refreshAccount(s, false)
	}
}

// refreshAccount asks a plugin who is signed in, off the main thread. When it
// fails, nobody is shown, but who it was is still the best guess for what is
// kept.
func (m *Manager) refreshAccount(s *plugin.Source, hide bool) {
	if !s.Can(plugin.OpAccount) {
		return
	}
	go func() {
		a, err := s.Account()
		switch {
		case err == nil:
			m.setAccount(s.ID(), a)
		case hide:
			m.acct.mu.Lock()
			delete(m.acct.by, s.ID())
			m.acct.mu.Unlock()
			m.changed()
		}
	}()
}

// SignIn signs in to the plugin id off the main thread. done gets who signed
// in, nil when the plugin did not say, unless the sign-in was cancelled.
func (m *Manager) SignIn(id string, done func(a *model.Account, err error)) {
	s := m.Plugin(id)
	if s == nil {
		return
	}
	m.acct.mu.Lock()
	if m.acct.busy[id] {
		m.acct.mu.Unlock()
		return
	}
	if m.acct.busy == nil {
		m.acct.busy, m.acct.gen = map[string]bool{}, map[string]int{}
	}
	if m.acct.events == nil {
		m.acct.events = map[string]chan SignInEvent{}
	}
	m.acct.busy[id] = true
	m.acct.gen[id]++
	gen := m.acct.gen[id]
	evCh := make(chan SignInEvent, 16)
	m.acct.events[id] = evCh
	m.acct.mu.Unlock()
	m.changed()
	go func() {
		a, err := s.SignIn()
		if err == nil && a == nil && s.Can(plugin.OpAccount) {
			a, _ = s.Account()
		}
		m.acct.mu.Lock()
		current := m.acct.gen[id] == gen
		if current {
			delete(m.acct.busy, id)
			if m.acct.events[id] == evCh {
				close(evCh)
				delete(m.acct.events, id)
			}
			if m.acct.prompt != nil && m.acct.prompt.PluginID == id {
				m.acct.prompt = nil
			}
		}
		m.acct.mu.Unlock()
		if !current {
			return
		}
		if err == nil && a != nil {
			m.setAccount(id, a)
		} else {
			m.changed()
		}
		if done != nil && m.o.Post != nil {
			m.o.Post(func() { done(a, err) })
		}
	}()
}

// SignOut signs out of the plugin id; it blocks.
func (m *Manager) SignOut(id string) error {
	s := m.Plugin(id)
	if s == nil {
		return nil
	}
	if err := s.SignOut(); err != nil {
		return err
	}
	m.setAccount(id, nil)
	return nil
}

// ActiveSignInPrompt is the sign-in prompt to show, or nil.
func (m *Manager) ActiveSignInPrompt() *SignInPrompt {
	m.acct.mu.Lock()
	defer m.acct.mu.Unlock()
	return m.acct.prompt
}

// SendSignInEvent delivers a user interaction (tab switch, form submit, inline
// action click, etc.) to the plugin currently running signIn.
func (m *Manager) SendSignInEvent(pluginID string, ev SignInEvent) {
	if ev.Values != nil {
		ev.Values = maps.Clone(ev.Values)
	}
	m.acct.mu.Lock()
	ch := m.acct.events[pluginID]
	if ch != nil {
		select {
		case ch <- ev:
		default:
			// Drop oldest queued event if full so the latest user click wins.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
	m.acct.mu.Unlock()
}

// CancelSignIn closes the sign-in prompt and stops waiting for its sign-in:
// what the plugin answers later no longer counts.
func (m *Manager) CancelSignIn() {
	m.acct.mu.Lock()
	p := m.acct.prompt
	m.acct.prompt = nil
	if p != nil && m.acct.busy[p.PluginID] {
		delete(m.acct.busy, p.PluginID)
		m.acct.gen[p.PluginID]++
		if ch := m.acct.events[p.PluginID]; ch != nil {
			close(ch)
			delete(m.acct.events, p.PluginID)
		}
	}
	m.acct.mu.Unlock()
	m.changed()
}

func parseSignInOptions(v any) []SignInOption {
	raw, _ := v.([]any)
	if len(raw) == 0 {
		return nil
	}
	out := make([]SignInOption, 0, len(raw))
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["id"].(string)
		label, _ := m["label"].(string)
		if id == "" || label == "" {
			continue
		}
		out = append(out, SignInOption{ID: id, Label: label})
	}
	return out
}

func parseSignInAction(v any) *SignInAction {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	id, _ := m["id"].(string)
	label, _ := m["label"].(string)
	if id == "" || label == "" {
		return nil
	}
	act := &SignInAction{
		ID:       id,
		Label:    label,
		Disabled: m["disabled"] == true,
	}
	if until, ok := m["cooldownUntil"].(float64); ok && until > 0 {
		act.CooldownEnds = time.UnixMilli(int64(until))
	} else if sec, ok := m["cooldown"].(float64); ok && sec > 0 {
		act.CooldownEnds = time.Now().Add(time.Duration(sec * float64(time.Second)))
	}
	return act
}

func parseSignInFields(v any) []SignInField {
	raw, _ := v.([]any)
	if len(raw) == 0 {
		return nil
	}
	out := make([]SignInField, 0, len(raw))
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		key, _ := m["key"].(string)
		if key == "" {
			continue
		}
		label, _ := m["label"].(string)
		ph, _ := m["placeholder"].(string)
		typ, _ := m["type"].(string)
		val, _ := m["value"].(string)
		if typ == "" {
			typ = "text"
		}
		out = append(out, SignInField{
			Key:         key,
			Label:       label,
			Placeholder: ph,
			Type:        typ,
			Value:       val,
			Action:      parseSignInAction(m["action"]),
		})
	}
	return out
}

func parseSignInActions(v any) []SignInAction {
	raw, _ := v.([]any)
	if len(raw) == 0 {
		return nil
	}
	out := make([]SignInAction, 0, len(raw))
	for _, x := range raw {
		if a := parseSignInAction(x); a != nil {
			out = append(out, *a)
		}
	}
	return out
}

// signInPrompt shows what a plugin signing in asked to; a plugin that is not
// signing in shows nothing.
func (m *Manager) signInPrompt(s *plugin.Source, name string, args map[string]any) {
	str := func(k string) string { v, _ := args[k].(string); return v }
	m.acct.mu.Lock()
	if !m.acct.busy[s.ID()] {
		m.acct.mu.Unlock()
		return
	}
	p := &SignInPrompt{
		PluginID:    s.ID(),
		PluginName:  name,
		QR:          str("qr"),
		Text:        str("text"),
		Error:       str("error"),
		SubmitText:  str("submitText"),
		Busy:        args["busy"] == true,
		Groups:      parseSignInOptions(args["groups"]),
		ActiveGroup: str("activeGroup"),
		Tabs:        parseSignInOptions(args["tabs"]),
		ActiveTab:   str("activeTab"),
		Fields:      parseSignInFields(args["fields"]),
		Actions:     parseSignInActions(args["actions"]),
	}
	if p.QR == "" && p.Text == "" && p.Error == "" && p.SubmitText == "" &&
		len(p.Groups) == 0 && len(p.Tabs) == 0 && len(p.Fields) == 0 && len(p.Actions) == 0 {
		m.acct.prompt = nil
	} else {
		m.acct.prompt = p
	}
	m.acct.mu.Unlock()
	m.changed()
}

// signInWait waits for the next user interaction on s's active sign-in prompt,
// returning nil if timeoutMs elapses first or {"type":"cancel"} if cancelled.
func (m *Manager) signInWait(s *plugin.Source, args map[string]any) (any, error) {
	m.acct.mu.Lock()
	ch := m.acct.events[s.ID()]
	busy := m.acct.busy[s.ID()]
	m.acct.mu.Unlock()
	if !busy || ch == nil {
		return map[string]any{"type": "cancel"}, nil
	}
	var timeoutMs int
	switch v := args["timeoutMs"].(type) {
	case int:
		timeoutMs = v
	case float64:
		timeoutMs = int(v)
	}
	encode := func(ev SignInEvent) map[string]any {
		out := map[string]any{"type": ev.Type}
		if ev.ID != "" {
			out["id"] = ev.ID
		}
		if len(ev.Values) > 0 {
			vals := make(map[string]any, len(ev.Values))
			for k, v := range ev.Values {
				vals[k] = v
			}
			out["values"] = vals
		}
		return out
	}
	if timeoutMs > 0 {
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case ev, ok := <-ch:
			if !ok {
				return map[string]any{"type": "cancel"}, nil
			}
			return encode(ev), nil
		case <-timer.C:
			return nil, nil
		}
	}
	ev, ok := <-ch
	if !ok {
		return map[string]any{"type": "cancel"}, nil
	}
	return encode(ev), nil
}

// ActiveWebSignIn is the sign-in page to show, or nil.
func (m *Manager) ActiveWebSignIn() *WebSignIn {
	m.acct.mu.Lock()
	defer m.acct.mu.Unlock()
	return m.acct.web
}

// CompleteWebSignIn answers r: the cookie header, or why there is none.
// Closing it also stops waiting for the plugin's sign-in unless KeepSignIn is set.
func (m *Manager) CompleteWebSignIn(r *WebSignIn, cookie string, err error) {
	if r == nil {
		return
	}
	settled := false
	r.once.Do(func() { r.done <- webResult{cookie, err}; settled = true })
	if !settled {
		return
	}
	m.acct.mu.Lock()
	if m.acct.web == r {
		m.acct.web = nil
	}
	if err != nil && !r.KeepSignIn && m.acct.busy[r.PluginID] {
		delete(m.acct.busy, r.PluginID)
		m.acct.gen[r.PluginID]++
		if ch := m.acct.events[r.PluginID]; ch != nil {
			close(ch)
			delete(m.acct.events, r.PluginID)
		}
	}
	m.acct.mu.Unlock()
	m.changed()
}

// closeSignIns ends what a plugin closing showed to sign in: its page, and
// its prompt.
func (m *Manager) closeSignIns(s *plugin.Source) {
	m.acct.mu.Lock()
	web := m.acct.web
	if web != nil && web.owner != s {
		web = nil
	}
	if p := m.acct.prompt; p != nil && p.PluginID == s.ID() {
		m.acct.prompt = nil
	}
	if ch := m.acct.events[s.ID()]; ch != nil {
		close(ch)
		delete(m.acct.events, s.ID())
	}
	m.acct.mu.Unlock()
	if web != nil {
		m.CompleteWebSignIn(web, "", ErrSignInClosed)
	} else {
		m.changed()
	}
}

// webSignIn shows the page the plugin asked for and waits for its cookies.
func (m *Manager) webSignIn(s *plugin.Source, name string, args map[string]any) (any, error) {
	str := func(k string) string { v, _ := args[k].(string); return v }
	var until []string
	switch v := args["until"].(type) {
	case []string:
		until = v
	case []any:
		for _, x := range v {
			if t, ok := x.(string); ok {
				until = append(until, t)
			}
		}
	}
	r := &WebSignIn{owner: s, PluginID: s.ID(), PluginName: name, URL: str("url"), CookiesOf: str("cookiesOf"),
		Until: until, UserAgent: str("userAgent"), KeepSignIn: args["keepSignIn"] == true, done: make(chan webResult, 1)}
	m.acct.mu.Lock()
	old := m.acct.web
	// A plugin may start its own sign-in again, but not end another's.
	if old != nil && old.owner != s {
		m.acct.mu.Unlock()
		return nil, ErrSignInBusy
	}
	m.acct.web = r
	m.acct.mu.Unlock()
	if old != nil {
		old.once.Do(func() { old.done <- webResult{err: ErrSignInClosed} })
	}
	m.changed()
	res := <-r.done
	if res.err != nil {
		return nil, res.err
	}
	return map[string]any{"cookie": res.cookie}, nil
}
