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

// TaskList holds the agent's task list and offers it as the tasks tool. It is
// safe for concurrent use.
type TaskList struct {
	onChange func([]Task)
	mu       sync.Mutex
	tasks    []Task
}

// NewTaskList returns an empty list. onChange, when not nil, receives a copy of
// the list after every accepted update.
func NewTaskList(onChange func([]Task)) *TaskList {
	return &TaskList{onChange: onChange}
}

// Tasks returns a copy of the current list.
func (l *TaskList) Tasks() []Task {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.tasks)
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
	t.l.tasks = slices.Clone(in.Tasks)
	snapshot := slices.Clone(in.Tasks)
	t.l.mu.Unlock()
	if t.l.onChange != nil {
		t.l.onChange(snapshot)
	}
	return tool.TextResult(fmt.Sprintf("Task list updated: %d tasks, %d done.", len(in.Tasks), done)), nil // CP-SCR10-37
}
