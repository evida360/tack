package openaichat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/evida360/tack/llm"
)

// cacheEnabled reports whether cache_control markers are sent: OpenRouter with a profile whose
// cache is explicit.
func (p *Provider) cacheEnabled(caps llm.Capabilities) bool {
	return p.cfg.Dialect == DialectOpenRouter && caps.Cache == llm.CacheExplicit
}

// serverTools maps req.ServerTools. Only OpenRouter has them, and only web search is mapped;
// other dialects and kinds are left out.
func (p *Provider) serverTools(req llm.Request) []wireTool {
	if p.cfg.Dialect != DialectOpenRouter {
		return nil
	}
	var out []wireTool
	for _, st := range req.ServerTools {
		if st.Kind != llm.ServerWebSearch {
			continue
		}
		params := st.Options
		if len(params) == 0 {
			params = json.RawMessage(`{}`)
		}
		out = append(out, wireTool{Type: "openrouter:web_search", Parameters: params})
	}
	return out
}

// detailsMerger accumulates streamed reasoning_details items in order of first arrival (A-R01).
// A chunk continues an earlier item only when both its "index" and its "type" match; a chunk with
// no type continues the latest item at its index. Within one item the string fields text and
// summary are concatenated. data is never concatenated: a second data starts a new item. Every
// other field keeps its first value, and an item that was never merged keeps its received bytes.
type detailsMerger struct {
	items    []*detailsItem
	open     map[detailsKey]*detailsItem // the item a later chunk with the same key continues
	lastType map[int]string
}

type detailsKey struct {
	index int
	typ   string
}

type detailsItem struct {
	raw    json.RawMessage // the item as received, written while merged is false
	keys   []string
	values map[string]json.RawMessage
	merged bool
}

func concatenated(key string) bool { return key == "text" || key == "summary" }

// add merges one item (a JSON object).
func (m *detailsMerger) add(raw json.RawMessage) error {
	keys, values, err := orderedObject(raw)
	if err != nil {
		return fmt.Errorf("reasoning_details item: %w", err)
	}
	index := 0
	if v, ok := values["index"]; ok {
		if err := json.Unmarshal(v, &index); err != nil {
			return fmt.Errorf("reasoning_details index: %w", err)
		}
	}
	var typ string
	if v, ok := values["type"]; ok {
		_ = json.Unmarshal(v, &typ) // a non-string type stays as received and matches as ""
	}
	if m.open == nil {
		m.open, m.lastType = map[detailsKey]*detailsItem{}, map[int]string{}
	}
	if typ == "" {
		typ = m.lastType[index]
	}
	m.lastType[index] = typ
	key := detailsKey{index, typ}
	item := m.open[key]
	if _, hasData := values["data"]; item == nil || (hasData && item.values["data"] != nil) {
		item = &detailsItem{raw: append(json.RawMessage(nil), raw...), keys: keys, values: values}
		m.open[key] = item
		m.items = append(m.items, item)
		return nil
	}
	item.merged = true
	for _, k := range keys {
		old, seen := item.values[k]
		switch {
		case !seen:
			item.keys = append(item.keys, k)
			item.values[k] = values[k]
		case concatenated(k):
			var a, b string
			if json.Unmarshal(old, &a) != nil || json.Unmarshal(values[k], &b) != nil {
				continue
			}
			enc, err := encodeString(a + b)
			if err != nil {
				return err
			}
			item.values[k] = enc
		}
	}
	return nil
}

// opaque returns the merged array, or nil when nothing was added.
func (m *detailsMerger) opaque() json.RawMessage {
	if len(m.items) == 0 {
		return nil
	}
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, item := range m.items {
		if i > 0 {
			buf.WriteByte(',')
		}
		if !item.merged {
			buf.Write(item.raw)
			continue
		}
		buf.WriteByte('{')
		for j, k := range item.keys {
			if j > 0 {
				buf.WriteByte(',')
			}
			name, _ := encodeString(k)
			buf.Write(name)
			buf.WriteByte(':')
			buf.Write(item.values[k])
		}
		buf.WriteByte('}')
	}
	buf.WriteByte(']')
	return json.RawMessage(buf.Bytes())
}

// orderedObject decodes a JSON object keeping the order of its keys.
func orderedObject(raw json.RawMessage) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, nil, fmt.Errorf("not a JSON object")
	}
	var keys []string
	values := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, dup := values[key]; !dup {
			keys = append(keys, key)
		}
		values[key] = v
	}
	return keys, values, nil
}

// encodeString writes s as a JSON string without HTML escaping.
func encodeString(s string) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return json.RawMessage(strings.TrimSuffix(buf.String(), "\n")), nil
}

// urlCitation returns the URL of a url_citation annotation.
func urlCitation(raw json.RawMessage) (string, bool) {
	var a struct {
		Type        string `json:"type"`
		URLCitation struct {
			URL string `json:"url"`
		} `json:"url_citation"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Type != "url_citation" {
		return "", false
	}
	return a.URLCitation.URL, true
}
