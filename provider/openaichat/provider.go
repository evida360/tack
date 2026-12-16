package openaichat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/evida360/tack/llm"
)

var _ llm.Provider = (*Provider)(nil)

// maxErrorBody bounds how much of an error body is read.
const maxErrorBody = 1 << 16

// maxDrain bounds how much of a finished stream's remainder is read before the body is closed.
const maxDrain = 1 << 16

// drainTimeout is how long the remainder of a finished stream may take to read.
const drainTimeout = 100 * time.Millisecond

// Stream performs one streaming chat completion at BaseURL + "/chat/completions". Failures are
// *llm.Error values; retries are the caller's business.
func (p *Provider) Stream(ctx context.Context, req llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	caps := p.cfg.Profiles.Lookup(kind, req.Model).Caps
	body, err := p.buildRequest(req, caps)
	if err != nil {
		return llm.Response{}, p.newError(llm.ErrInvalidRequest, 0, err.Error(), false, err)
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return llm.Response{}, p.newError(llm.ErrInvalidRequest, 0, err.Error(), false, err)
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	if p.cfg.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
	for k, v := range p.cfg.Headers {
		hr.Header.Set(k, v)
	}
	resp, err := p.cfg.HTTPClient.Do(hr)
	if err != nil {
		return llm.Response{}, p.transportError(ctx, err, false)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return llm.Response{}, p.statusError(resp, raw)
	}
	out, err := p.readStream(ctx, resp.Body, req.Model, llm.BindingHash(req.System, req.Tools), onEvent)
	if err == nil {
		// The parser stops at [DONE]; reading what is left lets the connection go back to the pool.
		// A timer closes the body, so a server that keeps it open cannot hold the call back.
		timer := time.AfterFunc(drainTimeout, func() { _ = resp.Body.Close() })
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))
		timer.Stop()
	}
	return out, err
}

// readStream parses a 2xx body. A body that starts with "{" is a plain JSON body, which must be
// an error object (EC-NET-05).
func (p *Provider) readStream(ctx context.Context, r io.Reader, model, binding string, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	br := bufio.NewReader(r)
	for {
		b, err := br.Peek(1)
		if err != nil || (b[0] != ' ' && b[0] != '\t' && b[0] != '\r' && b[0] != '\n') {
			if err == nil && b[0] == '{' {
				return llm.Response{}, p.plainBodyError(ctx, br)
			}
			break
		}
		_, _ = br.ReadByte()
	}
	emitted := false
	emit := func(e llm.StreamEvent) {
		emitted = true
		onEvent(e)
	}
	a := newAssembler(p.cfg.Name, model)
	a.binding = binding
	err := parseSSE(br, func(data []byte) error {
		if bytes.Contains(data, []byte(`"error"`)) {
			var c struct {
				Error *wireError `json:"error"`
			}
			if json.Unmarshal(data, &c) == nil && c.Error != nil {
				return p.bodyError(*c.Error, emitted)
			}
		}
		if err := a.add(data, emit); err != nil {
			return p.newError(llm.ErrServer, 0, err.Error(), emitted, err)
		}
		return nil
	})
	if err != nil {
		var le *llm.Error
		if errors.As(err, &le) {
			return llm.Response{}, le
		}
		return llm.Response{}, p.transportError(ctx, err, emitted)
	}
	if a.finish == "" {
		return llm.Response{}, p.newError(llm.ErrNetwork, 0, "stream ended before a finish_reason", emitted, io.ErrUnexpectedEOF)
	}
	return a.response()
}

// plainBodyError maps a 2xx body that is a JSON object instead of a stream.
func (p *Provider) plainBodyError(ctx context.Context, r io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(r, maxErrorBody))
	if err != nil {
		return p.transportError(ctx, err, false)
	}
	var parsed struct {
		Error *wireError `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil && parsed.Error != nil {
		return p.bodyError(*parsed.Error, false)
	}
	return p.newError(llm.ErrServer, 0, "unexpected non-stream response body", false, nil)
}

// transportError classifies a failure of the connection or of reading the body.
func (p *Provider) transportError(ctx context.Context, err error, partial bool) *llm.Error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return p.newError(llm.ErrCanceled, 0, "request canceled", partial, ctx.Err())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return p.newError(llm.ErrTimeout, 0, "deadline exceeded", partial, ctx.Err())
	}
	return p.newError(llm.ErrNetwork, 0, fmt.Sprint(err), partial, err)
}
