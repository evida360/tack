package interact

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/evida360/tack/tool"
)

const (
	// CP-SCR10-62.
	tasksDescription = "Replace the whole task list. Use it to plan and track multi-step work: keep at most one task in_progress, and mark each task done as soon as it is finished."
	// CP-SCR10-56.
	oneInProgressText = "Error: only one task can be in progress."

	statusInProgress = "in_progress"
	statusDone       = "done"

	tasksSchema = `{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"title":{"type":"string"},"status":{"type":"string","enum":["pending","in_progress","done"]}},"required":["id","title","status"],"additionalProperties":false}}},"required":["tasks"],"additionalProperties":false}`
)

// Task is one entry of the task list. Status is "pending", "in_progress" or "done".
type Task struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// TaskList holds task lists and offers them as the tasks tool. There is one list per session, under
// tool.Call.SessionID or, when that is empty, RunID; the lists live in memory only and are not
// persisted, so a resumed session starts with an empty one. It remembers at most 1,000 sessions (the
// least recently used is forgotten), and Forget frees one. It is safe for concurrent use.
type TaskList struct {
	onChange func(sessionID string, tasks []Task)
	mu       sync.Mutex
	tasks    *lruMap[[]Task] // by sessionKey
}

// NewTaskList returns an empty list. onChange, when not nil, receives the session key (SessionID, or
// RunID when there is none) and a copy of that session's list after every accepted update.
func NewTaskList(onChange func(sessionID string, tasks []Task)) *TaskList {
	return &TaskList{onChange: onChange, tasks: newLRU[[]Task](maxSessions)}
}

// Forget drops the list of the session (or run ID), for a host whose session has ended.
func (l *TaskList) Forget(sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tasks.remove(sessionID)
}

// Tasks returns a copy of the list of the session (or run ID).
func (l *TaskList) Tasks(sessionID string) []Task {
	l.mu.Lock()
	defer l.mu.Unlock()
	tasks, _ := l.tasks.get(sessionID)
	return slices.Clone(tasks)
}

// Tool returns the tasks tool.
func (l *TaskList) Tool() tool.Tool {
	return tasksTool{l: l, spec: tool.Spec{
		Name:        "tasks",
		Description: tasksDescription,
		InputSchema: json.RawMessage(tasksSchema),
		Annotations: tool.Annotations{ReadOnly: true},
	}}
}

type tasksTool struct {
	l    *TaskList
	spec tool.Spec
}

func (t tasksTool) Spec() tool.Spec { return t.spec }

func (t tasksTool) Call(_ context.Context, call tool.Call) (tool.Result, error) {
	var in struct {
		Tasks []Task `json:"tasks"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return tool.Result{}, fmt.Errorf("tool tasks: decode input: %w", err)
	}
	inProgress, done := 0, 0
	for _, task := range in.Tasks {
		switch task.Status {
		case statusInProgress:
			inProgress++
		case statusDone:
			done++
		}
	}
	if inProgress > 1 {
		return tool.ErrorResult(oneInProgressText), nil
	}
	t.l.mu.Lock()
	key := sessionKey(call)
	t.l.tasks.put(key, slices.Clone(in.Tasks))
	snapshot := slices.Clone(in.Tasks)
	t.l.mu.Unlock()
	if t.l.onChange != nil {
		t.l.onChange(key, snapshot)
	}
	return tool.TextResult(fmt.Sprintf("Task list updated: %d tasks, %d done.", len(in.Tasks), done)), nil // CP-SCR10-37
}
