package storagecfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
)

// Promotion of a replica to primary on a policy that holds objects. The new
// primary goes in the overlay with the old one listed as draining; after the
// restart reads still find the objects recorded under the old primary, git
// manifests are copied at start (see gitstore.CopyManifests) and the
// relocation job moves the rows one by one (see tier.Relocate). When nothing
// is left the old primary is dropped from the draining list.
//
// A local old primary is emptied (its copies become cache entries when it is
// the cache). A remote one is a copy worth keeping: it becomes a replica at
// once, so that new objects are replicated there during the move too, and
// the relocation moves its rows without deleting its copies.

// Audit actions of a promotion.
const (
	ActionPromoted           = "admin.storage_promoted"
	ActionRelocationFinished = "storage.relocation_finished"
)

// States of a relocation, as shown by the admin API.
const (
	RelocationPendingRestart = "pending_restart"
	RelocationRunning        = "running"
	RelocationDone           = "done"
)

// settingRelocation holds the progress of the relocations started by Promote.
const settingRelocation = "storage.relocation"

// promoteGrace leaves out of the completeness check the objects whose first
// replication is most likely still queued.
const promoteGrace = 15 * time.Minute

// conditionalKinds are the target kinds whose stores write with
// compare-and-swap, which the git manifests need.
var conditionalKinds = []string{"local", "s3"}

// relocationEntry is the stored progress of one promoted policy.
type relocationEntry struct {
	From []string `json:"from"`
	To   string   `json:"to"`
	// Keep is set when the old primaries stay replicas (missing in the
	// progress saved by 1.24.0, which always emptied them).
	Keep       bool       `json:"keep,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	LastRunAt  *time.Time `json:"lastRunAt,omitempty"`
	Moved      int64      `json:"moved"`
	MovedBytes int64      `json:"movedBytes"`
	Failed     int64      `json:"failed"`
	LastError  string     `json:"lastError,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type relocationState map[string]*relocationEntry

type settingsRW interface {
	GetSetting(ctx context.Context, key string) (dbgen.Setting, error)
	UpsertSetting(ctx context.Context, arg dbgen.UpsertSettingParams) error
}

func loadRelocation(ctx context.Context, q settingsRW) (relocationState, error) {
	st := relocationState{}
	row, err := q.GetSetting(ctx, settingRelocation)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load relocation progress: %w", err)
	}
	if err := json.Unmarshal(row.Value, &st); err != nil || st == nil {
		return relocationState{}, nil //nolint:nilerr // progress only: a bad value starts over
	}
	return st, nil
}

func saveRelocation(ctx context.Context, q settingsRW, st relocationState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode relocation progress: %w", err)
	}
	if err := q.UpsertSetting(ctx, dbgen.UpsertSettingParams{Key: settingRelocation, Value: raw}); err != nil {
		return fmt.Errorf("store relocation progress: %w", err)
	}
	return nil
}

// dropRelocation forgets the progress of a promotion undone before the restart.
func dropRelocation(ctx context.Context, q settingsRW, policy string) error {
	st, err := loadRelocation(ctx, q)
	if err != nil {
		return err
	}
	if _, ok := st[policy]; !ok {
		return nil
	}
	delete(st, policy)
	return saveRelocation(ctx, q, st)
}

// Promote makes target the primary of the given policies, or of every policy
// that has it as a replica when policies is empty. Each policy must have the
// target as a replica with every object older than a few minutes copied
// there, no primary change pending and no relocation running; for git the
// target must support conditional writes. The old primary stays as a
// draining location until the relocation job has moved its rows; a remote
// old primary is also made a replica and keeps its copies, a local one is
// emptied. The change applies after a restart.
func (s *Service) Promote(ctx context.Context, actor uuid.UUID, ip, target string, policies []string) (View, error) {
	target = strings.TrimSpace(target)
	names := slices.Clone(policies)
	slices.Sort(names)
	names = slices.Compact(names)
	return s.mutate(ctx, func(q *dbgen.Queries, doc *Doc) (audit.Event, error) {
		next, err := applyPolicies(s.opt.File.Policy, *doc)
		if err != nil {
			return audit.Event{}, err
		}
		kind := s.targetKind(*doc, target)
		if kind == "" {
			return audit.Event{}, fieldErr("target", "%q is not a configured target", target)
		}
		if len(names) == 0 {
			for _, name := range slices.Sorted(maps.Keys(next)) {
				if slices.Contains(next[name].Replicas, target) {
					names = append(names, name)
				}
			}
			if len(names) == 0 {
				return audit.Event{}, fieldErr("target", "%q is not a replica of any data type", target)
			}
		}
		rows, err := q.CountPendingReplicasByPolicy(ctx, pgtype.Timestamptz{Time: time.Now().Add(-promoteGrace), Valid: true})
		if err != nil {
			return audit.Event{}, fmt.Errorf("count pending replicas: %w", err)
		}
		pending := map[string]int64{}
		for _, r := range rows {
			pending[r.Policy] = r.Objects
		}
		state, err := loadRelocation(ctx, q)
		if err != nil {
			return audit.Event{}, err
		}
		if doc.Policies == nil {
			doc.Policies = map[string]PolicyOverride{}
		}
		now := time.Now().UTC()
		var p problems
		for _, name := range names {
			cur, ok := next[name]
			run := s.opt.Running.Policy[name]
			switch {
			case !ok:
				p.add("policies", "%s is not a data type of config.toml", name)
			case cur.Primary == target:
				p.add("policies", "%q is already the primary of %s", target, name)
			case !slices.Contains(cur.Replicas, target):
				p.add("policies", "%q is not a replica of %s: add it as a replica and let the copy finish first", target, name)
			case len(cur.Draining) > 0 || len(run.Draining) > 0:
				p.add("policies", "the objects of %s are still moving to %q: wait until the move ends", name, cur.Primary)
			case cur.Primary != run.Primary:
				p.add("policies", "the primary of %s already changes to %q at the next restart: restart the server first", name, cur.Primary)
			case name == "git" && !slices.Contains(conditionalKinds, kind):
				p.add("target", "git needs a target with conditional writes (S3 or local); %q is %s", target, kind)
			case pending[name] > 0:
				p.add("policies", "%d objects of %s are not on every replica yet: wait for the replication (or Resync the policy) and try again", pending[name], name)
			default:
				keep := s.targetKind(*doc, cur.Primary) != "local"
				ov := PolicyOverride{Primary: target, Cache: cur.Cache, Draining: []string{cur.Primary}, KeepDraining: keep}
				for _, r := range cur.Replicas {
					switch {
					case r != target:
						ov.Replicas = append(ov.Replicas, r)
					case keep:
						ov.Replicas = append(ov.Replicas, cur.Primary) // the two swap roles
					}
				}
				if ov.Replicas == nil {
					ov.Replicas = []string{}
				}
				if prev, ok := doc.Policies[name]; ok {
					ov.CacheTTLSeconds = prev.CacheTTLSeconds
				}
				doc.Policies[name] = ov
				state[name] = &relocationEntry{From: ov.Draining, To: target, Keep: keep, StartedAt: now}
			}
		}
		if err := p.err(); err != nil {
			return audit.Event{}, err
		}
		if err := saveRelocation(ctx, q, state); err != nil {
			return audit.Event{}, err
		}
		return audit.Event{Actor: actor, Action: ActionPromoted, TargetType: "storage_target", TargetID: target, IP: ip,
			Data: map[string]any{"target": target, "policies": names}}, nil
	})
}

// targetKind returns the kind of a target of the file or of doc, or "".
func (s *Service) targetKind(doc Doc, name string) string {
	for _, t := range s.opt.File.Targets {
		if t.Name == name {
			return t.Kind
		}
	}
	if i := doc.target(name); i >= 0 {
		return doc.Targets[i].Kind
	}
	return ""
}

// RelocationView is the progress of one promoted policy.
type RelocationView struct {
	Policy string
	From   []string
	To     string
	// Keep is set when the old primaries stay replicas and keep their copies.
	Keep  bool
	State string
	// ObjectsLeft and BytesLeft are still recorded under the old
	// primaries; the totals count the policy wherever its objects are.
	ObjectsLeft, BytesLeft, ObjectsTotal, BytesTotal int64
	Moved, MovedBytes, Failed                        int64
	LastError                                        string
	StartedAt                                        time.Time
	LastRunAt, FinishedAt                            time.Time // zero when unknown
}

// Relocations returns the progress of every promoted policy: waiting for the
// restart, moving its objects, or done.
func (s *Service) Relocations(ctx context.Context) ([]RelocationView, error) {
	doc, err := Load(ctx, s.q)
	if err != nil {
		return nil, err
	}
	state, err := loadRelocation(ctx, s.q)
	if err != nil {
		return nil, err
	}
	stats, err := s.q.StorageObjectStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage object stats: %w", err)
	}
	names := slices.Collect(maps.Keys(state))
	for name, ov := range doc.Policies {
		if len(ov.Draining) > 0 && state[name] == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	out := []RelocationView{}
	for _, name := range names {
		ov, e := doc.Policies[name], state[name]
		v := RelocationView{Policy: name}
		switch {
		case len(ov.Draining) > 0:
			v.From, v.To, v.Keep, v.State = slices.Clone(ov.Draining), ov.Primary, ov.KeepDraining, RelocationPendingRestart
			if run := s.opt.Running.Policy[name]; run.Primary == ov.Primary && len(run.Draining) > 0 {
				v.State = RelocationRunning
			}
		case e != nil && e.FinishedAt != nil:
			v.From, v.To, v.Keep, v.State = slices.Clone(e.From), e.To, e.Keep, RelocationDone
		default:
			continue
		}
		if e != nil {
			v.Moved, v.MovedBytes, v.Failed, v.LastError, v.StartedAt = e.Moved, e.MovedBytes, e.Failed, e.LastError, e.StartedAt
			if e.LastRunAt != nil {
				v.LastRunAt = *e.LastRunAt
			}
			if e.FinishedAt != nil {
				v.FinishedAt = *e.FinishedAt
			}
		}
		if v.State != RelocationDone {
			for _, from := range v.From {
				left, err := s.q.StorageObjectsLeftOnTarget(ctx, dbgen.StorageObjectsLeftOnTargetParams{Policy: name, Target: from})
				if err != nil {
					return nil, fmt.Errorf("count %s objects on %s: %w", name, from, err)
				}
				v.ObjectsLeft += left.Objects
				v.BytesLeft += left.Bytes
			}
		}
		for _, st := range stats {
			if st.Policy == name {
				v.ObjectsTotal, v.BytesTotal = st.Objects, st.Bytes
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// errNoChange aborts a mutation that has nothing to do.
var errNoChange = errors.New("storage configuration: nothing to change")

// recordRelocationRun adds the outcome of one pass of the relocation job to
// the stored progress.
func (s *Service) recordRelocationRun(ctx context.Context, r tier.Relocation, moved, movedBytes, failed int64, cause error) error {
	tx, err := s.opt.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := s.q.WithTx(tx)
	if err := q.LockStorageOverlay(ctx); err != nil {
		return fmt.Errorf("lock storage configuration: %w", err)
	}
	st, err := loadRelocation(ctx, q)
	if err != nil {
		return err
	}
	e := st[r.Policy]
	if e == nil || e.To != r.To {
		// Promoted from the configuration file, or progress lost: start a
		// record so the admin still sees the move.
		e = &relocationEntry{From: r.From, To: r.To, Keep: len(r.Kept) > 0, StartedAt: time.Now().UTC()}
		st[r.Policy] = e
	}
	now := time.Now().UTC()
	e.LastRunAt = &now
	e.Moved += moved
	e.MovedBytes += movedBytes
	e.Failed = failed
	e.LastError = ""
	if cause != nil {
		e.LastError = shorten(cause.Error(), maxCause)
	}
	if err := saveRelocation(ctx, q, st); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// finishRelocation drops the old primary from of policy from the draining
// list once no object of the policy is recorded there, and marks the
// relocation done when it was the last one. An old primary kept as a replica
// stays in the replicas.
func (s *Service) finishRelocation(ctx context.Context, policy, from string) error {
	_, err := s.mutate(ctx, func(q *dbgen.Queries, doc *Doc) (audit.Event, error) {
		left, err := q.StorageObjectsLeftOnTarget(ctx, dbgen.StorageObjectsLeftOnTargetParams{Policy: policy, Target: from})
		if err != nil {
			return audit.Event{}, fmt.Errorf("count %s objects on %s: %w", policy, from, err)
		}
		ov, ok := doc.Policies[policy]
		if left.Objects > 0 || !ok || !slices.Contains(ov.Draining, from) {
			return audit.Event{}, errNoChange
		}
		ov.Draining = slices.DeleteFunc(ov.Draining, func(d string) bool { return d == from })
		if len(ov.Draining) == 0 {
			ov.Draining, ov.KeepDraining = nil, false
		}
		doc.Policies[policy] = ov
		if len(ov.Draining) == 0 {
			st, err := loadRelocation(ctx, q)
			if err != nil {
				return audit.Event{}, err
			}
			if e := st[policy]; e != nil {
				now := time.Now().UTC()
				e.FinishedAt, e.Failed, e.LastError = &now, 0, ""
				e.Keep = slices.Contains(ov.Replicas, from)
				if err := saveRelocation(ctx, q, st); err != nil {
					return audit.Event{}, err
				}
			}
		}
		return audit.Event{Action: ActionRelocationFinished, TargetType: "storage_policy", TargetID: policy,
			Data: map[string]any{"policy": policy, "from": from, "primary": ov.Primary, "keptAsReplica": slices.Contains(ov.Replicas, from)}}, nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}
