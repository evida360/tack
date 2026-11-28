package openaichat

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// maxSSELine is the longest line parseSSE accepts, not counting its line ending.
const maxSSELine = 1 << 20

// parseSSE reads a text/event-stream from r and calls onData with the data of each event.
//
// Comment lines (":"), "event:", "id:", "retry:" and unknown fields are ignored. "data:" lines
// (with or without a space after the colon) accumulate, joined by newlines, and a blank line
// dispatches them; data left at the end of the input is dispatched too. A "[DONE]" event ends the
// stream without a call. Lines end in LF or CRLF. A line longer than 1 MiB is an error, and so is
// any error from onData, which stops parsing.
func parseSSE(r io.Reader, onData func([]byte) error) error {
	br := bufio.NewReader(r)
	var data []byte
	pending := false
	dispatch := func() (done bool, err error) {
		if !pending {
			return false, nil
		}
		payload := data
		data, pending = nil, false
		if string(payload) == "[DONE]" {
			return true, nil
		}
		return false, onData(payload)
	}
	for {
		line, readErr := readLine(br)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		if readErr == nil || len(line) > 0 {
			if len(line) == 0 {
				if done, err := dispatch(); done || err != nil {
					return err
				}
			} else if value, ok := dataValue(line); ok {
				if pending {
					data = append(data, '\n')
				}
				data = append(data, value...)
				pending = true
			}
		}
		if readErr != nil {
			_, err := dispatch()
			return err
		}
	}
}

// readLine returns the next line without its LF or CRLF. It returns io.EOF, possibly with the
// last unterminated line, at the end of the input.
func readLine(br *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxSSELine+2 {
			return nil, fmt.Errorf("sse: line exceeds %d bytes", maxSSELine)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		line = bytes.TrimSuffix(line, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) > maxSSELine {
			return nil, fmt.Errorf("sse: line exceeds %d bytes", maxSSELine)
		}
		return line, err
	}
}

// dataValue returns the value of a "data:" line, without one optional leading space.
func dataValue(line []byte) ([]byte, bool) {
	rest, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return nil, false
	}
	return bytes.TrimPrefix(rest, []byte(" ")), true
}
