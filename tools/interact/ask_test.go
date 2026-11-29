package interact_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/interact"
)

const dbQuestion = "کدام پایگاه داده؟"

func newAsk(t *testing.T, asker interact.Asker) tool.Tool {
	t.Helper()
	ask, err := interact.NewAsk(asker)
	if err != nil {
		t.Fatalf("NewAsk: %v", err)
	}
	return ask
}

func call(t *testing.T, ask tool.Tool, ctx context.Context, input string) tool.Result {
	t.Helper()
	res, err := ask.Call(ctx, tool.Call{ID: "c1", Name: "ask_user", Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	return res
}

func TestAsk_Answer(t *testing.T) {
	// E13-S01 AC-1
	var got []interact.Question
	ask := newAsk(t, func(_ context.Context, qs []interact.Question) ([]interact.Answer, error) {
		got = qs
		return []interact.Answer{{Question: qs[0].Question, Labels: []string{"B"}}}, nil
	})
	res := call(t, ask, context.Background(),
		`{"questions":[{"question":"`+dbQuestion+`","header":"DB","options":[{"label":"A","description":"first"},{"label":"B","description":"second"}],"multiSelect":false}]}`)
	want := "The user answered:\n1. " + dbQuestion + ": B"
	if res.IsError || res.Text != want {
		t.Fatalf("result = %q (error %v), want %q", res.Text, res.IsError, want)
	}
	if len(got) != 1 || got[0].Question != dbQuestion || len(got[0].Options) != 2 || got[0].Options[1].Label != "B" {
		t.Fatalf("asker saw %+v", got)
	}
	if ask.Spec().Name != "ask_user" {
		t.Fatalf("name = %q, want ask_user", ask.Spec().Name)
	}
}

func TestAsk_AnswerOther(t *testing.T) {
	// E13-S01 AC-1 (CP-SCR10-34 variants)
	ask := newAsk(t, func(_ context.Context, qs []interact.Question) ([]interact.Answer, error) {
		return []interact.Answer{
			{Question: "q1", Labels: []string{"A", "B"}, Other: "and C"},
			{Question: "q2", Other: "my own words"},
		}, nil
	})
	res := call(t, ask, context.Background(), validInput(2, 2))
	want := "The user answered:\n1. q1: A, B; and C\n2. q2: my own words"
	if res.Text != want {
		t.Fatalf("result = %q, want %q", res.Text, want)
	}
}

func validInput(questions, options int) string {
	opt := make([]string, options)
	for i := range opt {
		opt[i] = `{"label":"L` + string(rune('A'+i)) + `","description":"d"}`
	}
	q := make([]string, questions)
	for i := range q {
		q[i] = `{"question":"q","header":"h","options":[` + strings.Join(opt, ",") + `]}`
	}
	return `{"questions":[` + strings.Join(q, ",") + `]}`
}

func TestAsk_SchemaLimits(t *testing.T) {
	// E13-S01 AC-2
	ask := newAsk(t, func(context.Context, []interact.Question) ([]interact.Answer, error) { return nil, nil })
	set, err := tool.NewSet(ask)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		input string
		ok    bool
	}{
		"one question":    {validInput(1, 2), true},
		"four questions":  {validInput(4, 4), true},
		"five questions":  {validInput(5, 2), false},
		"no questions":    {validInput(0, 2), false},
		"one option":      {validInput(1, 1), false},
		"five options":    {validInput(1, 5), false},
		"missing options": {`{"questions":[{"question":"q","header":"h"}]}`, false},
	}
	for name, c := range cases {
		err := set.Validate("ask_user", json.RawMessage(c.input))
		if (err == nil) != c.ok {
			t.Errorf("%s: Validate = %v, want ok=%v", name, err, c.ok)
		}
	}
}

func TestAsk_Error(t *testing.T) {
	// E13-S01 AC-3
	const want = "Error: the user did not answer."
	ask := newAsk(t, func(context.Context, []interact.Question) ([]interact.Answer, error) {
		return nil, errors.New("ui closed")
	})
	res := call(t, ask, context.Background(), validInput(1, 2))
	if !res.IsError || res.Text != want {
		t.Fatalf("result = %q (error %v), want error %q", res.Text, res.IsError, want)
	}
	// Cancellation (EC-CONC-02): the asker returns the context error.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ask = newAsk(t, func(ctx context.Context, _ []interact.Question) ([]interact.Answer, error) {
		return nil, ctx.Err()
	})
	res = call(t, ask, ctx, validInput(1, 2))
	if !res.IsError || res.Text != want {
		t.Fatalf("cancelled result = %q (error %v), want error %q", res.Text, res.IsError, want)
	}
}

func TestNewAsk_NilAsker(t *testing.T) {
	// E13-S01 scope: a nil asker is an error
	if _, err := interact.NewAsk(nil); err == nil {
		t.Fatal("NewAsk(nil) = nil error, want an error")
	}
}
