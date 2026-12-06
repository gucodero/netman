package main

import "testing"

// These helpers have the names of packages that netman_gen.go and
// netman_gen_test.go import: the generated files import them with another
// name.
func url(path string) string { return "http://example.com" + path }

func strconv(n int) string { return string(rune('0' + n)) }

var json, bytes, strings = "{}", []byte("b"), []string{"s"}

const httptest = true

type slog struct{}

func TestNames(t *testing.T) {
	want := In{ID: 7, Rest: "a/b", Page: 2}
	got, err := newNetmanClient().ItemsControllerGet(want)
	if err != nil || got != want {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
	if url("/x") != "http://example.com/x" || strconv(3) != "3" || json != "{}" || len(bytes) != 1 || len(strings) != 1 || !httptest || (slog{}) != (slog{}) {
		t.Error("the helpers of the test changed")
	}
}
