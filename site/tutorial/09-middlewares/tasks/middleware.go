package tasks

import "net/http"

// NoStoreMiddleware les dice a los clientes que no guarden en caché las
// respuestas. Es un módulo de newman con Wrap (netman.Wrapper): netman lo
// construye una sola vez, al armar el router, así que tiene que ser
// singleton.
type NoStoreMiddleware struct{}

// Wrap envuelve el handler de la ruta.
func (m *NoStoreMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// AllowAnyOrigin deja que cualquier sitio lea la respuesta desde el
// navegador (CORS). Es un middleware que es una función
// (netman.Middleware): así sirve cualquier middleware estándar de Go.
func AllowAnyOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}
