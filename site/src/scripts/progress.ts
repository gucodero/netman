// Progreso del tutorial, guardado en localStorage con la clave
// "netman-tutorial": { "completed": ["01-instalacion", ...], "updated": "ISO" }.
// Lo usan StepProgress, NextStep y el sidebar (overrides/Sidebar.astro).
import { tutorialSteps } from '../data/tutorial-steps.mjs';

export const STORAGE_KEY = 'netman-tutorial';
const EVENT = 'netman-tutorial-change';

export interface Progress {
	completed: string[];
	updated?: string;
}

const known = new Set(tutorialSteps.map((s) => s.slug));

export function readProgress(): Progress {
	try {
		const raw = localStorage.getItem(STORAGE_KEY);
		if (!raw) return { completed: [] };
		const data = JSON.parse(raw);
		const completed = Array.isArray(data?.completed)
			? data.completed.filter((s: unknown) => typeof s === 'string' && known.has(s))
			: [];
		return { completed, updated: typeof data?.updated === 'string' ? data.updated : undefined };
	} catch {
		return { completed: [] };
	}
}

function write(completed: string[]) {
	const ordered = tutorialSteps.map((s) => s.slug).filter((s) => completed.includes(s));
	try {
		localStorage.setItem(
			STORAGE_KEY,
			JSON.stringify({ completed: ordered, updated: new Date().toISOString() }),
		);
	} catch {
		// Sin localStorage (modo privado estricto): el progreso dura lo que la página.
	}
	document.dispatchEvent(new CustomEvent(EVENT));
}

export function setCompleted(step: string, done: boolean) {
	const set = new Set(readProgress().completed);
	if (done) set.add(step);
	else set.delete(step);
	write([...set]);
}

export function resetProgress() {
	write([]);
}

/** Llama a fn cuando cambia el progreso, en esta pestaña o en otra. */
export function onProgressChange(fn: () => void) {
	document.addEventListener(EVENT, fn);
	window.addEventListener('storage', (e) => {
		if (e.key === STORAGE_KEY || e.key === null) fn();
	});
}

/** El slug del paso de una ruta como /netman/tutorial/05-validacion/, o null. */
export function stepFromPath(pathname: string): string | null {
	const m = pathname.match(/\/tutorial\/(\d\d-[a-z0-9-]+)\/?$/);
	return m && known.has(m[1]) ? m[1] : null;
}
