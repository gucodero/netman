package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/gucodero/netman"
)

// Settings es la configuración de la app, del entorno.
type Settings struct {
	MaxBodyBytes int64 // TAREAS_MAX_BODY_BYTES; 1 KiB si no está
	LogJSON      bool  // TAREAS_LOG=json: los logs en JSON, uno por línea
}

// NewSettingsSingleton lee la configuración. El sufijo Singleton la hace un
// módulo de newman que se crea una sola vez; si devuelve un error, la app no
// arranca.
func NewSettingsSingleton() (*Settings, error) {
	s := &Settings{MaxBodyBytes: 1 << 10}
	if v := os.Getenv("TAREAS_MAX_BODY_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("TAREAS_MAX_BODY_BYTES: %w", err)
		}
		s.MaxBodyBytes = n
	}
	switch v := os.Getenv("TAREAS_LOG"); v {
	case "", "text":
	case "json":
		s.LogJSON = true
	default:
		return nil, fmt.Errorf("TAREAS_LOG: %q is not text or json", v)
	}
	return s, nil
}

// NetmanConfig configura el servidor. Sus parámetros son módulos de newman,
// singletons, y netman.Run() la llama una vez, antes de la primera petición. Lo que
// no pone queda con el valor por defecto de netman.Config: el puerto sale de
// $PORT, o es :8080.
func NetmanConfig(s *Settings) netman.Config {
	cfg := netman.Config{
		MaxBodyBytes: s.MaxBodyBytes,
		Middlewares:  []netman.Middleware{securityHeaders},
	}
	if s.LogJSON {
		cfg.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	return cfg
}

// securityHeaders va en todas las rutas, por fuera de los middlewares de
// cada controller y de cada ruta.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
