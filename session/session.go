// Package session defines the append-only transcript of a conversation and the Store
// that persists it. Implementations: session/memstore, session/filestore; hosts may add their own.
package session

import (
	"context"
	"errors"
	"time"

	"github.com/evida360/tack/llm"
)

// Kind classifies an Entry.
type Kind string

// Entry kinds.
const (
	// KindSegmentStart opens a segment. It freezes the system prompt and tool names that every
	// request in the segment must send unchanged.
	KindSegmentStart Kind = "segment_start"
	KindMessage      Kind = "message"
	KindRunStart     Kind = "run_start"
	KindRunEnd       Kind = "run_end"
)

// Segment start reasons.
const (
	ReasonNew           = "new"
	ReasonCompaction    = "compaction"
	ReasonSystemChanged = "system_changed"
)

// Entry is one append-only record. Fields not used by its Kind are zero.
type Entry struct {
	Seq     int64     `json:"seq"`     // 1-based, gap-free within a session
	Segment int       `json:"segment"` // 0-based; a new segment starts after compaction
	Kind    Kind      `json:"kind"`
	RunID   string    `json:"runId"`
	Time    time.Time `json:"time"`

	Message  *llm.Message `json:"message,omitempty"`  // KindMessage
	Provider string       `json:"provider,omitempty"` // KindMessage, assistant messages
	Model    string       `json:"model,omitempty"`    // KindMessage, assistant messages
	Usage    *llm.Usage   `json:"usage,omitempty"`    // KindMessage, assistant messages

	System    string   `json:"system,omitempty"`    // KindSegmentStart
	ToolNames []string `json:"toolNames,omitempty"` // KindSegmentStart
	Reason    string   `json:"reason,omitempty"`    // KindSegmentStart: ReasonNew, ReasonCompaction, ReasonSystemChanged
	Summary   string   `json:"summary,omitempty"`   // KindSegmentStart after compaction

	Outcome *RunSummary `json:"outcome,omitempty"` // KindRunEnd
}

// RunSummary is stored at the end of every run.
type RunSummary struct {
	StopReason  string    `json:"stopReason,omitempty"`
	FailureCode string    `json:"failureCode,omitempty"`
	Turns       int       `json:"turns"`
	Usage       llm.Usage `json:"usage"`
}

// Meta describes a session.
type Meta struct {
	ID        string            `json:"id"`
	CreatedAt time.Time         `json:"createdAt"`
	Labels    map[string]string `json:"labels,omitempty"` // host tags such as workspace or user ids
}

// Snapshot is the current segment of a session.
type Snapshot struct {
	Meta    Meta
	Segment int
	Entries []Entry // the current segment only, ordered by Seq
	NextSeq int64   // the Seq the next appended entry must have
}

// Store errors.
var (
	ErrNotFound = errors.New("session: not found")
	ErrExists   = errors.New("session: already exists")
	ErrConflict = errors.New("session: append conflict")
	ErrInvalid  = errors.New("session: invalid entry")
)

// Store persists sessions. Implementations must be safe for concurrent use.
type Store interface {
	// Create stores a new empty session; ErrExists if the id is taken.
	Create(ctx context.Context, meta Meta) error
	// Load returns the session's current segment; ErrNotFound if absent.
	Load(ctx context.Context, id string) (Snapshot, error)
	// Append atomically adds entries whose Seq values run from expectedNextSeq upward.
	// It returns ErrConflict and stores nothing when the session's NextSeq differs.
	Append(ctx context.Context, id string, expectedNextSeq int64, entries []Entry) error
	// Delete removes the session; ErrNotFound if absent.
	Delete(ctx context.Context, id string) error
}

// Messages returns the messages of the snapshot's segment, in order.
func (s Snapshot) Messages() []llm.Message {
	var out []llm.Message
	for _, e := range s.Entries {
		if e.Kind == KindMessage && e.Message != nil {
			out = append(out, *e.Message)
		}
	}
	return out
}

// SegmentStart returns the entry that opened the snapshot's segment.
func (s Snapshot) SegmentStart() (Entry, bool) {
	for _, e := range s.Entries {
		if e.Kind == KindSegmentStart {
			return e, true
		}
	}
	return Entry{}, false
}
