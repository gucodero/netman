// Los pasos del tutorial, en orden. Es la única lista: la leen astro.config.mjs
// (para el sidebar) y los componentes (StepProgress, NextStep, TutorialDiff).
// El slug es el nombre de la página en src/content/docs/tutorial/ y del
// directorio con el código del paso en site/tutorial/.

/** @typedef {{ slug: string, title: string, short: string, summary: string }} TutorialStep */

/** @type {TutorialStep[]} */
export const tutorialSteps = [
	{
		slug: '01-instalacion',
		title: 'Instalación y primer proyecto',
		short: 'Instalación',
		summary: 'netman init, la estructura que genera, go generate y netman dev.',
	},
	{
		slug: '02-controller',
		title: 'Tu primer controller',
		short: 'Controller',
		summary: 'Un TasksController con //netman:get y las tareas en memoria.',
	},
	{
		slug: '03-parametros',
		title: 'Parámetros de la petición',
		short: 'Parámetros',
		summary: 'path, query, header y cookie en el struct In.',
	},
	{
		slug: '04-cuerpo',
		title: 'Cuerpo JSON y status',
		short: 'Cuerpo y status',
		summary: 'POST, PATCH y DELETE con Body, //netman:status y JSON estricto.',
	},
	{
		slug: '05-validacion',
		title: 'Validación con tagman',
		short: 'Validación',
		summary: 'Tags validate y el 422 con un error por campo.',
	},
	{
		slug: '06-errores',
		title: 'Errores con RFC 9457',
		short: 'Errores',
		summary: 'netman.NotFound y compañía, *netman.Problem y WithCause.',
	},
	{
		slug: '07-servicios',
		title: 'Capas, repositorios y casos de uso',
		short: 'Capas',
		summary: 'Casos de uso y repositorios conectados por newman.',
	},
	{
		slug: '08-guards',
		title: 'Guards',
		short: 'Guards',
		summary: 'Un AuthGuard con Allow(ctx, r) y //netman:use.',
	},
	{
		slug: '09-middlewares',
		title: 'Middlewares',
		short: 'Middlewares',
		summary: 'Módulos con Wrap, funciones netman.Middleware y su orden.',
	},
	{
		slug: '10-configuracion',
		title: 'Configuración: NetmanConfig y prefijos',
		short: 'Configuración',
		summary: '//netman:prefix, NetmanConfig y middlewares globales.',
	},
	{
		slug: '11-pruebas',
		title: 'Pruebas con netmanClient',
		short: 'Pruebas',
		summary: 'El cliente generado, *netman.Problem y newmanReplace.',
	},
	{
		slug: '12-openapi',
		title: 'OpenAPI',
		short: 'OpenAPI',
		summary: 'openapi.json desde tus tipos, comentarios y reglas.',
	},
	{
		slug: '13-produccion',
		title: 'A producción',
		short: 'Producción',
		summary: 'go build, PORT, -check en CI y cómo actualizar netman.',
	},
	{
		slug: '14-mcp-propio',
		title: 'MCP propio',
		short: 'MCP propio',
		summary: 'Genera dos binarios y llama a una herramienta con la API apagada.',
	},
];

/** Número del paso (1..14) a partir del slug. */
export function stepNumber(slug) {
	return tutorialSteps.findIndex((s) => s.slug === slug) + 1;
}
