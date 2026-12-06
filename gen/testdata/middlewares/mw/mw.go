package mw

import (
	"net/http"

	"github.com/gucodero/netman"
)

func Exported(next http.Handler) http.Handler { return next }

var Var netman.Middleware = Exported

func unexported(next http.Handler) http.Handler { return next }
