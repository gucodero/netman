// Package store has a struct module that the code of the application
// builds by hand too, with the constructor that newman generates.
package store

import "sync"

// ItemsRepository is a singleton of newman, by the rule *Repository.
type ItemsRepository struct {
	mu     sync.Mutex `newman:"-"`
	items  []string   `newman:"-"`
	closed bool       `newman:"-"`
}

func (r *ItemsRepository) Add(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, name)
}

func (r *ItemsRepository) List() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.items...)
}

// Close is called by newmanClose.
func (r *ItemsRepository) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return nil
}

func (r *ItemsRepository) Closed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}

// With returns a repository outside the container, with items: the
// constructor of newman_structs_gen.go, from its own package.
func With(items ...string) *ItemsRepository {
	r := NewItemsRepository()
	for _, name := range items {
		r.Add(name)
	}
	return r
}
