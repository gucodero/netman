// Formatea y resalta JSON en el build, sin pasar por JSON.parse (que perdería
// la precisión de los enteros grandes y el orden exacto del texto grabado).
// Devuelve HTML con <span class="j-key|j-str|j-num|j-lit|j-punct">.

export function escapeHtml(s: string): string {
	return s
		.replace(/&/g, '&amp;')
		.replace(/</g, '&lt;')
		.replace(/>/g, '&gt;')
		.replace(/"/g, '&quot;');
}

type Tok = { t: 'str' | 'num' | 'lit' | 'punct'; v: string };

function tokenize(src: string): Tok[] | null {
	const toks: Tok[] = [];
	let i = 0;
	while (i < src.length) {
		const c = src[i];
		if (c === ' ' || c === '\n' || c === '\r' || c === '\t') {
			i++;
		} else if ('{}[]:,'.includes(c)) {
			toks.push({ t: 'punct', v: c });
			i++;
		} else if (c === '"') {
			let j = i + 1;
			while (j < src.length && src[j] !== '"') j += src[j] === '\\' ? 2 : 1;
			if (j >= src.length) return null;
			toks.push({ t: 'str', v: src.slice(i, j + 1) });
			i = j + 1;
		} else {
			const m = /^(-?\d+(\.\d+)?([eE][+-]?\d+)?|true|false|null)/.exec(src.slice(i));
			if (!m) return null;
			toks.push({ t: /^[tfn]/.test(m[0]) ? 'lit' : 'num', v: m[0] });
			i += m[0].length;
		}
	}
	return toks;
}

/** Si el texto parece JSON válido (un objeto, un arreglo o un valor). */
export function isJson(src: string): boolean {
	try {
		JSON.parse(src);
		return true;
	} catch {
		return false;
	}
}

/**
 * Formatea JSON con sangría de 2 espacios y lo resalta. Si no es JSON, lo
 * devuelve escapado, tal cual.
 */
export function highlightJson(src: string): string {
	if (!isJson(src)) return escapeHtml(src);
	const toks = tokenize(src);
	if (!toks) return escapeHtml(src);
	let out = '';
	let depth = 0;
	const nl = () => '\n' + '  '.repeat(depth);
	for (let k = 0; k < toks.length; k++) {
		const tok = toks[k];
		const next = toks[k + 1];
		if (tok.t === 'punct') {
			const v = tok.v;
			if (v === '{' || v === '[') {
				const close = v === '{' ? '}' : ']';
				if (next && next.t === 'punct' && next.v === close) {
					out += `<span class="j-punct">${v}${close}</span>`;
					k++;
					continue;
				}
				depth++;
				out += `<span class="j-punct">${v}</span>` + nl();
			} else if (v === '}' || v === ']') {
				depth--;
				out += nl() + `<span class="j-punct">${v}</span>`;
			} else if (v === ',') {
				out += '<span class="j-punct">,</span>' + nl();
			} else {
				out += '<span class="j-punct">:</span> ';
			}
		} else if (tok.t === 'str') {
			const isKey = next && next.t === 'punct' && next.v === ':';
			out += `<span class="${isKey ? 'j-key' : 'j-str'}">${escapeHtml(tok.v)}</span>`;
		} else {
			out += `<span class="j-${tok.t}">${escapeHtml(tok.v)}</span>`;
		}
	}
	return out;
}
