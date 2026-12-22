package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"math"
	"strings"
	"time"
)

// A proof of work replaces the waits of the web sign-in: after the free
// failures the browser solves a few small SHA-256 puzzles and may try again at
// once. The puzzles only make guessing cost something; what bounds it is the
// number of attempts a counter takes with a proof (proofLimit). Past it the
// waits are back, so that solving puzzles fast buys next to nothing.

// Size of the puzzles. One takes about 2^ProofBits hashes. A computer does 3
// to 5 million of them per second in the browser and a slow phone half a
// million, so the first proof takes about a second (6 on that phone) and the
// longest one 3 to 4 (25). Many small puzzles take a steadier time than a
// large one.
const (
	ProofBits   = 17
	proofFirst  = 24
	proofMost   = 96
	proofGrowth = 1.25 // at every further failure
)

const (
	proofTTL = 5 * time.Minute
	// proofHalfLife is the time after which an attempt made with a proof
	// counts half against proofLimit. It is much longer than the one of the
	// failures: the attempts with a proof are a reserve for people, not a
	// faster lane for programs.
	proofHalfLife = 12 * time.Hour
)

// proofLimit is how many attempts with a proof the counter of k takes, before
// they fade. The free failures scale it, so it follows the settings.
func (l *Limiter) proofLimit(k Key) float64 {
	n := float64(l.free(k))
	if k.Kind == LockAccountAll {
		return 2 * n
	}
	return 5 * n
}

func (e *entry) proofsAt(now time.Time) float64 {
	age := now.Sub(e.provedAt)
	if e.proofs == 0 || age <= 0 {
		return e.proofs
	}
	return e.proofs * math.Exp2(-float64(age)/float64(proofHalfLife))
}

// provable reports whether an attempt with a proof passes the wait of e.
func (l *Limiter) provable(e *entry, now time.Time) bool {
	return l.cfg.Proof && e.key.Channel == ChannelWeb && e.proofsAt(now)+1 <= l.proofLimit(e.key)
}

// puzzles is the size of the proof that passes the wait of e. The counters
// shared with other people grow it ten times more slowly.
func (l *Limiter) puzzles(e *entry, now time.Time) int {
	steps := float64(max(0, l.over(e, now)-1))
	if e.key.Kind != LockAccount {
		steps = math.Floor(steps / 10)
	}
	return int(min(proofMost, math.Round(proofFirst*math.Pow(proofGrowth, steps))))
}

// Demand is what an attempt needs before it is made.
type Demand struct {
	// Wait is the time left for a client without a proof.
	Wait time.Duration
	// Puzzles is the size of the proof that replaces the wait; 0 when there
	// is nothing to wait for or no proof can help.
	Puzzles int
}

// Demand reports what an attempt with keys needs now.
func (l *Limiter) Demand(keys ...Key) Demand {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.demand(keys, l.now())
}

func (l *Limiter) demand(keys []Key, now time.Time) Demand {
	var d Demand
	helps := true
	for _, k := range keys {
		wait := l.waitLocked(k.id(), now)
		if wait <= 0 {
			continue
		}
		d.Wait = max(d.Wait, wait)
		e := l.entries[k.id()]
		if !l.provable(e, now) {
			helps = false
			continue
		}
		d.Puzzles = max(d.Puzzles, l.puzzles(e, now))
	}
	if !helps {
		d.Puzzles = 0
	}
	return d
}

// Challenge is a proof to solve. For each puzzle i the client looks for a
// counter c such that SHA-256(SHA-256(Token) || i || c), with i and c as
// 32-bit big-endian numbers, starts with Bits zero bits.
type Challenge struct {
	Token     string
	Puzzles   int
	Bits      int
	ExpiresAt time.Time
}

// Proof is a solved challenge as sent by a client.
type Proof struct {
	Challenge string
	Solutions []uint32
}

// Solved is a proof that was checked; it still has to be spent.
type Solved struct {
	id      [proofIDSize]byte
	puzzles int
	expires time.Time
}

// The challenge is signed, not stored: identifier, number of puzzles, bits
// and expiry, then the signature, which also covers who it is for.
const (
	proofIDSize   = 12
	proofBodySize = proofIDSize + 2 + 1 + 8
	proofMACSize  = 16
)

func (l *Limiter) signProof(body []byte, login, ip string) []byte {
	m := hmac.New(sha256.New, l.secret[:])
	_, _ = m.Write([]byte("proof\x00"))
	_, _ = m.Write(body)
	_, _ = m.Write([]byte(AddressGroup(ip) + "\x00" + foldLogin(login)))
	return m.Sum(nil)[:proofMACSize]
}

func foldLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

// NewChallenge returns a challenge of the given size, good for one attempt to
// sign in as login (as typed) from the address of ip.
func (l *Limiter) NewChallenge(login, ip string, puzzles int) Challenge {
	expires := l.now().Add(proofTTL).Truncate(time.Second)
	body := make([]byte, proofBodySize, proofBodySize+proofMACSize)
	_, _ = rand.Read(body[:proofIDSize])
	binary.BigEndian.PutUint16(body[proofIDSize:], uint16(min(max(puzzles, 1), proofMost))) //nolint:gosec // clamped
	body[proofIDSize+2] = ProofBits
	binary.BigEndian.PutUint64(body[proofIDSize+3:], uint64(expires.Unix())) //nolint:gosec // after 1970
	return Challenge{Token: base64.RawURLEncoding.EncodeToString(append(body, l.signProof(body, login, ip)...)),
		Puzzles: puzzles, Bits: ProofBits, ExpiresAt: expires}
}

// Check verifies a proof for an attempt to sign in as login from the address
// of ip. It returns nil when there is none or it is not good: forged, meant
// for someone else, expired or not solved.
func (l *Limiter) Check(p *Proof, login, ip string) *Solved {
	if p == nil {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(p.Challenge)
	if err != nil || len(raw) != proofBodySize+proofMACSize {
		return nil
	}
	body, mac := raw[:proofBodySize], raw[proofBodySize:]
	if !hmac.Equal(mac, l.signProof(body, login, ip)) {
		return nil
	}
	s := &Solved{puzzles: int(binary.BigEndian.Uint16(body[proofIDSize:])),
		expires: time.Unix(int64(binary.BigEndian.Uint64(body[proofIDSize+3:])), 0)} //nolint:gosec // signed by this server
	copy(s.id[:], body)
	if !l.now().Before(s.expires) || len(p.Solutions) != s.puzzles {
		return nil
	}
	prefix := sha256.Sum256([]byte(p.Challenge))
	msg := make([]byte, sha256.Size+8)
	copy(msg, prefix[:])
	for i, c := range p.Solutions {
		binary.BigEndian.PutUint32(msg[sha256.Size:], uint32(i)) //nolint:gosec // at most proofMost
		binary.BigEndian.PutUint32(msg[sha256.Size+4:], c)
		sum := sha256.Sum256(msg)
		if binary.BigEndian.Uint32(sum[:])>>(32-body[proofIDSize+2]) != 0 {
			return nil
		}
	}
	return s
}

// spend uses up s if it is large enough and was never used.
func (l *Limiter) spend(s *Solved, puzzles int, now time.Time) bool {
	if s == nil || s.puzzles < puzzles || !now.Before(s.expires) {
		return false
	}
	if _, used := l.spent[s.id]; used {
		return false
	}
	// Every entry took an admitted attempt, so there are few of them.
	for id, until := range l.spent {
		if !now.Before(until) {
			delete(l.spent, id)
		}
	}
	l.spent[s.id] = s.expires
	return true
}
