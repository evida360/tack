// Package interact holds the built-in tools through which the agent talks to
// the user: asking multiple-choice questions (E13-S01).
package interact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/evida360/tack/tool"
)

const (
	// CP-SCR10-55.
	askDescription = "Ask the user one to four multiple-choice questions when a decision is theirs to make, and wait for the answers. Each question has two to four options; the user may also answer in their own words."
	// CP-SCR10-54.
	noAnswerText = "Error: the user did not answer."
	// CP-SCR10-34.
	answeredPrefix = "The user answered:"

	askSchema = `{"type":"object","properties":{"questions":{"type":"array","minItems":1,"maxItems":4,"items":{"type":"object","properties":{"question":{"type":"string"},"header":{"type":"string"},"options":{"type":"array","minItems":2,"maxItems":4,"items":{"type":"object","properties":{"label":{"type":"string"},"description":{"type":"string"}},"required":["label","description"],"additionalProperties":false}},"multiSelect":{"type":"boolean"}},"required":["question","header","options"],"additionalProperties":false}}},"required":["questions"],"additionalProperties":false}`
)

// Option is one choice of a Question.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Question is one multiple-choice question.
type Question struct {
	Question    string   `json:"question"`
	Header      string   `json:"header"`
	Options     []Option `json:"options"`
	MultiSelect bool     `json:"multiSelect"`
}

// Answer is the user's reply to one Question: the chosen labels and/or free text.
type Answer struct {
	Question string
	Labels   []string
	Other    string
}

// Asker shows qs to the user and returns the answers in order. It must return
// when ctx ends.
type Asker func(ctx context.Context, qs []Question) ([]Answer, error)

type askInput struct {
	Questions []Question `json:"questions"`
}

// NewAsk returns the ask_user tool. It reports an error when asker is nil.
func NewAsk(asker Asker) (tool.Tool, error) {
	if asker == nil {
		return nil, errors.New("interact: nil asker")
	}
	return tool.New("ask_user", askDescription,
		func(ctx context.Context, in askInput, _ tool.Call) (tool.Result, error) {
			answers, err := asker(ctx, in.Questions)
			if err != nil {
				return tool.ErrorResult(noAnswerText), nil //nolint:nilerr // the loop must see an error result, not a failure (CP-SCR10-54)
			}
			return tool.TextResult(formatAnswers(answers)), nil
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true}),
		tool.WithSchema(json.RawMessage(askSchema)))
}

// formatAnswers renders CP-SCR10-34.
func formatAnswers(answers []Answer) string {
	var b strings.Builder
	b.WriteString(answeredPrefix)
	for i, a := range answers {
		text := strings.Join(a.Labels, ", ")
		if a.Other != "" {
			if text != "" {
				text += "; "
			}
			text += a.Other
		}
		fmt.Fprintf(&b, "\n%d. %s: %s", i+1, a.Question, text)
	}
	return b.String()
}
