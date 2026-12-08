// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import starlightLinksValidator from 'starlight-links-validator';
import { readFileSync } from 'node:fs';
import { tutorialSteps } from './src/data/tutorial-steps.mjs';

const repo = 'https://github.com/gucodero/netman';

// Los códigos de diagnóstico, cuyas anclas (#nt201) pone DiagnosticsExplorer.
const diagnosticAnchors = new Set(
	JSON.parse(readFileSync(new URL('./src/data/diagnostics.json', import.meta.url), 'utf8')).codes.map(
		(c) => c.code.toLowerCase(),
	),
);

export default defineConfig({
	site: 'https://gucodero.github.io',
	base: '/netman',
	trailingSlash: 'always',
	redirects: {
		'/guias/mcp/': '/netman/mcp/',
		'/guias/catalogo/': '/netman/mcp/catalogo/',
		'/guias/mcp-desarrollo/': '/netman/mcp/desarrollo/',
	},
	integrations: [
		starlight({
			title: 'netman',
			description:
				'Guía interactiva de netman: framework para APIs REST en Go, con todo generado al compilar.',
			logo: { src: './src/assets/gopher-logo.svg', alt: 'netman' },
			favicon: '/favicon.svg',
			defaultLocale: 'root',
			locales: { root: { label: 'Español', lang: 'es' } },
			social: [{ icon: 'github', label: 'GitHub', href: repo }],
			editLink: { baseUrl: `${repo}/edit/main/site/` },
			lastUpdated: false,
			customCss: [
				'@fontsource-variable/inter',
				'@fontsource-variable/jetbrains-mono',
				'./src/styles/theme.css',
			],
			components: {
				ThemeProvider: './src/components/overrides/ThemeProvider.astro',
				Hero: './src/components/overrides/Hero.astro',
				Sidebar: './src/components/overrides/Sidebar.astro',
				PageTitle: './src/components/overrides/PageTitle.astro',
			},
			head: [{ tag: 'meta', attrs: { name: 'theme-color', content: '#0b0d17' } }],
			sidebar: [
				{ label: 'Empezar', items: [{ label: 'Qué vas a construir', slug: 'tutorial' }] },
				{
					label: 'Tutorial',
					items: tutorialSteps.map((s, i) => ({
						label: `${i + 1}. ${s.title}`,
						slug: `tutorial/${s.slug}`,
					})),
				},
				{
					label: 'Guías',
					items: [
						'guias/conceptos',
						'guias/estructura',
						'guias/generador',
						'guias/modulos',
						'guias/directivas',
						'guias/peticion',
						'guias/guards-middlewares',
						'guias/configuracion',
						'guias/errores',
						'guias/pruebas',
						'guias/openapi',
						'guias/proyecto-existente',
					],
				},
				{
					label: 'MCP',
					items: [
						'mcp',
						'mcp/exponer-rutas',
						'mcp/autenticacion',
						'mcp/ajustar-herramientas',
						'mcp/extensiones',
						'mcp/escrituras',
						'mcp/errores-y-limites',
						'mcp/propio',
						'mcp/binario-aparte',
						'mcp/gateway',
						'mcp/catalogo',
						'mcp/desarrollo',
					],
				},
				{
					label: 'Referencia',
					items: [
						'referencia/cli',
						'referencia/json',
						'referencia/dev',
						'referencia/runtime',
						'referencia/gen',
						'referencia/diagnosticos',
						'referencia/limites',
						'referencia/versiones',
						'referencia/agentes',
					],
				},
				{
					label: 'Enlaces',
					items: [
						{ label: 'CHANGELOG', link: `${repo}/blob/main/CHANGELOG.md`, attrs: { target: '_blank', rel: 'noopener' } },
						{ label: 'GitHub', link: repo, attrs: { target: '_blank', rel: 'noopener' } },
					],
				},
			],
			plugins: [
				starlightLinksValidator({
					// El validador no ve las anclas que pone DiagnosticsExplorer: un
					// enlace a /netman/referencia/diagnosticos/#nt201 se da por bueno
					// si el código existe, y si no, se valida (y falla).
					exclude: ({ link }) => {
						const m = link.match(/^\/netman\/referencia\/diagnosticos\/#(nt\d{3})$/);
						return m !== null && diagnosticAnchors.has(m[1]);
					},
				}),
			],
		}),
	],
});
