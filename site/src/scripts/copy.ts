// Botones de copiar: <button data-nm-copy="texto"> o
// <button data-nm-copy-target="id-del-elemento">. Muestra "Copiado" un momento
// y lo anuncia a los lectores de pantalla con su aria-live interno.
let installed = false;

export function installCopyButtons() {
	if (installed) return;
	installed = true;
	document.addEventListener('click', async (event) => {
		const button = (event.target as Element | null)?.closest<HTMLButtonElement>(
			'[data-nm-copy], [data-nm-copy-target]',
		);
		if (!button) return;
		let text = button.dataset.nmCopy;
		if (text === undefined && button.dataset.nmCopyTarget) {
			text = document.getElementById(button.dataset.nmCopyTarget)?.textContent ?? '';
		}
		if (text === undefined) return;
		const label = button.querySelector<HTMLElement>('[data-nm-copy-label]');
		const original = label?.textContent ?? '';
		try {
			await navigator.clipboard.writeText(text);
			if (label) label.textContent = 'Copiado';
		} catch {
			if (label) label.textContent = 'No se pudo copiar';
		}
		button.dataset.copied = '';
		window.setTimeout(() => {
			if (label) label.textContent = original;
			delete button.dataset.copied;
		}, 1800);
	});
}
