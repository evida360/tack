package coding

import (
	"container/list"
	"io/fs"
	"sync"
	"time"

	"github.com/evida360/tack/tool"
)

const (
	defaultMaxSessions = 256
	maxPathsPerSession = 10000
)

// FileStamp identifies a version of a file.
type FileStamp struct {
	ModTime time.Time
	Size    int64
}

// StampOf returns the stamp of fi.
func StampOf(fi fs.FileInfo) FileStamp {
	return FileStamp{ModTime: fi.ModTime(), Size: fi.Size()}
}

// Equal reports whether s and o have the same modification time and size.
func (s FileStamp) Equal(o FileStamp) bool {
	return s.ModTime.Equal(o.ModTime) && s.Size == o.Size
}

// ReadTracker remembers which files each session has read, for read-before-edit and staleness checks.
// Safe for concurrent use. Beyond maxSessions, the least recently used session is evicted;
// each session keeps at most 10,000 paths (the oldest is dropped).
type ReadTracker struct {
	mu          sync.Mutex
	maxSessions int
	sessions    map[string]*list.Element // key → element of lru, whose Value is *trackedSession
	lru         *list.List               // front is the most recently used session
}

type trackedSession struct {
	key   string
	paths map[string]*list.Element // path → element of order, whose Value is *trackedPath
	order *list.List               // front is the oldest path
}

type trackedPath struct {
	path  string
	stamp FileStamp
}

// NewReadTracker returns an empty tracker that keeps at most maxSessions sessions (≤ 0 → 256).
func NewReadTracker(maxSessions int) *ReadTracker {
	if maxSessions <= 0 {
		maxSessions = defaultMaxSessions
	}
	return &ReadTracker{maxSessions: maxSessions, sessions: map[string]*list.Element{}, lru: list.New()}
}

// Record stores the stamp of absPath for the session key.
func (t *ReadTracker) Record(key, absPath string, s FileStamp) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var sess *trackedSession
	if el, ok := t.sessions[key]; ok {
		t.lru.MoveToFront(el)
		sess = el.Value.(*trackedSession)
	} else {
		sess = &trackedSession{key: key, paths: map[string]*list.Element{}, order: list.New()}
		t.sessions[key] = t.lru.PushFront(sess)
		for t.lru.Len() > t.maxSessions {
			oldest := t.lru.Back()
			delete(t.sessions, oldest.Value.(*trackedSession).key)
			t.lru.Remove(oldest)
		}
	}
	if el, ok := sess.paths[absPath]; ok {
		el.Value.(*trackedPath).stamp = s
		return
	}
	sess.paths[absPath] = sess.order.PushBack(&trackedPath{path: absPath, stamp: s})
	if sess.order.Len() > maxPathsPerSession {
		oldest := sess.order.Front()
		delete(sess.paths, oldest.Value.(*trackedPath).path)
		sess.order.Remove(oldest)
	}
}

// Lookup returns the recorded stamp of absPath for the session key. A lookup counts as use of the session.
func (t *ReadTracker) Lookup(key, absPath string) (FileStamp, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	el, ok := t.sessions[key]
	if !ok {
		return FileStamp{}, false
	}
	t.lru.MoveToFront(el)
	pe, ok := el.Value.(*trackedSession).paths[absPath]
	if !ok {
		return FileStamp{}, false
	}
	return pe.Value.(*trackedPath).stamp, true
}

// Forget drops everything recorded for the session key.
func (t *ReadTracker) Forget(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if el, ok := t.sessions[key]; ok {
		t.lru.Remove(el)
		delete(t.sessions, key)
	}
}

// TrackerKey is the session key of a call: SessionID, or RunID when SessionID is empty.
func TrackerKey(c tool.Call) string {
	if c.SessionID != "" {
		return c.SessionID
	}
	return c.RunID
}
