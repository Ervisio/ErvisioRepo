package config

import "sync/atomic"

// AuthPolicy is the [auth] section in force. The services that apply it read
// it at each use, so that a change saved by an administrator counts at once.
type AuthPolicy struct{ p atomic.Pointer[Auth] }

// NewAuthPolicy returns a policy that starts as a.
func NewAuthPolicy(a Auth) *AuthPolicy {
	l := &AuthPolicy{}
	l.Set(a)
	return l
}

// Get returns the policy in force.
func (l *AuthPolicy) Get() Auth { return *l.p.Load() }

// Set replaces the policy.
func (l *AuthPolicy) Set(a Auth) { l.p.Store(&a) }
