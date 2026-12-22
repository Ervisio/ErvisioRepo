package instancesettings

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/Ervisio/ErvisioRepo/internal/config"
)

// Sources of the value of a setting.
const (
	SourceDefault = "default"
	SourceFile    = "file"
	SourceDB      = "db"
	SourceEnv     = "env"
)

// FromEnv reports whether an EREPO_ variable sets path. Lists cannot be set
// from the environment.
func FromEnv(path string, lookupEnv func(string) (string, bool)) bool {
	if lookupEnv == nil {
		return false
	}
	var tmpl config.Config
	if f, ok := Field(&tmpl, path); !ok || f.Kind() == reflect.Slice {
		return false
	}
	_, ok := lookupEnv(config.EnvName(path))
	return ok
}

// Locked reports whether path ignores the overrides of the web admin: it is
// listed in [settings] locked of base or set by an EREPO_ variable.
func Locked(base *config.Config, path string, lookupEnv func(string) (string, bool)) bool {
	return slices.Contains(base.Settings.Locked, path) || FromEnv(path, lookupEnv)
}

// Skipped is a stored override that Overlay did not apply.
type Skipped struct {
	Key    string
	Reason string
}

// Overlay returns a copy of base with the stored overrides applied.
// Overrides of locked or unknown keys, and those that would make the
// configuration invalid, are skipped and returned. base is not modified.
func Overlay(base *config.Config, overrides map[string]json.RawMessage, lookupEnv func(string) (string, bool)) (*config.Config, []Skipped) {
	var skipped []Skipped
	values := make(map[string]any, len(overrides))
	keys := make([]string, 0, len(overrides))
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		if !Editable(k) {
			skipped = append(skipped, Skipped{k, "not an editable setting"})
			continue
		}
		if Locked(base, k, lookupEnv) {
			skipped = append(skipped, Skipped{k, "locked"})
			continue
		}
		v, err := Normalize(k, overrides[k])
		if err != nil {
			skipped = append(skipped, Skipped{k, err.Error()})
			continue
		}
		values[k] = v
		keys = append(keys, k)
	}
	// All together first: settings that bound each other were valid as a
	// set when they were saved, whatever their order.
	if out, ok := overlayAll(base, keys, values); ok {
		return out, skipped
	}
	// Something is wrong: keep what still makes a valid configuration.
	out := *base
	for _, k := range keys {
		next := out
		if err := set(&next, k, values[k]); err != nil {
			skipped = append(skipped, Skipped{k, err.Error()})
			continue
		}
		if err := next.Validate(); err != nil {
			skipped = append(skipped, Skipped{k, fmt.Sprintf("invalid configuration: %v", err)})
			continue
		}
		out = next
	}
	return &out, skipped
}

func overlayAll(base *config.Config, keys []string, values map[string]any) (*config.Config, bool) {
	out := *base
	for _, k := range keys {
		if err := set(&out, k, values[k]); err != nil {
			return nil, false
		}
	}
	// Limits left at their default follow a stored value they bound: the
	// default of the longest wait used to be higher, the one of idle sessions
	// lower, and the threshold per account did not exist.
	def := config.Default().Auth
	if out.Auth.LoginBackoffMax == def.LoginBackoffMax {
		out.Auth.LoginBackoffMax = max(out.Auth.LoginBackoffMax, out.Auth.LoginBackoffBase)
	}
	if out.Auth.LoginFreeFailuresAccountAll == def.LoginFreeFailuresAccountAll {
		out.Auth.LoginFreeFailuresAccountAll = max(out.Auth.LoginFreeFailuresAccountAll, out.Auth.LoginFreeFailuresAccount)
	}
	if out.Auth.SessionIdleTimeout == def.SessionIdleTimeout {
		out.Auth.SessionIdleTimeout = min(out.Auth.SessionIdleTimeout, out.Auth.SessionMaxAge)
	}
	return &out, out.Validate() == nil
}
