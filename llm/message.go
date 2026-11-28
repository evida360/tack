// Package llm defines the provider-neutral vocabulary of a model call:
// messages, content blocks, requests, stream events, responses, usage,
// capabilities and errors. It imports only the standard library.
package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Role identifies the author of a Message.
type Role string

// Roles.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// RoleSystem marks an operator instruction appended mid-conversation.
	// The session-level system prompt is Request.System and never a Message.
	RoleSystem Role = "system"
)

// BlockKind tells which payload field of a Block is set.
type BlockKind string

// Block kinds.
const (
	KindText         BlockKind = "text"
	KindImage        BlockKind = "image"
	KindToolUse      BlockKind = "tool_use"
	KindToolResult   BlockKind = "tool_result"
	KindReasoning    BlockKind = "reasoning"
	KindProviderData BlockKind = "provider_data"
)

// Block is one part of a Message. Exactly the payload field that matches Kind is set.
type Block struct {
	Kind         BlockKind     `json:"kind"`
	Text         string        `json:"text,omitempty"`
	Image        *Image        `json:"image,omitempty"`
	ToolUse      *ToolUse      `json:"toolUse,omitempty"`
	ToolResult   *ToolResult   `json:"toolResult,omitempty"`
	Reasoning    *Reasoning    `json:"reasoning,omitempty"`
	ProviderData *ProviderData `json:"providerData,omitempty"`
	// CacheBreakpoint asks a provider with explicit prompt caching to end a cached prefix after this block.
	CacheBreakpoint bool `json:"cacheBreakpoint,omitempty"`
}

// Image is image input. Data holds the raw bytes; URL is used only when Data is empty.
type Image struct {
	MediaType string `json:"mediaType"`
	Data      []byte `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

// ToolUse is the model asking to call a tool.
type ToolUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult answers exactly one ToolUse. Content holds text and image blocks only.
type ToolResult struct {
	ToolUseID string  `json:"toolUseId"`
	Content   []Block `json:"content"`
	IsError   bool    `json:"isError,omitempty"`
}

// Reasoning is model reasoning bound to the provider and model that produced it.
// A provider replays Opaque byte-for-byte to the same provider and model and drops it otherwise.
type Reasoning struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Binding is BindingHash(system, tools) of the request that produced this block.
	Binding string          `json:"binding"`
	Text    string          `json:"text,omitempty"`
	Opaque  json.RawMessage `json:"opaque,omitempty"`
}

// ProviderData is a provider-specific block, for example a server-side web search result.
// It is replayed verbatim to the provider and model that produced it and dropped for any other.
type ProviderData struct {
	Provider string          `json:"provider"`
	Model    string          `json:"model"`
	Binding  string          `json:"binding"`
	Type     string          `json:"type"`
	Raw      json.RawMessage `json:"raw"`
}

// Message is one turn of a conversation.
type Message struct {
	Role   Role    `json:"role"`
	Blocks []Block `json:"blocks"`
}

// ErrInvalidBlock reports a Block whose payload does not match its Kind.
var ErrInvalidBlock = errors.New("llm: invalid block")

// TextBlock returns a text block.
func TextBlock(text string) Block { return Block{Kind: KindText, Text: text} }

// UserMessage returns a user message holding blocks.
func UserMessage(blocks ...Block) Message { return Message{Role: RoleUser, Blocks: blocks} }

// AssistantMessage returns an assistant message holding blocks.
func AssistantMessage(blocks ...Block) Message { return Message{Role: RoleAssistant, Blocks: blocks} }

// SystemMessage returns a mid-conversation operator instruction.
func SystemMessage(text string) Message {
	return Message{Role: RoleSystem, Blocks: []Block{TextBlock(text)}}
}

// Text returns the concatenation of the message's text blocks, in order, without separators.
func (m Message) Text() string {
	var sb strings.Builder
	for _, b := range m.Blocks {
		if b.Kind == KindText {
			sb.WriteString(b.Text)
		}
	}
	return sb.String()
}

// ToolUses returns the message's tool-use blocks in order.
func (m Message) ToolUses() []ToolUse {
	var out []ToolUse
	for _, b := range m.Blocks {
		if b.Kind == KindToolUse && b.ToolUse != nil {
			out = append(out, *b.ToolUse)
		}
	}
	return out
}

// Validate reports ErrInvalidBlock when the block's payload does not match its Kind.
func (b Block) Validate() error {
	set := 0
	for _, p := range []bool{b.Image != nil, b.ToolUse != nil, b.ToolResult != nil, b.Reasoning != nil, b.ProviderData != nil} {
		if p {
			set++
		}
	}
	ok := false
	switch b.Kind {
	case KindText:
		ok = set == 0
	case KindImage:
		ok = set == 1 && b.Image != nil
	case KindToolUse:
		ok = set == 1 && b.ToolUse != nil
	case KindToolResult:
		ok = set == 1 && b.ToolResult != nil
	case KindReasoning:
		ok = set == 1 && b.Reasoning != nil
	case KindProviderData:
		ok = set == 1 && b.ProviderData != nil
	}
	if !ok {
		return fmt.Errorf("%w: kind %q", ErrInvalidBlock, b.Kind)
	}
	return nil
}

// Validate checks the role and every block.
func (m Message) Validate() error {
	switch m.Role {
	case RoleUser, RoleAssistant, RoleSystem:
	default:
		return fmt.Errorf("llm: invalid role %q", m.Role)
	}
	for i, b := range m.Blocks {
		if err := b.Validate(); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
	}
	return nil
}

// BindingHash identifies the prefix that reasoning is bound to: the system prompt and the tool
// definitions, with tools sorted by name. It returns 32 lowercase hex characters.
func BindingHash(system string, tools []ToolSpec) string {
	sorted := append([]ToolSpec(nil), tools...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	h := sha256.New()
	h.Write([]byte(system))
	h.Write([]byte{0})
	for _, t := range sorted {
		h.Write([]byte(t.Name))
		h.Write([]byte{0})
		h.Write([]byte(t.Description))
		h.Write([]byte{0})
		h.Write(t.InputSchema)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// ReplayFilter returns copies of msgs keeping a Reasoning or ProviderData block only when its
// Provider, Model and Binding equal the given values. Other blocks are kept unchanged.
// Use it to build a request; never store its result in place of the original history.
func ReplayFilter(msgs []Message, provider, model, binding string) []Message {
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		keep := make([]Block, 0, len(m.Blocks))
		for _, b := range m.Blocks {
			switch {
			case b.Kind == KindReasoning && b.Reasoning != nil &&
				(b.Reasoning.Provider != provider || b.Reasoning.Model != model || b.Reasoning.Binding != binding):
				continue
			case b.Kind == KindProviderData && b.ProviderData != nil &&
				(b.ProviderData.Provider != provider || b.ProviderData.Model != model || b.ProviderData.Binding != binding):
				continue
			}
			keep = append(keep, b)
		}
		out[i] = Message{Role: m.Role, Blocks: keep}
	}
	return out
}

// StripReasoning returns copies of msgs without any Reasoning or ProviderData blocks.
func StripReasoning(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		keep := make([]Block, 0, len(m.Blocks))
		for _, b := range m.Blocks {
			if b.Kind != KindReasoning && b.Kind != KindProviderData {
				keep = append(keep, b)
			}
		}
		out[i] = Message{Role: m.Role, Blocks: keep}
	}
	return out
}
