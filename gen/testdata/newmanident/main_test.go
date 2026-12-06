package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/gucodero/netman"

	"github.com/gucodero/netman/gen/testdata/newmanident/store"
)

// TestNewmanIdent runs the code of the application that uses what the files
// of newman declare, with the files that netman generated.
func TestNewmanIdent(t *testing.T) {
	// newmanStart, newmanContainer and newmanClose, which closes the
	// repository and empties its singleton: the next one is another.
	seeded, err := seed("a", "b")
	if err != nil || !slices.Equal(seeded.List(), []string{"a", "b"}) || !seeded.Closed() {
		t.Fatalf("seed: %v, %v", seeded, err)
	}
	// newmanInstance and newmanModules.
	repo, err := repository()
	if err != nil || repo == seeded || repo.Closed() || len(repo.List()) != 0 {
		t.Fatalf("repository: %v, %v", repo, err)
	}
	repo.Add("c")
	// newmanBeginScope and newmanScope.
	if got, err := names(context.Background(), "scope"); err != nil || !slices.Equal(got, []string{"scope", "c"}) {
		t.Errorf("names: %v, %v", got, err)
	}
	// NewItemsController, and NewItemsRepository from the two packages.
	if got, err := detached("by hand", "d").List(context.Background(), struct{}{}); err != nil || !slices.Equal(got, []string{"by hand", "d"}) {
		t.Errorf("detached: %v, %v", got, err)
	}
	if got := store.With("e").List(); !slices.Equal(got, []string{"e"}) {
		t.Errorf("store.With: %v", got)
	}

	// The server has the same modules, and the Validate of tagman.
	c := newNetmanClient()
	c.Header.Set("User-Agent", "client")
	if got, err := c.ItemsControllerAdd(AddIn{Body: AddBody{Name: "f"}}); err != nil || !slices.Equal(got, []string{"c", "f"}) {
		t.Errorf("add: %v, %v", got, err)
	}
	if got, err := c.ItemsControllerList(struct{}{}); err != nil || !slices.Equal(got, []string{"client", "c", "f"}) {
		t.Errorf("list: %v, %v", got, err)
	}
	var p *netman.Problem
	if _, err := c.ItemsControllerAdd(AddIn{}); !errors.As(err, &p) || p.Status != 422 {
		t.Errorf("add without a name: %v", err)
	}
}
