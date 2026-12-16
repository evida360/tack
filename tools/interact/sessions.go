package interact

import "container/list"

// maxSessions bounds the sessions whose plan mode or task list is remembered; beyond it the least
// recently used session is forgotten, so a long-lived host does not grow without end.
const maxSessions = 1000

// lruMap is a map from session key to value that holds at most max entries. It is not safe for
// concurrent use: its owner holds a lock.
type lruMap[V any] struct {
	max   int
	items map[string]*list.Element // key → element of order, whose Value is *lruEntry[V]
	order *list.List               // front is the most recently used
}

type lruEntry[V any] struct {
	key string
	val V
}

func newLRU[V any](max int) *lruMap[V] {
	return &lruMap[V]{max: max, items: map[string]*list.Element{}, order: list.New()}
}

// get returns the value of key and marks it recently used.
func (m *lruMap[V]) get(key string) (V, bool) {
	el, ok := m.items[key]
	if !ok {
		var zero V
		return zero, false
	}
	m.order.MoveToFront(el)
	return el.Value.(*lruEntry[V]).val, true
}

// put stores val under key, evicting the least recently used entries beyond max.
func (m *lruMap[V]) put(key string, val V) {
	if el, ok := m.items[key]; ok {
		el.Value.(*lruEntry[V]).val = val
		m.order.MoveToFront(el)
		return
	}
	m.items[key] = m.order.PushFront(&lruEntry[V]{key: key, val: val})
	for m.order.Len() > m.max {
		oldest := m.order.Back()
		delete(m.items, oldest.Value.(*lruEntry[V]).key)
		m.order.Remove(oldest)
	}
}

// remove deletes key.
func (m *lruMap[V]) remove(key string) {
	if el, ok := m.items[key]; ok {
		m.order.Remove(el)
		delete(m.items, key)
	}
}
