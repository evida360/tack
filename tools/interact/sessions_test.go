package interact_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/interact"
)

func TestTasks_OnChangeGetsTheSessionKey(t *testing.T) {
	// M2-F-2
	var keys []string
	l := interact.NewTaskList(func(sessionID string, _ []interact.Task) { keys = append(keys, sessionID) })
	for _, c := range []tool.Call{{SessionID: "a"}, {RunID: "r7"}} {
		c.Name, c.Input = "tasks", json.RawMessage(`{"tasks":[]}`)
		if _, err := l.Tool().Call(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) != 2 || keys[0] != "a" || keys[1] != "r7" {
		t.Fatalf("onChange keys = %v, want [a r7]", keys)
	}
}

func TestTasks_ForgetAndEviction(t *testing.T) {
	// M2-F-2: Forget frees a session, and the least recently used one goes beyond 1,000 sessions
	l := interact.NewTaskList(nil)
	set := func(id string) {
		t.Helper()
		c := tool.Call{SessionID: id, Name: "tasks", Input: json.RawMessage(`{"tasks":[{"id":"1","title":"t","status":"pending"}]}`)}
		if _, err := l.Tool().Call(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	set("keep")
	l.Forget("keep")
	if got := l.Tasks("keep"); len(got) != 0 {
		t.Fatalf("Tasks after Forget = %v, want none", got)
	}
	l.Forget("never-seen") // no effect, no panic
	set("first")
	for i := 0; i < 999; i++ {
		set("s" + strconv.Itoa(i))
	}
	if len(l.Tasks("first")) != 1 { // 1,000 sessions: all are still there, and first is now the most recently used
		t.Fatal("Tasks(first) is empty at 1,000 sessions")
	}
	set("one-more") // the 1,001st: the least recently used, s0, goes
	if len(l.Tasks("s0")) != 0 || len(l.Tasks("first")) != 1 || len(l.Tasks("one-more")) != 1 {
		t.Fatalf("after the 1,001st session: s0 %d, first %d, one-more %d; want 0, 1, 1",
			len(l.Tasks("s0")), len(l.Tasks("first")), len(l.Tasks("one-more")))
	}
}

func TestPlan_ForgetAndEviction(t *testing.T) {
	// M2-F-2: a session that ends in plan mode is freed by Forget, and the oldest goes beyond 1,000
	p := interact.NewPlanMode(nil)
	p.Enter("a")
	p.Forget("a")
	if p.Active("a") {
		t.Fatal("Active after Forget = true")
	}
	p.Forget("never-seen")
	for i := 0; i < 1001; i++ {
		p.Enter("s" + strconv.Itoa(i))
	}
	if p.Active("s0") || !p.Active("s1") || !p.Active("s1000") {
		t.Fatalf("after 1,001 sessions: s0 %v, s1 %v, s1000 %v; want false, true, true", p.Active("s0"), p.Active("s1"), p.Active("s1000"))
	}
}
