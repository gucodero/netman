// Acceso, en el build, al código de cada paso del tutorial (site/tutorial/<paso>/)
// y a sus grabaciones (src/data/recordings/<paso>.json). Lo usan TutorialCode,
// TutorialDiff, StepFiles y RequestPlayground. Cualquier archivo o paso que
// falte es un error que hace fallar el build.

/**
 * Los archivos de texto de todos los pasos, por ruta: /tutorial/<paso>/<archivo>.
 * El glob no entra en los directorios que empiezan con punto: .github va aparte,
 * con exhaustive (el CI de la app del paso 13).
 */
const sources = {
	...import.meta.glob<string>('/tutorial/**/*.{go,yaml,yml,mod,sum,json,md,txt,sh}', {
		query: '?raw',
		import: 'default',
		eager: true,
	}),
	...import.meta.glob<string>('/tutorial/*/.github/**/*.{yaml,yml}', {
		query: '?raw',
		import: 'default',
		eager: true,
		exhaustive: true,
	}),
};

/** Las grabaciones, por ruta: /src/data/recordings/<paso>.json. */
const recordingFiles = import.meta.glob<Recording>('/src/data/recordings/*.json', {
	import: 'default',
	eager: true,
});

export interface RecordedRequest {
	id: string;
	label: string;
	description?: string;
	method: string;
	path: string;
	headers: Record<string, string>;
	body?: string;
	response: {
		status: number;
		statusText: string;
		headers: Record<string, string>;
		body: string;
	};
}

export interface Recording {
	step: string;
	requests: RecordedRequest[];
}

const byStep = new Map<string, Map<string, string>>();
for (const [key, content] of Object.entries(sources)) {
	const m = key.match(/^\/tutorial\/([^/]+)\/(.+)$/);
	if (!m) continue;
	const [, step, file] = m;
	if (!byStep.has(step)) byStep.set(step, new Map());
	byStep.get(step)!.set(file, content);
}

/** Los pasos con código, en orden (por nombre: 01-…, 02-…). */
export function stepDirs(): string[] {
	return [...byStep.keys()].sort();
}

function requireStep(step: string, component: string): Map<string, string> {
	const files = byStep.get(step);
	if (!files) {
		throw new Error(
			`[${component}] No existe el paso "${step}": falta el directorio site/tutorial/${step}/ ` +
				`(pasos con código: ${stepDirs().join(', ') || 'ninguno'}).`,
		);
	}
	return files;
}

/** Los archivos del paso, ordenados (rutas relativas al directorio del paso). */
export function listFiles(step: string, component = 'StepFiles'): string[] {
	return [...requireStep(step, component).keys()].sort();
}

/** El contenido de un archivo del paso; si no existe, error. */
export function readFile(step: string, file: string, component = 'TutorialCode'): string {
	const files = requireStep(step, component);
	const content = files.get(file);
	if (content === undefined) {
		throw new Error(
			`[${component}] No existe site/tutorial/${step}/${file}. Archivos del paso: ` +
				[...files.keys()].sort().join(', '),
		);
	}
	return content;
}

/** El contenido de un archivo del paso, o undefined si el paso o el archivo no existen. */
export function readFileOptional(step: string | undefined, file: string): string | undefined {
	if (!step) return undefined;
	return byStep.get(step)?.get(file);
}

/** El paso con código anterior a step, o undefined si es el primero. */
export function previousStep(step: string): string | undefined {
	const dirs = stepDirs();
	const i = dirs.indexOf(step);
	if (i > 0) return dirs[i - 1];
	if (i === -1) return dirs.filter((d) => d < step).pop();
	return undefined;
}

/** Si el archivo lo genera netman (o Go) y no se escribe a mano. */
export function isGenerated(file: string): boolean {
	const name = file.split('/').pop() ?? file;
	return /_gen(_test)?\.go$/.test(name) || name === 'openapi.json' || name === 'mcp.json' || name === 'go.sum';
}

/** El lenguaje de expressive-code para un archivo. */
export function langFor(file: string): string {
	const name = file.split('/').pop() ?? file;
	if (name === 'go.mod' || name === 'go.sum') return 'txt';
	const ext = name.split('.').pop() ?? '';
	return (
		{ go: 'go', yaml: 'yaml', yml: 'yaml', json: 'json', md: 'md', sh: 'sh', txt: 'txt' }[ext] ??
		'txt'
	);
}

/** Quita el salto de línea final, para que el bloque no termine en una línea vacía. */
export function trimFinalNewline(s: string): string {
	return s.replace(/\r\n/g, '\n').replace(/\n+$/, '');
}

export type MarkerInput = string | number | RegExp | (string | number | RegExp)[] | undefined;
type Marker = string | RegExp | number | { range: string };

/**
 * Convierte rangos de líneas al formato de expressive-code. Acepta:
 * - "{3-5,9}" o "3-5,9": líneas 3 a 5 y 9;
 * - 7: la línea 7;
 * - un arreglo con números, rangos ("3-5") o texto a marcar ("validate:" o /regex/).
 */
export function toMarkers(input: MarkerInput): Marker[] | undefined {
	if (input === undefined || input === null || input === '') return undefined;
	const items = Array.isArray(input) ? input : [input];
	const out: Marker[] = [];
	for (const item of items) {
		if (typeof item === 'number' || item instanceof RegExp) {
			out.push(item);
			continue;
		}
		const ranges = item.trim().replace(/^\{|\}$/g, '');
		if (/^\s*\d+(\s*-\s*\d+)?(\s*,\s*\d+(\s*-\s*\d+)?)*\s*$/.test(ranges)) {
			for (const r of ranges.split(',')) out.push({ range: r.replace(/\s+/g, '') });
		} else {
			out.push(item);
		}
	}
	return out;
}

/** La grabación de un paso; si no existe, error. */
export function readRecording(step: string): Recording {
	const rec = recordingFiles[`/src/data/recordings/${step}.json`];
	if (!rec) {
		const have = Object.keys(recordingFiles)
			.map((k) => k.replace(/^.*\//, '').replace(/\.json$/, ''))
			.sort();
		throw new Error(
			`[RequestPlayground] No existe la grabación src/data/recordings/${step}.json ` +
				`(grabaciones: ${have.join(', ') || 'ninguna'}). Se crea con npm run record.`,
		);
	}
	if (!Array.isArray(rec.requests)) {
		throw new Error(`[RequestPlayground] src/data/recordings/${step}.json no tiene "requests".`);
	}
	return rec;
}

/** Un enlace al archivo en GitHub. */
export function githubUrl(step: string, file: string): string {
	return `https://github.com/gucodero/netman/blob/main/site/tutorial/${step}/${file}`;
}
