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
	MCPReceiver      Code = "NT508"
	MCPSignature     Code = "NT509"
	MCPURI           Code = "NT510"
	MCPMountRequired Code = "NT511"
	MCPDependency    Code = "NT512"
	MCPModule        Code = "NT513"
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
	// Correction gives the next action, in the language of Title.
	Correction string
}

var registry = []Info{
	{CompileError, Error, "El código no compila", "Corrige el error de Go indicado en el archivo y la línea del diagnóstico, y vuelve a comprobar."},
	{NoPackages, Error, "Ningún paquete coincide con los patrones", "Ejecuta el generador desde el módulo y usa un patrón que incluya sus paquetes, como ./..."},
	{NoScope, Retired, "El NewmanScope de la aplicación no tiene los parámetros (ctx context.Context, r *http.Request)", "En la versión actual, elimina el NewmanScope propio y deja que netman lo genere."},
	{HasApplication, Error, "Una app de netman no declara NewmanApplication: su entrada es netman.Run()", "Quita NewmanApplication y llama a netman.Run() desde main."},
	{Reserved, Error, "El paquete de salida declara un identificador reservado para netman", "Renombra o elimina la declaración de la aplicación que usa el identificador reservado."},
	{NoRoutes, Warning, "Ningún método tiene una directiva de ruta", "Agrega una directiva de método HTTP al handler o incluye el paquete que ya contiene las rutas."},
	{BadConfig, Error, "NetmanConfig no tiene la forma func NetmanConfig(módulos...) (netman.Config, error)", "Declara NetmanConfig con los módulos que recibe y los retornos (netman.Config, error)."},
	{NotAnalyzed, Warning, "Un paquete con directivas //netman, que los analizados importan o que está bajo el directorio, quedó fuera de los patrones: sus rutas no se sirven", "Incluye el paquete indicado en los patrones de generación."},
	{ForeignSpec, Error, "Donde va openapi.json hay un archivo que netman no generó", "Mueve el openapi.json de la aplicación antes de regenerar."},
	{AppScope, Error, "La aplicación declara NewmanScope, que declara netman: sobra", "Elimina el NewmanScope declarado por la aplicación y regenera."},
	{ServeCalled, Error, "El código llama a serve(): main llama a netman.Run()", "Sustituye la llamada a serve() por netman.Run()."},
	{NoOutput, Error, "No se sabe en qué paquete generar la aplicación: ningún paquete main de los analizados llama a netman.Run, o lo llaman varios", "Selecciona paquetes con un único main que llame a netman.Run()."},
	{ScopeElsewhere, Error, "La aplicación declara NewmanScope en un paquete que no es el de main", "Elimina el NewmanScope propio y deja que netman lo genere en el paquete de main."},
	{OwnRegister, Error, "La aplicación registra su propia aplicación: netman_gen.go la registra", "Quita el registro manual y deja que netman_gen.go registre la aplicación."},
	{BadDirective, Error, "Directiva //netman mal escrita o fuera de lugar", "Usa la sintaxis y la ubicación de la directiva en la tabla de Directivas del README."},
	{BadRoute, Error, "Ruta inválida", "Corrige el patrón indicado en el diagnóstico y comprueba el prefijo y los parámetros de la ruta."},
	{RouteConflict, Error, "Dos rutas coinciden con las mismas peticiones", "Cambia el método o los patrones para que las rutas no coincidan con las mismas peticiones."},
	{BadHandler, Error, "El handler no tiene la firma func (c *T) M(ctx context.Context, in In) (Out, error)", "Ajusta el receptor, los parámetros y los retornos a la firma de handler que indica el diagnóstico."},
	{NotModule, Error, "El controller no es un módulo de newman", "Agrega o corrige la regla de newman.yaml que reconoce al controller como módulo."},
	{BadStatus, Error, "Status inválido para la respuesta", "Elige un status válido para el tipo de respuesta del handler."},
	{SameOperation, Warning, "Dos rutas son la misma operación en OpenAPI, que no tiene {name...} ni {$}: openapi.json describe solo la última", "Diferencia el método o el patrón de las rutas de manera que sus operaciones OpenAPI también difieran."},
	{TagConflict, Warning, "Dos controllers dan descripciones distintas al mismo tag de OpenAPI", "Unifica la descripción del tag de OpenAPI en los controllers que lo comparten."},
	{BadSource, Error, "Campo de In sin origen, con varios o mal escrito", "Indica exactamente un origen válido por campo de In y corrige el tag en la posición indicada."},
	{PathMismatch, Error, "Los parámetros de la ruta no coinciden con los campos path de In", "Haz coincidir los nombres de los parámetros del patrón con los tags path de In."},
	{BadParamType, Error, "Tipo de parámetro que netman no sabe leer", "Usa uno de los tipos admitidos para ese origen o implementa encoding.TextUnmarshaler cuando corresponda."},
	{BodyNotAllowed, Error, "Body en un método que no lleva cuerpo", "Quita body del tipo de entrada o cambia la ruta a un método que admita cuerpo."},
	{Unexported, Error, "El código generado no puede nombrar el tipo o el campo", "Exporta el tipo, campo o función que el código generado necesita referenciar."},
	{NoMarshalText, Warning, "Un parámetro con UnmarshalText no tiene MarshalText: el cliente de pruebas no sabe escribirlo", "Implementa MarshalText en el tipo para que el cliente de pruebas pueda escribir el parámetro."},
	{UncalledText, Warning, "Un parámetro tiene un UnmarshalText con otra firma: netman no lo llama, y lee el parámetro por su tipo de base", "Implementa UnmarshalText con la firma de encoding.TextUnmarshaler para que netman lo invoque."},
	{UnknownGuard, Error, "Nombre desconocido en //netman:use", "Corrige el nombre en //netman:use y comprueba que apunta a una declaración reconocida."},
	{NotGuard, Error, "Lo de //netman:use no es un guard ni un middleware", "Apunta //netman:use a un guard o middleware con la firma documentada."},
	{ScopedWrapper, Error, "Un middleware se construye con el router: no puede ser scoped", "Haz que el middleware y sus dependencias se puedan construir sin el scope de una petición."},
	{LayerImport, Warning, "Una capa importa un paquete fuera de sus límites", "Mueve la dependencia al dominio o conecta las implementaciones en la capa permitida."},
	{DomainTag, Warning, "Un modelo de dominio declara un tag de transporte o persistencia", "Coloca los tags de transporte o persistencia en un tipo de API o de datos y mapea al dominio."},
	{BadMCPDirective, Error, "Directiva MCP inválida o fuera de lugar", "Ajusta la directiva a la forma admitida en un paquete, controller o handler, según su ubicación."},
	{MCPMountConflict, Error, "El montaje MCP entra en conflicto con una ruta HTTP", "Elige otra ruta de montaje MCP o mueve la ruta HTTP que se superpone."},
	{BadMCPName, Error, "Nombre de herramienta MCP inválido o repetido", "Renombra el controller o el método para que el nombre derivado sea válido y único."},
	{BadMCPBinding, Error, "Parámetro sin binding MCP compatible", "Usa un origen y un tipo compatibles con MCP o quita la selección MCP de esa ruta."},
	{MCPNoDoc, Warning, "Una ruta MCP carece de comentario", "Agrega un comentario Go al handler que describa qué hace la herramienta."},
	{BadMCPHook, Error, "La extensión NetmanMCP falta o tiene una firma inválida", "Declara NetmanMCP en el paquete de salida con la firma que indica el diagnóstico."},
	{ForeignMCP, Error, "Un destino MCP está ocupado por un archivo ajeno", "Mueve el archivo ajeno que ocupa el destino de MCP antes de regenerar."},
	{MCPReceiver, Error, "Receptor MCP inválido", "Declara la operación en un método exportado con receptor puntero de un struct MCP exportado en internal/<feature>/api."},
	{MCPSignature, Error, "Firma o DTO de MCP inválido", "Ajusta la firma y el DTO al contrato de la directiva."},
	{MCPURI, Error, "URI de recurso MCP inválida o solapada", "Usa una URI absoluta o una plantilla de segmentos sin solapamientos."},
	{MCPMountRequired, Error, "Falta un destino MCP válido", "Declara //netman:mcp /mcp y un hook NetmanMCP válido en la API o en un comando propio que llame a netman.RunMCP."},
	{MCPDependency, Error, "Dependencia de una operación MCP no disponible en el proceso", "Sigue la cadena del diagnóstico para configurar el módulo en este proceso o quitar la dependencia de la petición HTTP."},
	{MCPModule, Error, "Falta la regla de Newman para el receptor MCP", "Añade una regla de struct para el receptor en newman.yaml con lifetime: auto."},
	{Internal, Error, "Error interno de netman", "Conserva el diagnóstico y un ejemplo mínimo que reproduzca el fallo para reportarlo al proyecto."},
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
