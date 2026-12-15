package admin

import (
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/secret"
)

const cookieName = "pipelette_session"

// sessions are the signed-in browsers, in memory: a restart signs
// everyone out, which costs one password.
type sessions struct {
	mu   sync.Mutex
	idle time.Duration
	byID map[string]time.Time // token -> last use
	now  func() time.Time
}

func newSessions(idle time.Duration) *sessions {
	return &sessions{idle: idle, byID: map[string]time.Time{}, now: time.Now}
}

func (ss *sessions) create() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails (crypto/rand)
	id := base64.RawURLEncoding.EncodeToString(b)
	ss.mu.Lock()
	defer ss.mu.Unlock()
	now := ss.now()
	for k, t := range ss.byID {
		if now.Sub(t) > ss.idle {
			delete(ss.byID, k)
		}
	}
	ss.byID[id] = now
	return id
}

// touch reports whether the session is valid, and extends it.
func (ss *sessions) touch(id string) bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	t, ok := ss.byID[id]
	if !ok {
		return false
	}
	now := ss.now()
	if now.Sub(t) > ss.idle {
		delete(ss.byID, id)
		return false
	}
	ss.byID[id] = now
	return true
}

func (ss *sessions) end(id string) {
	ss.mu.Lock()
	delete(ss.byID, id)
	ss.mu.Unlock()
}

// throttle slows password guessing: after 5 failures from one address in
// a quarter of an hour, that address waits out the quarter.
type throttle struct {
	mu    sync.Mutex
	fails map[string][]time.Time
	now   func() time.Time
}

const (
	throttleWindow = 15 * time.Minute
	throttleMax    = 5
)

func newThrottle() *throttle { return &throttle{fails: map[string][]time.Time{}, now: time.Now} }

func (t *throttle) recent(ip string) []time.Time {
	cut := t.now().Add(-throttleWindow)
	keep := t.fails[ip][:0]
	for _, f := range t.fails[ip] {
		if f.After(cut) {
			keep = append(keep, f)
		}
	}
	if len(keep) == 0 {
		delete(t.fails, ip)
	} else {
		t.fails[ip] = keep
	}
	return keep
}

// attempt books a try for ip, counted as a failure until clear: false
// when ip is out of tries. Booking before the (slow) password check keeps
// parallel requests from all passing a check made before any failed.
func (t *throttle) attempt(ip string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.recent(ip)
	if len(r) >= throttleMax {
		return false
	}
	t.fails[ip] = append(r, t.now())
	return true
}

func (t *throttle) clear(ip string) {
	t.mu.Lock()
	delete(t.fails, ip)
	t.mu.Unlock()
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// checkPassword compares with the configured hash.
func (a *Admin) checkPassword(pw string) bool { return secret.Verify(a.hash, pw) }

// crossSite reports a request a page on another site made the browser
// send. Changes must come from the admin UI itself: the session cookie is
// SameSite=Strict already, and this refuses the rest (an old browser, a
// page on another port of the same host).
func crossSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return true
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || u.Host != r.Host {
			return true
		}
	}
	return false
}
