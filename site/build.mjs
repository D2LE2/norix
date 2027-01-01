// Builds the project site into site/dist: bun install && bun run build (in site/).
// The documentation comes from docs/user, so the site cannot say something else than the repository.
// The captures: screens.json has the list, and web/scripts/site-shots.mjs takes them.
import fs from 'node:fs'
import path from 'node:path'
import { Marked } from 'marked'

const here = import.meta.dirname
const out = path.join(here, 'dist')
const repo = 'https://github.com/D2LE2/norix'
const root = path.join(here, '..')
const version = fs.readFileSync(path.join(root, 'VERSION'), 'utf8').trim()
const docs = JSON.parse(fs.readFileSync(path.join(here, 'docs.json'), 'utf8'))
const screens = JSON.parse(fs.readFileSync(path.join(here, 'screens.json'), 'utf8'))

const text = {
  en: {
    title: 'Norix: run your apps on your own servers',
    description: 'Open source platform to deploy apps from Git or an image on servers you control, with several servers, rollbacks and safe maintenance.',
    nav: { home: 'Norix', screens: 'Screens', docs: 'Docs', blog: 'Blog', code: 'GitHub', other: 'Español' },
    h1: 'Run your apps on your own servers',
    lead: 'Norix builds your repository, picks a server and starts the app. When a server needs work, its apps move to the others.',
    see: 'See the screens', guide: 'Install it',
    rack: { title: 'Try it: empty a server', note: 'A small model of the real thing. Press Empty and watch where the apps go.', drain: 'Empty', back: 'Bring back',
      empty: 'Empty. Safe to restart.', full: 'All three servers are in use.', last: 'This is the last server in use. Bring another one back first.', moved: '{server} is empty. Its {n} apps now run on the other servers.', returned: '{server} is back and takes apps again.' },
    flow: { h: 'What happens when you deploy', p: 'You follow each step on one page. If one fails, that page has the log.',
      again: 'Show the steps again', steps: [['Queued', 'Norix takes the change.'], ['Building', 'A server clones the repository and builds the image.'], ['Scheduled', 'Norix picks servers with room.'], ['Running', 'The new containers start and answer.'], ['Routed', 'The app has its address. If it has a domain, the proxy points to it.']] },
    rows: [
      ['app-deployments', 'A bad release has a way back', 'Each deploy keeps its image, its variables and its limits. Choose an earlier one and Norix deploys it again.'],
      ['nodes', 'Restart a server without planning a night', 'Pause a server and it takes no new apps. Empty it and the ones it has move to the others. Apps that keep files on a volume stay next to their data.'],
      ['database', 'A database that only your app can reach', 'PostgreSQL, MySQL, MariaDB or Redis on the private network of its environment, with a password of its own. Norix makes backups on a schedule, and checks one before it replaces your data. PostgreSQL can also have a live copy on another server.'],
    ],
    size: { h: 'Small, so the server is for your apps', p: 'Norix with its database and 10 apps running, on a virtual server with 4 cores.',
      items: [['memory', '124 MiB', 'of memory for all of Norix: panel, agent and PostgreSQL. Our limit is 500.'], ['deploy', '2.7 s', 'from deploy to the first answer of the app'], ['requests', '0 of 886', 'requests lost while we killed Norix 6 times']], link: 'How we measure it' },
    state: { h: 'What is ready and what is not', p: '1.0.0 keeps its API stable until 2.0. Parts of it are still beta or experimental. Nobody outside the project has reviewed its security yet.',
      cols: [
        ['Checked on every change', ['Deploy an image', 'Several servers and copies of an app', 'Empty a server', 'Go back to an earlier release', 'Update an app without downtime', 'Update Norix without stopping your apps', 'Recover Norix on a new server from a backup', 'Roles, two-factor and sign-in limits']],
        ['Works with limits', ['Deploy from Git: private repositories with a key for each app, or by connecting an account. GitHub and GitLab are not tried yet with real accounts', 'Domains with HTTPS: ready after a Docker install; on other servers you start the proxy', 'Databases: the app must be on the same server. The backups are automatic, and they stay on that server until you choose a place outside', 'Private network between servers: checked on every change with three agents on one machine, not yet on real servers', 'Apps with a volume stay on one server, and stop for a moment when you update them', 'Apps that stop when nobody visits them, and start with the next visit: in beta, off until you turn it on', 'Sandboxes for the code of an AI agent: in a micro-VM on servers with KVM, or isolated with gVisor. In beta: the micro-VMs were not tried yet on real servers, and nobody outside the project has reviewed them', 'Logs and audit log outside of Norix, secrets from Vault or AWS, entering a cloud without a saved key, and the live replica of PostgreSQL: in beta, not tried yet with real accounts of those services', 'Terraform: complete, and not in the Registry yet']],
        ['Experimental', ['Wasm functions', 'Apps in a micro-VM', 'TypeScript, Python and Go clients']],
      ], link: 'Open work' },
    end: { h: 'Built in the open', p: 'Go for the control plane, Rust for the program on each server, React for the panel. Apache 2.0 license.', issues: 'Issues', changes: 'Changelog', security: 'Report a vulnerability' },
    gallery: { title: 'The screens of Norix', p: 'Real captures of the panel with sample data.', dark: 'Dark', light: 'Light', theme: 'Theme of the captures', close: 'Close', prev: 'Previous', next: 'Next', open: 'Open' },
    docs: { title: 'Documentation', menu: 'All pages', source: 'Edit this page on GitHub',
      beta: 'Beta. It works, with some gaps or few tests.',
      limited: 'Beta with known limits. Read them on this page before you depend on it.',
      experimental: 'Experimental. Do not use it for anything you depend on.' },
    blog: { title: 'Blog', p: 'What we build, what broke and how we fixed it.', all: 'All articles' },
    alt: 'Norix panel, {name}: {caption}',
  },
  es: {
    title: 'Norix: tus apps en tus propios servidores',
    description: 'Plataforma de código abierto para desplegar apps desde Git o una imagen en servidores que controlas, con varios servidores, vuelta atrás y mantenimiento seguro.',
    nav: { home: 'Norix', screens: 'Pantallas', docs: 'Documentación', blog: 'Blog', code: 'GitHub', other: 'English' },
    h1: 'Tus apps, en tus propios servidores',
    lead: 'Norix construye tu repositorio, elige un servidor y arranca la app. Cuando un servidor necesita mantenimiento, sus apps pasan a los demás.',
    see: 'Ver las pantallas', guide: 'Instalarlo',
    rack: { title: 'Pruébalo: vacía un servidor', note: 'Un modelo pequeño de lo que hace Norix. Pulsa Vaciar y mira adónde van las apps.', drain: 'Vaciar', back: 'Recuperar',
      empty: 'Vacío. Ya puedes reiniciarlo.', full: 'Los tres servidores están en uso.', last: 'Es el último servidor en uso. Recupera otro antes.', moved: '{server} está vacío. Sus {n} apps están ahora en los otros servidores.', returned: '{server} ha vuelto y admite apps de nuevo.' },
    flow: { h: 'Qué pasa cuando despliegas', p: 'Sigues cada paso en una sola página. Si uno falla, ahí está el log.',
      again: 'Ver los pasos otra vez', steps: [['En cola', 'Norix recibe el cambio.'], ['Construyendo', 'Un servidor clona el repositorio y crea la imagen.'], ['Asignado', 'Norix elige servidores con espacio.'], ['En marcha', 'Los contenedores nuevos arrancan y responden.'], ['Con dirección', 'La app tiene su dirección. Si tiene dominio, el proxy apunta a ella.']] },
    rows: [
      ['app-deployments', 'Una mala versión tiene vuelta atrás', 'Cada despliegue guarda su imagen, sus variables y sus límites. Elige uno anterior y Norix lo despliega de nuevo.'],
      ['nodes', 'Reinicia un servidor sin reservar una noche', 'Si pones un servidor en pausa, no recibe apps nuevas. Si lo vacías, las que tiene pasan a los demás. Las apps que guardan ficheros en un volumen se quedan junto a sus datos.'],
      ['database', 'Una base de datos a la que solo llega tu app', 'PostgreSQL, MySQL, MariaDB o Redis en la red privada de su entorno, con su propia contraseña. Norix hace copias con un horario, y comprueba la copia antes de cambiar tus datos. PostgreSQL puede tener además una copia viva en otro servidor.'],
    ],
    size: { h: 'Pequeño, para que el servidor sea de tus apps', p: 'Norix con su base de datos y 10 apps en marcha, en un servidor virtual de 4 núcleos.',
      items: [['memory', '124 MiB', 'de memoria para todo Norix: panel, agent y PostgreSQL. Nuestro límite es 500.'], ['deploy', '2.7 s', 'desde el despliegue hasta la primera respuesta de la app'], ['requests', '0 de 886', 'peticiones perdidas mientras matábamos Norix 6 veces']], link: 'Cómo lo medimos' },
    state: { h: 'Qué está listo y qué no', p: 'La 1.0.0 mantiene su API estable hasta la 2.0. Algunas partes siguen en beta o son experimentales. Nadie de fuera del proyecto ha revisado todavía su seguridad.',
      cols: [
        ['Comprobado en cada cambio', ['Desplegar una imagen', 'Varios servidores y copias de una app', 'Vaciar un servidor', 'Volver a una versión anterior', 'Actualizar una app sin corte', 'Actualizar Norix sin parar tus apps', 'Recuperar Norix en un servidor nuevo desde una copia', 'Roles, segundo factor y límite de intentos']],
        ['Funciona con límites', ['Desplegar desde Git: los repositorios privados, con una clave para cada app o conectando una cuenta. GitHub y GitLab todavía no se han probado con cuentas reales', 'Dominios con HTTPS: listos al instalar con Docker; en otros servidores arrancas tú el proxy', 'Bases de datos: la app debe estar en el mismo servidor. Las copias son automáticas, y se quedan en ese servidor hasta que eliges un lugar fuera', 'Red privada entre servidores: comprobada en cada cambio con tres agents en una máquina, todavía no en servidores reales', 'Las apps con un volumen se quedan en un servidor, y paran un momento al actualizarlas', 'Apps que se apagan cuando nadie las visita, y se encienden con la siguiente visita: en beta, y desactivado hasta que lo actives', 'Sandboxes para el código de un agente de IA: en una micro-VM en los servidores con KVM, o aislados con gVisor. En beta: las micro-VM todavía no se han probado en servidores reales, y nadie de fuera del proyecto los ha revisado', 'Logs y auditoría fuera de Norix, secretos de Vault o AWS, entrar en una nube sin una clave guardada, y la réplica viva de PostgreSQL: en beta, todavía sin probar con cuentas reales de esos servicios', 'Terraform: completo, y todavía no está en el Registry']],
        ['Experimental', ['Funciones Wasm', 'Apps en una micro-VM', 'Clientes de TypeScript, Python y Go']],
      ], link: 'Trabajo pendiente' },
    end: { h: 'Hecho en abierto', p: 'Go en el control plane, Rust en el programa de cada servidor y React en el panel. Licencia Apache 2.0.', issues: 'Issues', changes: 'Cambios', security: 'Avisar de una vulnerabilidad' },
    gallery: { title: 'Las pantallas de Norix', p: 'Capturas reales del panel con datos de ejemplo. El panel también está en español.', dark: 'Oscuro', light: 'Claro', theme: 'Tema de las capturas', close: 'Cerrar', prev: 'Anterior', next: 'Siguiente', open: 'Abrir' },
    docs: { title: 'Documentación', menu: 'Todas las páginas', source: 'Editar esta página en GitHub',
      beta: 'Beta. Funciona, con algunos huecos o pocas pruebas.',
      limited: 'Beta con límites conocidos. Léelos en esta página antes de depender de ella.',
      experimental: 'Experimental. No lo uses para nada de lo que dependas.' },
    blog: { title: 'Blog', p: 'Qué construimos, qué falló y cómo lo arreglamos.', all: 'Todos los artículos' },
    alt: 'Panel de Norix, {name}: {caption}',
  },
}

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c])
const fill = (s, v) => s.replace(/\{(\w+)\}/g, (_, k) => v[k])

// name is the path inside a language: index.html, docs/cli.html
function page(lang, name, title, body, description = text[lang].description) {
  const t = text[lang]
  const up = '../'.repeat(name.split('/').length - 1)
  const home = up || './'
  const base = lang === 'en' ? up : `${up}../`
  const other = lang === 'en' ? `${up}es/${name}` : `${up}../${name}`
  const section = name.split('/')[0]
  const here = (id) => (section === id ? ' aria-current="page"' : '')
  return `<!doctype html>
<html lang="${lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<meta name="description" content="${esc(description)}">
<meta property="og:title" content="${esc(title)}">
<meta property="og:description" content="${esc(description)}">
<meta property="og:image" content="https://d2le2.github.io/norix/assets/shots/light/home.webp">
<meta name="theme-color" content="#14492c">
<link rel="icon" href="${base}assets/mark.svg" type="image/svg+xml">
<link rel="alternate" hreflang="${lang === 'en' ? 'es' : 'en'}" href="${other}">
<link rel="preload" href="${base}assets/fonts/schibsted-grotesk-latin-wght-normal.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="${base}assets/site.css">
</head>
<body class="${name === 'index.html' ? 'home' : 'inner'}">
<header class="top"><nav class="wrap">
<a class="brand" href="${home}index.html"><svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M6 17.5 12 6.5l6 11H6Z" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" opacity=".55"/><g fill="currentColor"><circle cx="12" cy="6.5" r="2.6"/><circle cx="6" cy="17.5" r="2.6"/><circle cx="18" cy="17.5" r="2.6"/></g></svg>norix</a>
<a href="${home}docs/install.html"${here('docs')}>${t.nav.docs}</a>
<a href="${home}screens.html"${here('screens.html')}>${t.nav.screens}</a>
<a href="${home}blog/index.html"${here('blog')}>${t.nav.blog}</a>
<a href="${repo}">${t.nav.code}</a>
<a class="lang" href="${other}" hreflang="${lang === 'en' ? 'es' : 'en'}" lang="${lang === 'en' ? 'es' : 'en'}">${t.nav.other}</a>
</nav></header>
<main>${body}</main>
<footer class="wrap end"><h2>${t.end.h}</h2><p>${t.end.p}</p><ul>
<li><a href="${repo}/issues">${t.end.issues}</a></li><li><a href="${repo}/blob/main/CHANGELOG.md">${t.end.changes}</a></li><li><a href="${repo}/blob/main/SECURITY${lang === 'es' ? '.es' : ''}.md">${t.end.security}</a></li></ul></footer>
<script src="${base}assets/site.js" defer></script>
</body>
</html>
`
}

const find = (id) => screens.flatMap((group) => group.items).find((item) => item[0] === id)
function shot(lang, id, extra = '') {
  const [, en, es, cen, ces] = find(id)
  const [name, caption] = lang === 'en' ? [en, cen] : [es, ces]
  return `<img src="${lang === 'en' ? '' : '../'}assets/shots/light/${id}.webp" width="1440" height="900" alt="${esc(fill(text[lang].alt, { name, caption }))}" ${extra}>`
}

function home(lang) {
  const t = text[lang]
  const apps = [['fra-1', ['storefront', 'checkout', 'blog']], ['fra-2', ['storefront', 'search', 'resizer']], ['ams-1', ['storefront', 'checkout']]]
  return page(lang, 'index.html', t.title, `
<section class="hero"><div class="wrap">
<div class="pitch"><h1>${t.h1}</h1><div><p>${t.lead}</p><p class="go"><a class="button" href="screens.html">${t.see}</a><a href="docs/install.html">${t.guide}</a></p></div></div>
<div class="size"><div class="size-head"><h2>${t.size.h}</h2><p>${t.size.p}</p></div>
<dl>${t.size.items.map(([kind, n, what]) => `<div class="${kind}"><dt><span class="sr">${n}</span><span class="count" aria-hidden="true">${n}</span></dt><dd class="bar" aria-hidden="true"><i></i></dd><dd>${what}</dd></div>`).join('')}</dl><p><a href="docs/footprint.html">${t.size.link}</a></p></div></div></section>
<section class="drain"><div class="wrap"><div class="rack" data-text="${esc(JSON.stringify(t.rack))}">
<div class="rack-head"><h2>${t.rack.title}</h2><p>${t.rack.note}</p></div>
<div class="servers">${apps.map(([server, list]) => `<div class="server" data-server="${server}"><div class="server-head"><h3>${server}</h3><button type="button" aria-label="${t.rack.drain} ${server}">${t.rack.drain}</button></div><ul>${list.map((app) => `<li data-app="${app}">${app}</li>`).join('')}</ul><p class="empty">${t.rack.empty}</p></div>`).join('')}</div>
<p class="status" role="status">${t.rack.full}</p>
</div></div></section>
<section class="wrap flow"><div class="flow-text"><h2>${t.flow.h}</h2><p>${t.flow.p}</p><ol>${t.flow.steps.map(([a, b]) => `<li><strong>${a}</strong><span>${b}</span></li>`).join('')}</ol><button type="button" class="again" hidden>${t.flow.again}</button></div><figure>${shot(lang, 'app', 'loading="lazy" class="at-app"')}</figure></section>
<section class="rows">${t.rows.map(([id, h, p]) => `<article class="wrap"><div><h2>${h}</h2><p>${p}</p></div><figure>${shot(lang, id, `loading="lazy" class="at-${id}"`)}</figure></article>`).join('')}</section>
<section class="state"><div class="wrap"><div class="state-head"><h2>${t.state.h}</h2><p>${t.state.p}</p><p><a href="${repo}/milestones">${t.state.link}</a></p></div><div class="state-cols">${t.state.cols.map(([h, items]) => `<div><h3>${h}</h3><ul>${items.map((i) => `<li>${i}</li>`).join('')}</ul></div>`).join('')}</div></div></section>`)
}

function gallery(lang) {
  const t = text[lang]
  const k = lang === 'en' ? 1 : 2
  return page(lang, 'screens.html', t.gallery.title, `
<section class="wrap gallery-head"><h1>${t.gallery.title}</h1><p>${t.gallery.p}</p>
<fieldset class="theme"><legend>${t.gallery.theme}</legend><label><input type="radio" name="theme" value="light" checked>${t.gallery.light}</label><label><input type="radio" name="theme" value="dark">${t.gallery.dark}</label></fieldset></section>
${screens.map((group) => `<section class="wrap group"><h2>${group[lang]}</h2><ul>${group.items.map((item) => `<li><button type="button" class="open" aria-label="${esc(`${t.gallery.open}: ${item[k]}`)}">${shot(lang, item[0], 'loading="lazy"')}</button><h3>${item[k]}</h3><p>${item[k + 2]}</p></li>`).join('')}</ul></section>`).join('')}
<dialog class="viewer"><div class="bar"><p></p><button type="button" data-go="-1">${t.gallery.prev}</button><button type="button" data-go="1">${t.gallery.next}</button><button type="button" data-close>${t.gallery.close}</button></div><img alt="" width="1440" height="900"></dialog>`)
}

// --- Markdown -----------------------------------------------------------------

const slug = (s) => s.toLowerCase().replace(/<[^>]+>|&[a-z]+;/g, '').replace(/[^\p{L}\p{N}\s_-]/gu, '').trim().replace(/\s/g, '-')

function markdown(source, link) {
  const marked = new Marked({ gfm: true })
  marked.use({
    walkTokens(token) {
      if (token.type === 'link' || token.type === 'image') token.href = link(token.href)
    },
    renderer: {
      heading({ tokens, depth }) {
        const html = this.parser.parseInline(tokens)
        return `<h${depth} id="${slug(html)}">${html}</h${depth}>\n`
      },
      table(token) {
        const cell = (c, tag) => `<${tag}>${this.parser.parseInline(c.tokens)}</${tag}>`
        return `<div class="table"><table><thead><tr>${token.header.map((c) => cell(c, 'th')).join('')}</tr></thead><tbody>${token.rows.map((row) => `<tr>${row.map((c) => cell(c, 'td')).join('')}</tr>`).join('')}</tbody></table></div>`
      },
    },
  })
  return marked.parse(source)
}

// --- Documentation ------------------------------------------------------------

const special = { update: { en: 'docs/UPDATE_AND_UNINSTALL.md', es: 'docs/UPDATE_AND_UNINSTALL.es.md' } }
const pages = docs.flatMap((group) => group.items)
function sourceOf(id, lang) {
  if (special[id]) return special[id][lang]
  const es = `docs/user/es/${id}.md`
  return lang === 'es' && fs.existsSync(path.join(root, es)) ? es : `docs/user/${id}.md`
}
const pageOf = new Map(pages.flatMap(([id]) => ['en', 'es'].map((lang) => [sourceOf(id, lang), id])))

// Links between guides stay on the site; the rest go to the file on GitHub.
function docLink(file) {
  return (href) => {
    if (/^(https?:|mailto:|#)/.test(href)) return href
    const [target, hash] = href.split('#')
    const full = path.posix.normalize(path.posix.join(path.posix.dirname(file), target))
    const tail = hash ? `#${hash}` : ''
    if (pageOf.has(full)) return `${pageOf.get(full)}.html${tail}`
    if (!fs.existsSync(path.join(root, full))) throw new Error(`${file}: broken link ${href}`)
    return `${repo}/blob/main/${full}${tail}`
  }
}

function docPage(lang, [id, state, en, es]) {
  const t = text[lang].docs
  const file = sourceOf(id, lang)
  const title = lang === 'en' ? en : es
  // The page has its own title, and issue numbers mean nothing to a reader.
  const source = fs.readFileSync(path.join(root, file), 'utf8').replace(/^# .*\n/, '').replace(/ \(#\d+(?:\s*\/\s*#\d+)*\)/g, '')
    .replaceAll(/v?1\.0\.0-beta\.\d+(?= *(\\|bash|\||$|\/scripts))/gm, (v) => (v[0] === 'v' ? 'v' : '') + version)
  const menu = docs.map((group) => `<h2>${group[lang]}</h2><ul>${group.items.map((item) => `<li><a href="${item[0]}.html"${item[0] === id ? ' aria-current="page"' : ''}>${lang === 'en' ? item[2] : item[3]}</a></li>`).join('')}</ul>`).join('')
  return page(lang, `docs/${id}.html`, `${title} | Norix`, `
<div class="wrap docs"><nav class="menu" aria-label="${t.title}"><details open><summary>${t.menu}</summary>${menu}</details></nav>
<article class="prose"><h1>${title}</h1><p class="note ${state}">${t[state]}</p>${markdown(source, docLink(file))}
<p class="edit"><a href="${repo}/edit/main/${file}">${t.source}</a></p></article></div>`, `${title}. ${text[lang].description}`)
}

// --- Blog -----------------------------------------------------------------------

// site/blog/<date>-<slug>.<lang>.md, with "title:" and "description:" lines between --- marks.
const posts = fs.readdirSync(path.join(here, 'blog')).filter((f) => /\.(en|es)\.md$/.test(f)).sort().reverse().map((file) => {
  const [, head, body] = fs.readFileSync(path.join(here, 'blog', file), 'utf8').match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/)
  const meta = Object.fromEntries(head.split('\n').map((line) => line.split(/:\s(.*)/s).slice(0, 2)))
  const [, date, id, lang] = file.match(/^(\d{4}-\d\d-\d\d)-(.+)\.(en|es)\.md$/)
  return { ...meta, date, id, lang, body }
})
const day = (date, lang) => new Intl.DateTimeFormat(lang, { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(date))

function blog(lang) {
  const t = text[lang].blog
  const mine = posts.filter((post) => post.lang === lang)
  const files = { 'blog/index.html': page(lang, 'blog/index.html', `${t.title} | Norix`, `
<section class="wrap posts"><h1>${t.title}</h1><p>${t.p}</p><ul>${mine.map((post) => `<li><time datetime="${post.date}">${day(post.date, lang)}</time><div><h2><a href="${post.id}.html">${esc(post.title)}</a></h2><p>${esc(post.description)}</p></div></li>`).join('')}</ul></section>`, t.p) }
  for (const post of mine) {
    files[`blog/${post.id}.html`] = page(lang, `blog/${post.id}.html`, `${post.title} | Norix`, `
<article class="wrap prose post"><p><a href="index.html">${t.all}</a></p><h1>${esc(post.title)}</h1><p><time datetime="${post.date}">${day(post.date, lang)}</time></p>${markdown(post.body, (href) => href)}</article>`, post.description)
  }
  return files
}

// --- Write ------------------------------------------------------------------------

fs.rmSync(out, { recursive: true, force: true })
fs.cpSync(path.join(here, 'assets'), path.join(out, 'assets'), { recursive: true })
for (const group of screens) for (const [id] of group.items) for (const theme of ['dark', 'light']) {
  if (!fs.existsSync(path.join(here, 'assets/shots', theme, `${id}.webp`))) throw new Error(`missing capture: ${theme}/${id}`)
}
for (const lang of ['en', 'es']) {
  const files = { 'index.html': home(lang), 'screens.html': gallery(lang), ...blog(lang) }
  for (const item of pages) files[`docs/${item[0]}.html`] = docPage(lang, item)
  for (const [name, html] of Object.entries(files)) {
    const file = path.join(out, lang === 'en' ? '' : lang, name)
    fs.mkdirSync(path.dirname(file), { recursive: true })
    fs.writeFileSync(file, html)
  }
}

// The installers, pinned to this version: curl -fsSL https://d2le2.github.io/norix/install.sh | bash
for (const [from, to] of [['get-norix.sh', 'install.sh'], ['install-agent.sh', 'install-agent.sh']]) {
  const script = fs.readFileSync(path.join(root, 'scripts', from), 'utf8')
  const pinned = script.replace('NORIX_REF="${NORIX_REF:-main}"', `NORIX_REF="\${NORIX_REF:-v${version}}"`)
  if (to === 'install.sh' && pinned === script) throw new Error('install.sh: the default of NORIX_REF moved')
  fs.writeFileSync(path.join(out, to), pinned)
}

// Every link inside the site must lead somewhere.
const html = fs.readdirSync(out, { recursive: true }).filter((f) => f.endsWith('.html'))
const broken = []
for (const file of html) for (const [, href] of fs.readFileSync(path.join(out, file), 'utf8').matchAll(/(?:href|src)="([^"#]+)(?:#[^"]*)?"/g)) {
  if (!/^(https?:|mailto:)/.test(href) && !fs.existsSync(path.join(out, path.dirname(file), href))) broken.push(`${file}: ${href}`)
}
if (broken.length) throw new Error(`broken links:\n${broken.join('\n')}`)
console.log(`built ${html.length} pages for ${version}`)
