package analysis

import (
	"go/types"
	"testing"
)

func TestMCPToolName(t *testing.T) {
	pkg := types.NewPackage("example.com/orders", "orders")
	for _, tt := range []struct {
		controller, method, id, want string
	}{
		{"OrdersController", "Create", "OrdersControllerCreate", "orders_create"},
		{"HTTPAPIController", "GetURL", "HTTPAPIControllerGetURL", "httpapi_get_url"},
		{"OrdersController", "GetByID", "ShopOrdersControllerGetByID2", "shop_orders_get_by_id2"},
		{"Orders_Controller", "Get_ID", "Orders_ControllerGet_ID", "orders_get_id"},
	} {
		typ := types.NewNamed(types.NewTypeName(0, pkg, tt.controller, nil), types.NewStruct(nil, nil), nil)
		if got := toolName(&Route{Type: typ, Handler: tt.method, Func: tt.id}); got != tt.want {
			t.Errorf("%s: tool name = %q, want %q", tt.id, got, tt.want)
		}
	}
}
