// El equivalente curl de una petición grabada, contra http://localhost:8080.

const quote = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`;

export function toCurl(req: {
	method: string;
	path: string;
	headers?: Record<string, string>;
	body?: string;
}): string {
	const parts = ['curl -i'];
	const method = req.method.toUpperCase();
	if (method !== 'GET' || req.body !== undefined) parts.push(`-X ${method}`);
	parts.push(quote(`http://localhost:8080${req.path}`));
	for (const [k, v] of Object.entries(req.headers ?? {})) parts.push(`-H ${quote(`${k}: ${v}`)}`);
	if (req.body !== undefined) parts.push(`--data-raw ${quote(req.body)}`);
	return parts.length > 3 ? parts.join(' \\\n  ') : parts.join(' ');
}
