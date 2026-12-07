package diag

import (
	"fmt"
	"strings"
)

// Code identifies a kind of diagnostic. A code never changes its meaning and
// is never reused.
type Code string

// The codes, by stage: NT0xx the program, NT1xx routes and handlers, NT2xx
// request structs, and NT205 whatever the generated code cannot name (a
// handler, a type, a field or a middleware that is not exported), NT3xx
// guards and middlewares, NT4xx layers, NT5xx MCP, NT9xx bugs in netman. Diagnostics of tagman
// (TMxxx) and newman (NMxxx) keep their codes.
const (
	CompileError     Code = "NT001"
	NoPackages       Code = "NT002"
	NoScope          Code = "NT003"
	HasApplication   Code = "NT004"
	Reserved         Code = "NT005"
	NoRoutes         Code = "NT006"
	BadConfig        Code = "NT007"
	NotAnalyzed      Code = "NT008"
	ForeignSpec      Code = "NT009"
	AppScope         Code = "NT010"
	ServeCalled      Code = "NT011"
	NoOutput         Code = "NT012"
	ScopeElsewhere   Code = "NT013"
	OwnRegister      Code = "NT014"
	BadDirective     Code = "NT101"
	BadRoute         Code = "NT102"
	RouteConflict    Code = "NT103"
	BadHandler       Code = "NT104"
	NotModule        Code = "NT105"
	BadStatus        Code = "NT106"
	SameOperation    Code = "NT107"
	TagConflict      Code = "NT108"
	BadSource        Code = "NT201"
	PathMismatch     Code = "NT202"
	BadParamType     Code = "NT203"
	BodyNotAllowed   Code = "NT204"
	Unexported       Code = "NT205"
	NoMarshalText    Code = "NT206"
	UncalledText     Code = "NT207"
	UnknownGuard     Code = "NT301"
	NotGuard         Code = "NT302"
	ScopedWrapper    Code = "NT303"
	LayerImport      Code = "NT401"
	DomainTag        Code = "NT402"
	BadMCPDirective  Code = "NT501"
	MCPMountConflict Code = "NT502"
	BadMCPName       Code = "NT503"
	BadMCPBinding    Code = "NT504"
	MCPNoDoc         Code = "NT505"
	BadMCPHook       Code = "NT506"
	ForeignMCP       Code = "NT507"
	Internal         Code = "NT901"
)

// DocURL is the address of the documentation of the codes: the heading of
// their table in the README, which TestREADME requires.
const DocURL = "https://github.com/gucodero/netman/blob/main/README.md#diagnósticos"

// Info documents a code.
type Info struct {
	Code     Code
	Severity Severity
	// Title says what is wrong, in Spanish like the rest of the
	// documentation.
	Title string
}

var registry = []Info{
	{CompileError, Error, "El código no compila"},
	{NoPackages, Error, "Ningún paquete coincide con los patrones"},
	{NoScope, Retired, "El NewmanScope de la aplicación no tiene los parámetros (ctx context.Context, r *http.Request)"},
	{HasApplication, Error, "Una app de netman no declara NewmanApplication: su entrada es netman.Run()"},
	{Reserved, Error, "El paquete de salida declara un identificador reservado para netman"},
	{NoRoutes, Warning, "Ningún método tiene una directiva de ruta"},
	{BadConfig, Error, "NetmanConfig no tiene la forma func NetmanConfig(módulos...) (netman.Config, error)"},
	{NotAnalyzed, Warning, "Un paquete con directivas //netman, que los analizados importan o que está bajo el directorio, quedó fuera de los patrones: sus rutas no se sirven"},
	{ForeignSpec, Error, "Donde va openapi.json hay un archivo que netman no generó"},
	{AppScope, Error, "La aplicación declara NewmanScope, que declara netman: sobra"},
	{ServeCalled, Error, "El código llama a serve(): main llama a netman.Run()"},
	{NoOutput, Error, "No se sabe en qué paquete generar la aplicación: ningún paquete main de los analizados llama a netman.Run, o lo llaman varios"},
	{ScopeElsewhere, Error, "La aplicación declara NewmanScope en un paquete que no es el de main"},
	{OwnRegister, Error, "La aplicación registra su propia aplicación: netman_gen.go la registra"},
	{BadDirective, Error, "Directiva //netman mal escrita o fuera de lugar"},
	{BadRoute, Error, "Ruta inválida"},
	{RouteConflict, Error, "Dos rutas coinciden con las mismas peticiones"},
	{BadHandler, Error, "El handler no tiene la firma func (c *T) M(ctx context.Context, in In) (Out, error)"},
	{NotModule, Error, "El controller no es un módulo de newman"},
	{BadStatus, Error, "Status inválido para la respuesta"},
	{SameOperation, Warning, "Dos rutas son la misma operación en OpenAPI, que no tiene {name...} ni {$}: openapi.json describe solo la última"},
	{TagConflict, Warning, "Dos controllers dan descripciones distintas al mismo tag de OpenAPI"},
	{BadSource, Error, "Campo de In sin origen, con varios o mal escrito"},
	{PathMismatch, Error, "Los parámetros de la ruta no coinciden con los campos path de In"},
	{BadParamType, Error, "Tipo de parámetro que netman no sabe leer"},
	{BodyNotAllowed, Error, "Body en un método que no lleva cuerpo"},
	{Unexported, Error, "El código generado no puede nombrar el tipo o el campo"},
	{NoMarshalText, Warning, "Un parámetro con UnmarshalText no tiene MarshalText: el cliente de pruebas no sabe escribirlo"},
	{UncalledText, Warning, "Un parámetro tiene un UnmarshalText con otra firma: netman no lo llama, y lee el parámetro por su tipo de base"},
	{UnknownGuard, Error, "Nombre desconocido en //netman:use"},
	{NotGuard, Error, "Lo de //netman:use no es un guard ni un middleware"},
	{ScopedWrapper, Error, "Un middleware se construye con el router: no puede ser scoped"},
	{LayerImport, Warning, "Una capa importa un paquete fuera de sus límites"},
	{DomainTag, Warning, "Un modelo de dominio declara un tag de transporte o persistencia"},
	{BadMCPDirective, Error, "Directiva MCP inválida o fuera de lugar"},
	{MCPMountConflict, Error, "El montaje MCP entra en conflicto con una ruta HTTP"},
	{BadMCPName, Error, "Nombre de herramienta MCP inválido o repetido"},
	{BadMCPBinding, Error, "Parámetro sin binding MCP compatible"},
	{MCPNoDoc, Warning, "Una ruta MCP carece de comentario"},
	{BadMCPHook, Error, "La extensión NetmanMCP falta o tiene una firma inválida"},
	{ForeignMCP, Error, "Un destino MCP está ocupado por un archivo ajeno"},
	{Internal, Error, "Error interno de netman"},
}

// Explain returns the documentation of code.
func Explain(code Code) (Info, bool) {
	for _, i := range registry {
		if i.Code == code {
			return i, true
		}
	}
	return Info{}, false
}

// Codes returns every code, in order.
func Codes() []Info { return registry }

func (s Severity) String() string {
	switch s {
	case Warning:
		return "warning"
	case Retired:
		return "retired"
	default:
		return "error"
	}
}

// Table renders the codes as a Markdown table, for the README.
func Table() string {
	var b strings.Builder
	b.WriteString("| Código | Qué pasa |\n|---|---|\n")
	for _, i := range registry {
		fmt.Fprintf(&b, "| %s | %s |\n", i.Code, i.Title)
	}
	return b.String()
}
