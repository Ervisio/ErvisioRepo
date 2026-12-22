package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Channel is a way to sign in. Each one has its own failure counters, so a
// git client with a dead token never slows down the web login.
type Channel string

// Channels of the failure counters.
const (
	ChannelWeb Channel = "web" // password and passkey login
	ChannelGit Channel = "git" // git over HTTPS and Git LFS
	ChannelSSH Channel = "ssh" // git over SSH
	ChannelMFA Channel = "mfa" // second factor codes
)

// LockKind says what a failure counter counts.
type LockKind string

// Kinds of failure counters.
const (
	// LockAddress counts the failures of one client address, whatever the
	// account.
	LockAddress LockKind = "address"
	// LockAccount counts the failures on one account from one address, so
	// that a stranger elsewhere cannot keep the owner out.
	LockAccount LockKind = "account"
	// LockAccountAll counts the failures on one account from every address;
	// its threshold is much higher (guesses spread over many addresses).
	LockAccountAll LockKind = "account_all"
)

// Key names one failure counter.
type Key struct {
	Channel Channel
	Kind    LockKind
	// Account is the user ID, or UnknownAccount(login) for a login that
	// matches no account.
	Account string
	// Address is the address group of the client, see AddressGroup.
	Address string
}

// AddressKey counts the failures of the address of ip on channel ch.
func AddressKey(ch Channel, ip string) Key {
	return Key{Channel: ch, Kind: LockAddress, Address: AddressGroup(ip)}
}

// AccountKeys count the failures of account on channel ch: from the address
// of ip, and from every address.
func AccountKeys(ch Channel, account, ip string) []Key {
	return []Key{
		{Channel: ch, Kind: LockAccount, Account: account, Address: AddressGroup(ip)},
		{Channel: ch, Kind: LockAccountAll, Account: account},
	}
}

// MFAKey counts the wrong second factor codes of an account. The caller has
// already passed the first factor, so it does not depend on the address.
func MFAKey(account string) Key {
	return Key{Channel: ChannelMFA, Kind: LockAccount, Account: account}
}

const unknownAccount = "name:"

// UnknownAccount is the account of a login that matches no user. It is
// counted like a real one, so that the answers do not tell them apart.
func UnknownAccount(login string) string { return unknownAccount + strings.ToLower(login) }

// AddressGroup is the part of a client address the counters use: the whole
// IPv4 address, or the /64 network of an IPv6 one (a single client usually
// owns all of it).
func AddressGroup(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// LimiterConfig tunes the brute-force protection.
type LimiterConfig struct {
	// Off stops counting sign-in failures. Second factor codes stay
	// protected: they are short enough to be guessed.
	Off bool
	// Proof lets the web sign-in replace a wait with a proof of work, see
	// proof.go.
	Proof bool
	// FreeFailuresAccount, FreeFailuresAccountAll and FreeFailuresIP are the
	// failures allowed before the backoff starts: on one account from one
	// address, on one account from every address, and per client address.
	FreeFailuresAccount    int
	FreeFailuresAccountAll int
	FreeFailuresIP         int
	// BackoffBase doubles at every further failure, up to BackoffMax.
	BackoffBase time.Duration
	BackoffMax  time.Duration
	// ActionsPerHour bounds the unauthenticated actions that send mail or
	// create accounts (register, password reset, resend), per client IP.
	ActionsPerHour int
}

// defaultFreeFailuresAll is the threshold of a configuration without one.
const defaultFreeFailuresAll = 100

// Second factor codes have only a million values, so whoever knows the
// password could go through them. Whatever the settings allow for passwords,
// at most mfaFreeFailures codes are free and the longest wait is at least
// mfaBackoffMax.
const (
	mfaFreeFailures = 5
	mfaBackoffMax   = 15 * time.Minute
)

func (c LimiterConfig) normalized() LimiterConfig {
	if c.BackoffBase <= 0 {
		c.BackoffBase = time.Second
	}
	if c.BackoffMax < c.BackoffBase {
		c.BackoffMax = c.BackoffBase
	}
	if c.FreeFailuresAccountAll <= 0 {
		c.FreeFailuresAccountAll = defaultFreeFailuresAll
	}
	return c
}

// Prefixes of the plain string keys (Fail, LoginWait), used by the limiters
// that do not need channels.
const (
	keyAccount = "acct:"
	keyIP      = "ip:"
)

// maxLimiterEntries bounds the memory of the limiter; when it is reached
// stale entries are dropped first, then the ones that lock nothing.
const maxLimiterEntries = 100_000

// maxSeen bounds the rejected credentials remembered per counter.
const maxSeen = 32

// Detail describes the last failure of a counter to the instance admins. It
// must never hold a secret: no password, token or code.
type Detail struct {
	// Name is the account, key fingerprint or token hint that failed.
	Name string
	// Reason is one of the Reason constants.
	Reason string
	// Agent is the client program (User-Agent or SSH version), cut short.
	Agent string
}

// Reasons of a failure.
const (
	ReasonPassword = "password"
	ReasonCode     = "code"      // second factor code
	ReasonPasskey  = "passkey"   // passkey or security key response
	ReasonToken    = "token"     // access token that does not exist
	ReasonJobToken = "job_token" // token of a finished Actions job
	ReasonAppToken = "app_token" // App installation token
	ReasonLFSToken = "lfs_token" // short-lived LFS token
	ReasonNotToken = "not_token" // something else sent as access token
	ReasonSSHKey   = "ssh_key"   // key of no account
	ReasonSSHUser  = "ssh_user"  // SSH login name other than git
)

const maxAgent = 120

// Lock is a counter past its free failures: it refuses attempts until Until,
// and one more failure starts another wait.
type Lock struct {
	// ID names the lock in the admin API; it does not reveal its key.
	ID  string
	Key Key
	Detail
	// Failures is the current weight of the counter, rounded.
	Failures    int
	LastFailure time.Time
	Until       time.Time
	Wait        time.Duration
	// Proof reports whether the website asks for a proof instead of the wait.
	Proof bool
}

// Limiter slows down repeated authentication failures with an exponential
// backoff and rate-limits mail-sending actions per IP. Failures lose weight
// with time. State is in memory: it resets on restart and is per process
// (PLAN §8.1).
type Limiter struct {
	now    func() time.Time
	secret [32]byte // keys the fingerprints of rejected credentials

	mu      sync.Mutex
	cfg     LimiterConfig
	entries map[string]*entry
	actions map[string]*bucket
	// spent holds the used proofs until they expire.
	spent  map[[proofIDSize]byte]time.Time
	onLock func(Lock)
}

type entry struct {
	id  string
	key Key
	// weight is the decayed number of failures at the instant last.
	weight float64
	last   time.Time
	until  time.Time // no attempt before this instant
	// pending attempts were admitted and are being checked; settled is
	// closed and replaced whenever one ends.
	pending int
	settled chan struct{}
	// proofs is the decayed number of failures made with a proof, at the
	// instant provedAt.
	proofs   float64
	provedAt time.Time
	// seen maps rejected credentials to when they were counted.
	seen     map[[16]byte]time.Time
	detail   Detail
	credited time.Time // last time a success halved this shared counter
	// reported counts the lock events sent (1 at the start, 2 at the
	// maximum), reportedAt is when the last one was.
	reported   uint8
	reportedAt time.Time
}

type bucket struct {
	start time.Time
	count int
}

// NewLimiter returns a Limiter. now may be nil (time.Now).
func NewLimiter(cfg LimiterConfig, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	l := &Limiter{cfg: cfg.normalized(), now: now, entries: map[string]*entry{}, actions: map[string]*bucket{},
		spent: map[[proofIDSize]byte]time.Time{}}
	_, _ = rand.Read(l.secret[:]) // crypto/rand.Read never fails (Go 1.24+)
	return l
}

// OnLock sets a function told when a counter starts to refuse attempts and
// when its wait first reaches the maximum. Call it before the first attempt.
func (l *Limiter) OnLock(fn func(Lock)) { l.onLock = fn }

// Configure replaces the settings at once. Waits longer than the new maximum
// are cut to it; turning the protection off lifts every lock but the second
// factor ones.
func (l *Limiter) Configure(cfg LimiterConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, e := range l.entries {
		e.weight, e.last = l.weight(e, now), now // decayed with the old half-life
	}
	l.cfg = cfg.normalized()
	for _, e := range l.entries {
		switch {
		case l.ignored(e.key):
			l.clear(e)
		case l.over(e, now) <= 0:
			e.until = time.Time{}
		case e.until.After(now.Add(l.longest(e.key))):
			e.until = now.Add(l.longest(e.key))
		}
	}
}

// ignored reports whether the counter of k is switched off.
func (l *Limiter) ignored(k Key) bool { return l.cfg.Off && k.Channel != ChannelMFA }

func (l *Limiter) free(k Key) int {
	switch {
	case k.Channel == ChannelMFA && (l.cfg.Off || l.cfg.FreeFailuresAccount <= 0):
		return mfaFreeFailures
	case k.Channel == ChannelMFA:
		return min(l.cfg.FreeFailuresAccount, mfaFreeFailures)
	case k.Kind == LockAddress:
		return l.cfg.FreeFailuresIP
	case k.Kind == LockAccountAll:
		return l.cfg.FreeFailuresAccountAll
	}
	return l.cfg.FreeFailuresAccount
}

// longest is the longest wait of the counter of k.
func (l *Limiter) longest(k Key) time.Duration {
	if k.Channel == ChannelMFA {
		return max(l.cfg.BackoffMax, mfaBackoffMax)
	}
	return l.cfg.BackoffMax
}

// halfLife is the time after which a failure counts half. It grows with the
// longest wait, so that waiting out a lock is worth something but not
// everything: a counter kept high by an endless retry comes down as soon as
// the retries stop.
func (l *Limiter) halfLife(k Key) time.Duration { return 4 * l.longest(k) }

func (l *Limiter) weight(e *entry, now time.Time) float64 {
	age := now.Sub(e.last)
	if e.weight == 0 || age <= 0 {
		return e.weight
	}
	return e.weight * math.Exp2(-float64(age)/float64(l.halfLife(e.key)))
}

// over is how many failures e holds beyond the free ones.
func (l *Limiter) over(e *entry, now time.Time) int {
	return int(math.Round(l.weight(e, now))) - l.free(e.key)
}

func (l *Limiter) backoff(k Key, over int) time.Duration {
	limit := l.longest(k)
	d := min(l.cfg.BackoffBase, limit)
	for i := 1; i < over && d < limit; i++ {
		d *= 2
	}
	return min(d, limit)
}

func (k Key) id() string {
	return string(k.Channel) + "|" + string(k.Kind) + "|" + k.Address + "|" + k.Account
}

func (l *Limiter) entry(id string, k Key, now time.Time) *entry {
	e := l.entries[id]
	if e == nil {
		l.gc(now)
		e = &entry{id: id, key: k, last: now, settled: make(chan struct{})}
		l.entries[id] = e
	}
	return e
}

func (e *entry) wake() {
	close(e.settled)
	e.settled = make(chan struct{})
}

// clear forgets the failures of e, keeping the attempts under way.
func (l *Limiter) clear(e *entry) {
	e.weight, e.until, e.seen, e.reported, e.proofs = 0, time.Time{}, nil, 0, 0
	e.wake()
}

// Wait reports how long the caller must wait before the next attempt for
// the given keys; zero means the attempt may proceed.
func (l *Limiter) Wait(keys ...Key) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		wait = max(wait, l.waitLocked(k.id(), now))
	}
	return wait
}

func (l *Limiter) waitLocked(id string, now time.Time) time.Duration {
	if e := l.entries[id]; e != nil && e.until.After(now) {
		return e.until.Sub(now)
	}
	return 0
}

// Attempt is an admitted sign-in attempt. Settle it with Fail, Succeed or
// Cancel; the first call wins, so Cancel can be deferred.
type Attempt struct {
	l    *Limiter
	keys []Key
	// proved holds the IDs of the counters whose wait a proof replaced.
	proved []string
	done   bool
}

// Reserve admits an attempt before its credentials are checked, or returns
// how long to wait. Attempts being checked hold a place: at most as many as
// there are free failures left run at once, and one at a time after that.
// The others wait for a result, so that a burst can neither test more
// passwords than allowed nor jump over the steps of the backoff.
func (l *Limiter) Reserve(ctx context.Context, keys ...Key) (*Attempt, time.Duration, error) {
	return l.ReserveWith(ctx, nil, keys...)
}

// ReserveWith is Reserve for a caller that may bring a proof (nil without
// one), which is spent when it replaces a wait.
func (l *Limiter) ReserveWith(ctx context.Context, proof *Solved, keys ...Key) (*Attempt, time.Duration, error) {
	for {
		attempt, wait, busy := l.tryReserve(proof, keys)
		if busy == nil {
			return attempt, wait, nil
		}
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, 0, fmt.Errorf("wait for a sign-in attempt: %w", ctx.Err())
		}
	}
}

func (l *Limiter) tryReserve(proof *Solved, keys []Key) (*Attempt, time.Duration, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	active := make([]Key, 0, len(keys))
	entries := make([]*entry, 0, len(keys))
	var proved []string
	for _, k := range keys {
		if l.ignored(k) {
			continue
		}
		active = append(active, k)
		if l.waitLocked(k.id(), now) > 0 {
			proved = append(proved, k.id())
		}
	}
	need := l.demand(active, now)
	if need.Wait > 0 && (proof == nil || need.Puzzles == 0) {
		return nil, need.Wait, nil
	}
	for _, k := range active {
		e := l.entry(k.id(), k, now)
		if e.pending >= max(1, -l.over(e, now)) {
			return nil, 0, e.settled
		}
		entries = append(entries, e)
	}
	if need.Wait > 0 && !l.spend(proof, need.Puzzles, now) {
		return nil, need.Wait, nil
	}
	for _, e := range entries {
		e.pending++
	}
	return &Attempt{l: l, keys: active, proved: proved}, 0, nil
}

// settle ends the attempt and runs fn on its counters.
func (a *Attempt) settle(fn func(now time.Time, entries []*entry) []Lock) {
	if a == nil || a.done {
		return
	}
	a.done = true
	l := a.l
	l.mu.Lock()
	now := l.now()
	entries := make([]*entry, 0, len(a.keys))
	for _, k := range a.keys {
		e := l.entry(k.id(), k, now)
		e.pending = max(0, e.pending-1)
		entries = append(entries, e)
	}
	var locks []Lock
	if fn != nil {
		locks = fn(now, entries)
	}
	for _, e := range entries {
		e.wake()
	}
	l.mu.Unlock()
	l.report(locks)
}

// Cancel ends an attempt that proved nothing (an internal error).
func (a *Attempt) Cancel() { a.settle(nil) }

// Fail ends an attempt with wrong credentials.
func (a *Attempt) Fail(d Detail) {
	a.settle(func(now time.Time, entries []*entry) []Lock {
		l := a.l
		var locks []Lock
		pair := 0.0
		for _, e := range entries {
			if l.ignored(e.key) {
				continue // switched off meanwhile
			}
			if e.key.Kind == LockAccountAll && pair > float64(l.free(e.key))/4 {
				continue // one address alone cannot lock the account everywhere
			}
			locks = append(locks, l.count(e, now, d)...)
			if slices.Contains(a.proved, e.id) {
				e.proofs, e.provedAt = e.proofsAt(now)+1, now
			}
			if e.key.Kind == LockAccount {
				pair = e.weight
			}
		}
		return locks
	})
}

// Succeed ends an attempt with good credentials. The failures of the account
// from this address are forgotten, here and in the shared counters. Once per
// window a success also halves what is left of a shared counter: people who
// mistype behind one address do not add up, while someone guessing cannot wash
// the counter with accounts of their own.
func (a *Attempt) Succeed() {
	a.settle(func(now time.Time, entries []*entry) []Lock {
		l := a.l
		i := slices.IndexFunc(entries, func(e *entry) bool { return e.key.Kind == LockAccount })
		if i < 0 {
			return nil
		}
		pair := entries[i]
		mine, proofs := l.weight(pair, now), pair.proofsAt(now)
		for _, e := range entries {
			if e == pair {
				continue
			}
			e.proofs, e.provedAt = max(0, e.proofsAt(now)-proofs), now
			w := max(0, l.weight(e, now)-mine)
			if w >= 1 && now.Sub(e.credited) >= l.halfLife(e.key) {
				w /= 2
				e.credited = now
			}
			e.weight, e.last = w, now
			if l.over(e, now) <= 0 {
				e.until, e.reported = time.Time{}, 0
			}
		}
		pair.weight, pair.last, pair.until, pair.reported, pair.proofs = 0, now, time.Time{}, 0, 0
		return nil
	})
}

// Reject records a credential whose lookup failed, for the credentials that
// are looked up before the counter is consulted (tokens, keys, passkeys): a
// valid one is never refused because of its address. It returns how long
// the address has to wait, or zero when this failure was within bounds.
//
// The same credential counts once per window, so that a program retrying a
// dead token does not lock the others behind its address. credential may be
// empty when it cannot repeat.
func (l *Limiter) Reject(k Key, credential string, d Detail) time.Duration {
	l.mu.Lock()
	if l.ignored(k) {
		l.mu.Unlock()
		return 0
	}
	now := l.now()
	e := l.entry(k.id(), k, now)
	if credential != "" && !e.remember(l.fingerprint(credential), now, l.halfLife(k)) {
		l.mu.Unlock()
		return 0
	}
	if wait := l.waitLocked(e.id, now); wait > 0 {
		l.mu.Unlock()
		return wait
	}
	locks := l.count(e, now, d)
	l.mu.Unlock()
	l.report(locks)
	return 0
}

func (l *Limiter) fingerprint(credential string) (fp [16]byte) {
	m := hmac.New(sha256.New, l.secret[:])
	_, _ = m.Write([]byte(credential))
	copy(fp[:], m.Sum(nil))
	return fp
}

// remember reports whether fp was not counted in the last window, and
// records it.
func (e *entry) remember(fp [16]byte, now time.Time, window time.Duration) bool {
	if t, ok := e.seen[fp]; ok && now.Sub(t) < window {
		return false
	}
	if len(e.seen) >= maxSeen {
		var oldest [16]byte
		var at time.Time
		for f, t := range e.seen {
			if at.IsZero() || t.Before(at) {
				oldest, at = f, t
			}
		}
		delete(e.seen, oldest)
	}
	if e.seen == nil {
		e.seen = map[[16]byte]time.Time{}
	}
	e.seen[fp] = now
	return true
}

// count adds a failure to e, starting or extending its wait.
func (l *Limiter) count(e *entry, now time.Time, d Detail) []Lock {
	if l.over(e, now) <= 0 && now.Sub(e.reportedAt) >= l.halfLife(e.key) {
		e.reported = 0 // the previous lock is over: the next one is news
	}
	e.weight, e.last = l.weight(e, now)+1, now
	if len(d.Agent) > maxAgent {
		d.Agent = strings.ToValidUTF8(d.Agent[:maxAgent], "")
	}
	e.detail = d
	over := l.over(e, now)
	if over <= 0 {
		return nil
	}
	wait := l.backoff(e.key, over)
	e.until = now.Add(wait)
	step := uint8(1)
	if wait >= l.longest(e.key) {
		step = 2
	}
	if e.reported >= step {
		return nil
	}
	e.reported, e.reportedAt = step, now
	return []Lock{l.lock(e, now)}
}

func (l *Limiter) lock(e *entry, now time.Time) Lock {
	id := l.fingerprint("lock|" + e.id)
	return Lock{ID: hex.EncodeToString(id[:]), Key: e.key, Detail: e.detail,
		Failures: int(math.Round(l.weight(e, now))), LastFailure: e.last, Until: e.until, Wait: e.until.Sub(now),
		Proof: l.provable(e, now)}
}

func (l *Limiter) report(locks []Lock) {
	if l.onLock == nil {
		return
	}
	for _, k := range locks {
		l.onLock(k)
	}
}

// listed reports whether e is shown to the admins: it refuses attempts, or
// will after one more failure. The second kind is what a program retrying
// with a bad credential looks like most of the time.
func (l *Limiter) listed(e *entry, now time.Time) bool {
	return e.key.Channel != "" && (e.until.After(now) || !e.until.IsZero() && l.over(e, now) > 0)
}

// Locks lists the counters past their free failures, the longest wait first.
func (l *Limiter) Locks() []Lock {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var out []Lock
	for _, e := range l.entries {
		if l.listed(e, now) {
			out = append(out, l.lock(e, now))
		}
	}
	slices.SortFunc(out, func(a, b Lock) int {
		if c := b.Until.Compare(a.Until); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Unlock lifts the lock with id and forgets its failures.
func (l *Limiter) Unlock(id string) (Lock, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, e := range l.entries {
		if !l.listed(e, now) {
			continue
		}
		if k := l.lock(e, now); k.ID == id {
			l.clear(e)
			return k, true
		}
	}
	return Lock{}, false
}

// ClearAccount forgets every failure on account, on all channels and from
// all addresses, and returns how many locks that lifted.
func (l *Limiter) ClearAccount(account string) int {
	return l.clearWhere(func(k Key) bool { return k.Account == account })
}

// ClearAddress forgets the failures of the address of ip on all channels.
func (l *Limiter) ClearAddress(ip string) int {
	group := AddressGroup(ip)
	return l.clearWhere(func(k Key) bool { return k.Address == group })
}

// ClearAll forgets every failure.
func (l *Limiter) ClearAll() int { return l.clearWhere(func(Key) bool { return true }) }

func (l *Limiter) clearWhere(match func(Key) bool) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, n := l.now(), 0
	for _, e := range l.entries {
		if e.key.Channel == "" || !match(e.key) {
			continue
		}
		if e.until.After(now) {
			n++
		}
		l.clear(e)
	}
	return n
}

// AccountKey and IPKey build the plain keys of LoginWait, Fail and Reset.
func AccountKey(login string) string { return keyAccount + login }

// IPKey is the plain key of a client IP.
func IPKey(ip string) string { return keyIP + ip }

func plainKey(k string) Key {
	if strings.HasPrefix(k, keyAccount) {
		return Key{Kind: LockAccount}
	}
	return Key{Kind: LockAddress}
}

// LoginWait is Wait for plain keys.
func (l *Limiter) LoginWait(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		wait = max(wait, l.waitLocked(k, now))
	}
	return wait
}

// Fail records a failed attempt on every plain key.
func (l *Limiter) Fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, k := range keys {
		l.count(l.entry(k, plainKey(k), now), now, Detail{})
	}
}

// Reset forgets the failures of a plain key.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entries[key]; e != nil {
		l.clear(e)
	}
}

// AllowAction counts one mail-sending action for key and reports whether it
// is within the hourly budget, or how long to wait otherwise.
func (l *Limiter) AllowAction(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.allow(key, l.cfg.ActionsPerHour)
}

// AllowRate is AllowAction with its own budget, for cheap actions that must
// not share the one of the mail-sending ones.
func (l *Limiter) AllowRate(key string, perHour int) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.allow(key, perHour)
}

func (l *Limiter) allow(key string, perHour int) (bool, time.Duration) {
	if perHour <= 0 {
		return true, 0
	}
	now := l.now()
	b := l.actions[key]
	if b == nil || now.Sub(b.start) >= time.Hour {
		if b == nil {
			l.gc(now)
		}
		b = &bucket{start: now}
		l.actions[key] = b
	}
	if b.count >= perHour {
		return false, b.start.Add(time.Hour).Sub(now)
	}
	b.count++
	return true, 0
}

// gc drops entries once the tables are full, down to nine tenths: first the
// forgotten ones, then those that lock nothing, then any. Called with mu
// held.
func (l *Limiter) gc(now time.Time) {
	if len(l.entries)+len(l.actions) < maxLimiterEntries {
		return
	}
	for k, b := range l.actions {
		if now.Sub(b.start) >= time.Hour {
			delete(l.actions, k)
		}
	}
	const target = maxLimiterEntries * 9 / 10
	drop := []func(*entry) bool{
		func(e *entry) bool { return l.weight(e, now) < 0.5 && e.proofsAt(now) < 0.5 },
		func(e *entry) bool { return !e.until.After(now) },
		func(*entry) bool { return true },
	}
	for i, unwanted := range drop {
		for k, e := range l.entries {
			if i > 0 && len(l.entries)+len(l.actions) <= target {
				return
			}
			if e.pending == 0 && unwanted(e) {
				delete(l.entries, k)
			}
		}
	}
	if len(l.entries)+len(l.actions) >= maxLimiterEntries {
		l.actions = map[string]*bucket{}
	}
}
