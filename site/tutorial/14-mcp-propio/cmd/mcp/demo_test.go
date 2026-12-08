package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gucodero/netman"
)

func TestDemoWithoutAPI(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(newmanStart())
	t.Cleanup(func() { must(newmanClose()) })
	cfg, err := netmanConfig()
	must(err)
	router, err := netmanRouter()
	must(err)
	handler, err := composeNetmanMCP(netman.Handler(cfg, router))
	must(err)

	var spec struct {
		Requests []struct {
			ID, Method, Path, Body string
			Headers                map[string]string
		}
	}
	raw, err := os.ReadFile("../../requests.json")
	must(err)
	must(json.Unmarshal(raw, &spec))
	for _, req := range spec.Requests {
		t.Run(req.ID, func(t *testing.T) {
			r := httptest.NewRequest(req.Method, req.Path, strings.NewReader(req.Body))
			for k, v := range req.Headers {
				r.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			if req.Headers["Authorization"] == "" {
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("without token: HTTP %d", rec.Code)
				}
				return
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("HTTP %d: %s", rec.Code, rec.Body)
			}
			var reply struct {
				Result struct {
					IsError           bool
					StructuredContent struct {
						Data []struct{ Title string }
					}
				}
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, task := range reply.Result.StructuredContent.Data {
				titles = append(titles, task.Title)
			}
			if reply.Result.IsError || !reflect.DeepEqual(titles, []string{"Escribir el primer controller", "Comprar café"}) {
				t.Fatalf("unexpected result: %s", rec.Body)
			}
		})
	}
}
