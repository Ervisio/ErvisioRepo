package jobs

import (
	"context"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// Queues. Each has workers of its own, so that storage work, which can last
// hours and pile up by the thousand, never holds back the start of a
// workflow or a webhook.
const (
	// QueueEvents holds the short jobs somebody is waiting for: event
	// delivery and the Actions reports, schedules and sweeps.
	QueueEvents = "events"
	// QueueBulk holds the copies, compactions, collections and imports.
	QueueBulk = "bulk"
)

var queues = map[string]river.QueueConfig{
	QueueEvents:        {MaxWorkers: 6},
	river.QueueDefault: {MaxWorkers: 8},
	QueueBulk:          {MaxWorkers: 5},
}

// Priorities inside a queue (River: 1 runs first, 4 last).
const (
	first = 1
	usual = 2
	last  = 4
)

type destination struct {
	queue    string
	priority int
}

// routes maps job kinds to their queue; a kind not listed stays in the
// default one, like the journal syncs that make pushed data durable. In the
// bulk queue the imports a user waits for go before the housekeeping.
var routes = map[string]destination{
	"events_drain":     {QueueEvents, first},
	"events_deliver":   {QueueEvents, first},
	"actions_schedule": {QueueEvents, first},
	"actions_sweep":    {QueueEvents, first},
	"actions_report":   {QueueEvents, usual},

	"imports_run":           {QueueBulk, usual},
	"imports_upstream_sync": {QueueBulk, usual},
	"ghsync_import":         {QueueBulk, usual},
	"backup_pg_dump":        {QueueBulk, usual},

	"storage_replicate":         {QueueBulk, 3},
	"storage_relocate":          {QueueBulk, 3},
	"ghsync_import_authors":     {QueueBulk, 3},
	"ghsync_commit_authors":     {QueueBulk, 3},
	"actions_archive":           {QueueBulk, 3},
	"storage_replica_sweep":     {QueueBulk, last},
	"storage_verify":            {QueueBulk, last},
	"storage_evict":             {QueueBulk, last},
	"git_evict":                 {QueueBulk, last},
	"gitjournal_reconcile_size": {QueueBulk, last},
	"gitjournal_compact":        {QueueBulk, last},
	"gitjournal_maintenance":    {QueueBulk, last},
	"gitjournal_gc":             {QueueBulk, last},
	"lfs_gc":                    {QueueBulk, last},
	"repos_purge":               {QueueBulk, last},
	"actions_cache_sweep":       {QueueBulk, last},
	"actions_artifact_sweep":    {QueueBulk, last},
	"actions_log_retention":     {QueueBulk, last},
}

// route puts the jobs being inserted in the queue of their kind. A queue or
// a priority the caller chose is kept.
func route(ctx context.Context, params []*rivertype.JobInsertParams,
	doInner func(context.Context) ([]*rivertype.JobInsertResult, error)) ([]*rivertype.JobInsertResult, error) {
	for _, p := range params {
		if to, ok := routes[p.Kind]; ok && p.Queue == river.QueueDefault {
			p.Queue = to.queue
			if p.Priority == river.PriorityDefault {
				p.Priority = to.priority
			}
		}
	}
	return doInner(ctx)
}
