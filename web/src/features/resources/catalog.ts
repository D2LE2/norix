import type { MessageKey } from '../../shared/i18n'

/** What a person can create. The kind is the last part of the address: /projects/:id/new/:kind (#321). */
export const CODE = [
  { id: 'git', title: 'create.git', desc: 'create.gitDesc' },
  { id: 'image', title: 'create.image', desc: 'create.imageDesc' },
  { id: 'compose', title: 'create.compose', desc: 'create.composeDesc' },
  { id: 'job', title: 'create.job', desc: 'create.jobDesc' },
] as const satisfies readonly { id: string; title: MessageKey; desc: MessageKey }[]

export const DATABASES = [
  { id: 'postgres', name: 'PostgreSQL', desc: 'create.postgresDesc' },
  { id: 'mysql', name: 'MySQL', desc: 'create.mysqlDesc' },
  { id: 'mariadb', name: 'MariaDB', desc: 'create.mariadbDesc' },
  { id: 'redis', name: 'Redis', desc: 'create.redisDesc' },
] as const satisfies readonly { id: string; name: string; desc: MessageKey }[]

export const SERVICE_PREFIX = 'service-'

/** The catalog of the API is in English. A template that is not here shows its own text. */
export const SERVICE_TEXT: Record<string, { desc: MessageKey; notes?: MessageKey }> = {
  gitea: { desc: 'create.svc.gitea', notes: 'create.svc.giteaNotes' },
  n8n: { desc: 'create.svc.n8n', notes: 'create.svc.n8nNotes' },
  rabbitmq: { desc: 'create.svc.rabbitmq', notes: 'create.svc.rabbitmqNotes' },
  umami: { desc: 'create.svc.umami', notes: 'create.svc.umamiNotes' },
  'uptime-kuma': { desc: 'create.svc.uptimeKuma', notes: 'create.svc.uptimeKumaNotes' },
  vaultwarden: { desc: 'create.svc.vaultwarden', notes: 'create.svc.vaultwardenNotes' },
}

/** Ports of common images. Another image uses 80 until the person changes it. */
const PORTS: Record<string, number> = {
  adminer: 8080, caddy: 80, ghost: 2368, grafana: 3000, httpd: 80, jenkins: 8080, metabase: 3000, minio: 9000,
  nginx: 80, traefik: 80, wordpress: 80,
}

/** "ghcr.io/acme/Web:1.2" → "web" */
export function baseName(source: string): string {
  const last = source.trim().replace(/\/+$/, '').replace(/\.git$/, '').split('/').pop() ?? ''
  return last.split('@')[0].split(':')[0].toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '')
}

export const portOf = (image: string) => PORTS[baseName(image)] ?? 80

const GIT_HOSTS = /^(https?:\/\/)?(www\.)?(github\.com|gitlab\.com|bitbucket\.org|codeberg\.org)\/([^/\s]+)\/([^/\s?#]+)/i

/** Says what the pasted text is: a repository or an image. A search gives null. */
export function detect(raw: string): { id: 'git' | 'image'; source: string } | null {
  const text = raw.trim()
  if (!text || /\s/.test(text)) return null
  const known = GIT_HOSTS.exec(text)
  // The address of a branch or of a file also gives its repository.
  if (known) return { id: 'git', source: `https://${known[3].toLowerCase()}/${known[4]}/${known[5].replace(/\.git$/, '')}.git` }
  if (/^(https?|ssh):\/\/\S+\.git$/i.test(text) || /^git@[\w.-]+:\S+$/.test(text)) return { id: 'git', source: text }
  if (/^[a-z]+:\/\//i.test(text)) return null
  const image = /^[a-z0-9][\w.-]*(:\d+)?(\/[\w.-]+)*(:[\w.-]+)?(@sha256:[a-f0-9]{64})?$/.test(text)
  return image && (/[/:]/.test(text) || text in PORTS) ? { id: 'image', source: text } : null
}
