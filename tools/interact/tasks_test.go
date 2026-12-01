package interact_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/interact"
)

func callTasks(t *testing.T, l *interact.TaskList, input string) tool.Result {
	t.Helper()
	res, err := l.Tool().Call(context.Background(), tool.Call{ID: "c1", Name: "tasks", Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	return res
}

func TestTasks_PerSession(t *testing.T) {
	// M2-B-3: the list is kept per session (SessionID, falling back to RunID)
	l := interact.NewTaskList(nil)
	set := func(c tool.Call, input string) {
		t.Helper()
		c.Name, c.Input = "tasks", json.RawMessage(input)
		if _, err := l.Tool().Call(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	set(tool.Call{SessionID: "a"}, `{"tasks":[{"id":"1","title":"for a","status":"pending"}]}`)
	set(tool.Call{SessionID: "b"}, `{"tasks":[{"id":"1","title":"for b","status":"done"},{"id":"2","title":"more","status":"pending"}]}`)
	set(tool.Call{RunID: "run-1"}, `{"tasks":[{"id":"9","title":"by run","status":"pending"}]}`)
	if got := l.Tasks("a"); len(got) != 1 || got[0].Title != "for a" {
		t.Errorf("Tasks(a) = %v, want only a's task", got)
	}
	if got := l.Tasks("b"); len(got) != 2 || got[0].Title != "for b" {
		t.Errorf("Tasks(b) = %v, want b's two tasks", got)
	}
	if got := l.Tasks("run-1"); len(got) != 1 || got[0].Title != "by run" {
		t.Errorf("Tasks(run-1) = %v, want the run-keyed task", got)
	}
	if got := l.Tasks("nobody"); len(got) != 0 {
		t.Errorf("Tasks(nobody) = %v, want none", got)
	}
}

func TestTasks_Update(t *testing.T) {
	// E13-S03 AC-1
	var got []interact.Task
	calls := 0
	l := interact.NewTaskList(func(_ string, ts []interact.Task) { got, calls = ts, calls+1 })
	res := callTasks(t, l, `{"tasks":[{"id":"1","title":"design","status":"done"},{"id":"2","title":"build","status":"in_progress"},{"id":"3","title":"ship","status":"pending"}]}`)
	if res.IsError || res.Text != "Task list updated: 3 tasks, 1 done." {
		t.Fatalf("result = %q (error %v)", res.Text, res.IsError)
	}
	want := []interact.Task{
		{ID: "1", Title: "design", Status: "done"},
		{ID: "2", Title: "build", Status: "in_progress"},
		{ID: "3", Title: "ship", Status: "pending"},
	}
	if calls != 1 {
		t.Fatalf("onChange calls = %d, want 1", calls)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("onChange tasks (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(want, l.Tasks("")); diff != "" {
		t.Fatalf("Tasks() (-want +got):\n%s", diff)
	}
	// Tasks returns a copy.
	l.Tasks("")[0].Title = "changed"
	if l.Tasks("")[0].Title != "design" {
		t.Fatal("Tasks() exposes the internal slice")
	}
}

func TestTasks_Schema(t *testing.T) {
	// E13-S03 AC-1: the status enum is enforced by the schema.
	l := interact.NewTaskList(nil)
	set, err := tool.NewSet(l.Tool())
	if err != nil {
		t.Fatal(err)
	}
	ok := `{"tasks":[{"id":"1","title":"a","status":"pending"}]}`
	bad := `{"tasks":[{"id":"1","title":"a","status":"blocked"}]}`
	if err := set.Validate("tasks", json.RawMessage(ok)); err != nil {
		t.Errorf("valid input: %v", err)
	}
	if err := set.Validate("tasks", json.RawMessage(bad)); err == nil {
		t.Error("status blocked accepted, want a schema error")
	}
	if res := callTasks(t, l, `{"tasks":[]}`); res.Text != "Task list updated: 0 tasks, 0 done." {
		t.Errorf("empty list result = %q", res.Text)
	}
}

func TestTasks_OneInProgress(t *testing.T) {
	// E13-S03 AC-2
	calls := 0
	l := interact.NewTaskList(func(string, []interact.Task) { calls++ })
	callTasks(t, l, `{"tasks":[{"id":"1","title":"a","status":"in_progress"}]}`)
	res := callTasks(t, l, `{"tasks":[{"id":"1","title":"a","status":"in_progress"},{"id":"2","title":"b","status":"in_progress"}]}`)
	if !res.IsError || res.Text != "Error: only one task can be in progress." {
		t.Fatalf("result = %q (error %v)", res.Text, res.IsError)
	}
	want := []interact.Task{{ID: "1", Title: "a", Status: "in_progress"}}
	if diff := cmp.Diff(want, l.Tasks("")); diff != "" {
		t.Fatalf("list changed (-want +got):\n%s", diff)
	}
	if calls != 1 {
		t.Fatalf("onChange calls = %d, want 1 (none for the rejected update)", calls)
	}
}
