package openapi

import (
	"encoding/json"
	"go/types"
	"net/http"
	"testing"

	"github.com/gucodero/netman/internal/analysis"
)

func TestMCPOutputSchemas(t *testing.T) {
	pkg := types.NewPackage("example.com/orders", "orders")
	controller := types.NewNamed(types.NewTypeName(0, pkg, "OrdersController", nil), types.NewStruct(nil, nil), nil)
	prog := &analysis.Program{Out: pkg, Routes: []*analysis.Route{
		{Type: controller, Func: "OrdersControllerList", MCPName: "orders_list",
			Method: http.MethodGet, Pattern: "/orders", Status: http.StatusOK, Out: types.NewSlice(types.Typ[types.String])},
		{Type: controller, Func: "OrdersControllerClear", MCPName: "orders_clear",
			Method: http.MethodDelete, Pattern: "/orders", Status: http.StatusNoContent},
	}}
	routes, manifest, err := MCP(prog, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 2 || !IsGenerated(manifest) {
		t.Fatalf("unexpected manifest: %s", manifest)
	}
	want := []string{
		`{"additionalProperties":false,"properties":{"data":{"items":{"type":"string"},"type":"array"}},"required":["data"],"type":"object"}`,
		`{"additionalProperties":false,"properties":{"status":{"const":204,"type":"integer"}},"required":["status"],"type":"object"}`,
	}
	for i, route := range routes {
		tool := route.Tool
		if !json.Valid(tool.InputSchema) || string(tool.OutputSchema) != want[i] {
			t.Errorf("%s schemas = %s, %s", tool.Name, tool.InputSchema, tool.OutputSchema)
		}
		if tool.Annotations["readOnlyHint"] != (i == 0) ||
			tool.Annotations["destructiveHint"] != (i == 1) ||
			tool.Annotations["idempotentHint"] != (i == 1) {
			t.Errorf("%s annotations = %v", tool.Name, tool.Annotations)
		}
	}
}
