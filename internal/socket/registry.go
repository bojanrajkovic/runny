package socket

import "sync"

// fanoutRegistry is a mutex-guarded, opaque-int-keyed set of values: register
// adds a value and returns a func that removes it. forEach calls fn for each
// value while it holds the lock. The server registers one notify channel for each
// open WatchStatus call.
type fanoutRegistry[V any] struct {
	mu     sync.Mutex
	nextID int
	items  map[int]V
}

func newFanoutRegistry[V any]() *fanoutRegistry[V] {
	return &fanoutRegistry[V]{items: map[int]V{}}
}

func (r *fanoutRegistry[V]) register(v V) (deregister func()) {
	r.mu.Lock()
	id := r.nextID
	r.nextID++
	r.items[id] = v
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.items, id)
		r.mu.Unlock()
	}
}

func (r *fanoutRegistry[V]) forEach(fn func(V)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.items {
		fn(v)
	}
}
