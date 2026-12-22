package buildcache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Operations, for a store that another process reaches (Serve).
const (
	OpBegin  = "begin"
	OpClone  = "clone"
	OpPlace  = "place"
	OpPark   = "park"
	OpFinish = "finish"
	OpEnd    = "end"
	OpApply  = "apply"
	OpProbe  = "probe"
	OpPlain  = "plain"
	OpRoom   = "room"
	OpJobs   = "jobs"
)

// TaskIn names a job, and its workspace for OpPlace and OpPark.
type TaskIn struct {
	Task      string `json:"task"`
	Workspace string `json:"workspace"`
	// CheckedOut: a checkout just ended.
	CheckedOut bool `json:"checked_out"`
	// JobWorkspace is the path the job knows the workspace by, Folders the
	// ones of the repository settings (OpPark).
	JobWorkspace string   `json:"job_workspace"`
	Folders      []string `json:"folders"`
	// Below is the folder of the workspace the checkout is about to clean, "."
	// for all of it (OpPark).
	Below string `json:"below"`
}

// Placed is the answer of OpPlace.
type Placed struct {
	Placed []string `json:"placed"`
	Left   int      `json:"left"`
}

// Room is the answer of OpRoom: what can be copied into the store before the
// disk gets short.
type Room struct {
	Bytes int64 `json:"bytes"`
}

// Do runs an operation; in and the result are the types of the method it
// stands for.
func (s *Store) Do(ctx context.Context, op string, in json.RawMessage) (any, error) {
	decode := func(v any) error {
		if err := json.Unmarshal(in, v); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		return nil
	}
	switch op {
	case OpBegin:
		var a BeginIn
		if err := decode(&a); err != nil {
			return nil, err
		}
		return s.Begin(a)
	case OpFinish:
		var a FinishIn
		if err := decode(&a); err != nil {
			return nil, err
		}
		return s.Finish(ctx, a)
	case OpApply:
		var a ApplyIn
		if err := decode(&a); err != nil {
			return nil, err
		}
		return s.Apply(a)
	}
	var a TaskIn
	if err := decode(&a); err != nil {
		return nil, err
	}
	switch op {
	case OpClone:
		return s.Clone(ctx, a.Task)
	case OpPlace:
		placed, left, err := s.Place(ctx, a.Task, a.Workspace, a.CheckedOut)
		return Placed{Placed: placed, Left: left}, err
	case OpPark:
		return struct{}{}, s.Park(ctx, a)
	case OpEnd:
		return struct{}{}, s.End(a.Task)
	case OpProbe:
		return s.Probe(a.Task)
	case OpJobs:
		return s.Jobs(), nil
	case OpRoom:
		return Room{Bytes: s.room()}, nil
	case OpPlain:
		return struct{}{}, s.Plain(a.Task)
	}
	return nil, fmt.Errorf("unknown operation %q", op)
}

// Call runs an operation of a local store with typed values.
func Call(ctx context.Context, s *Store, op string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	res, err := s.Do(ctx, op, raw)
	if err != nil {
		return err
	}
	return Decode(res, out)
}

// Decode copies a result into out.
func Decode(res, out any) error {
	if out == nil {
		return nil
	}
	raw, ok := res.(json.RawMessage)
	if !ok {
		var err error
		if raw, err = json.Marshal(res); err != nil {
			return fmt.Errorf("encode result: %w", err)
		}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode result: %w", err)
	}
	return nil
}

// Reply is what Serve writes: a result or an error.
type Reply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Serve runs one operation on the store in root, with its input read from in
// and a Reply written to out: the runner uses it through a container that
// sees the folders of Docker.
func Serve(ctx context.Context, root, op string, in io.Reader, out io.Writer) error {
	var rep Reply
	res, err := func() (any, error) {
		data, err := io.ReadAll(in)
		if err != nil {
			return nil, fmt.Errorf("read input: %w", err)
		}
		s, err := Open(root)
		if err != nil {
			return nil, err
		}
		return s.Do(ctx, op, data)
	}()
	if err == nil {
		rep.Result, err = json.Marshal(res)
	}
	if err != nil {
		rep.Error = err.Error()
	}
	return json.NewEncoder(out).Encode(rep)
}

// AsError is the error of a reply.
func (r Reply) AsError() error {
	if r.Error == "" {
		return nil
	}
	return errors.New(r.Error)
}
