import { escapeHtml } from './json-highlight';

/**
 * Texto con un mínimo de Markdown en línea, para props de texto: `código` y
 * **negrita**. Todo lo demás se escapa.
 */
export function inline(text: string): string {
	return escapeHtml(text)
		.replace(/`([^`]+)`/g, '<code>$1</code>')
		.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
}
