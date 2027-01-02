import { expect, test } from '@playwright/test'
import { fileURLToPath } from 'node:url'
import { findLiterals } from './literals'
import { es } from '../src/shared/i18n/es'
import '../src/shared/i18n/idle'
import '../src/shared/i18n/outside'
import '../src/shared/i18n/sandboxes'
import '../src/shared/i18n/usage'
import '../src/shared/i18n/map'
import '../src/shared/i18n/requests'
import { loadMessages, localizeApiError, messages } from '../src/shared/i18n/messages'

// The words of the panel are listed in web/design/NORIX_UI.md. These are the ones that it stopped using.
const RETIRED = {
  en: /\bworkloads?\b|heartbeat|\bcordon|\bdrain|\benroll|\bfleet\b|\begress|\boverlay|\bmesh\b|allowlist|endpoint|join token|\boffline|\bonline\b|redeploy|\broll(ing)? ?back|\bapplications?\b(?!\/)|\bprobes?\b|readiness|liveness|reconcil|placement|control.plane|unschedul|host port/i,
  es: /\bworkloads?\b|heartbeat|\bcordon|acordon|\bdrain|\bdren|\benrol|\bfleet\b|\begress|\boverlay|\bmesh\b|allowlist|endpoint|\bjoin\b|\boffline|\bonline\b|en línea|redeploy|\bdeploys?\b(?! keys)|\broll(ing)? ?back|aplicaci[oó]n|\bprobes?\b|readiness|liveness|reconcil|placement|control.plane|plano de control|unschedul|puerto host|\bbackups?\b|\bbuilds?\b|\bruntimes?\b|\bstacks?\b/i,
}

for (const locale of ['en', 'es'] as const) {
  test(`the ${locale} texts do not use a retired word`, () => {
    const found = Object.entries({ en: messages.en, es }[locale])
      .filter(([key]) => !key.startsWith('find.words.')) // people may still search for the old words
      .filter(([key]) => !['nav.backups', 'ops.title', 'ops.breadcrumb'].includes(key)) // the name of the page
      .map(([key, text]) => [key, text.replace(/\{\w+\}/g, '').replace(/NORIX_\w+|\((readiness|liveness)\)|\/(var\/lib|etc\/norix)\/\S+/g, '')])
      .filter(([, text]) => RETIRED[locale].test(text))
    expect(found).toEqual([])
  })
}

test('an error of the API says “app”, like the rest of the panel', async () => {
  await loadMessages('es')
  expect(localizeApiError('en', new Error('[invalid_argument] volume "x" is not declared on this workload')))
    .toBe('volume "x" is not declared on this app')
  expect(localizeApiError('es', new Error('[failed_precondition] unschedulable: no node'))).toContain('Mira en Nodos')
  // The other key of the panel is not the reason when a store of outside does not answer (#483).
  expect(localizeApiError('en', new Error('variable "URL" cannot be read from the store "vault": the store does not answer (SECRET_STORE_DOWN)'))).toContain('vault does not answer')
  // Hosted mode (#677): the messages of control-plane/internal/db/hosted_mode.go.
  expect(localizeApiError('es', new Error('[failed_precondition] unschedulable: this panel runs nothing on its own server and no other node is connected; connect one in Nodes'))).toContain('Conecta uno en Nodos')
  expect(localizeApiError('es', new Error('[failed_precondition] this panel does not copy repositories to its own server: deploy the Compose file without looking at its services first'))).toContain('Puedes desplegar ya')
})

// Names, examples and values of the API that are the same in every language.
const SAME = new RegExp(`^(${[
  'norix', 'norix deploy', 'Claude Code', 'Docker', 'Dockerfile', 'KVM', 'ID', 'MB', 'GB·h', 'PR', 'PR #', 'PostgreSQL 16', 'MySQL 8', 'MariaDB 11', 'Redis 7',
  'Ctrl K', '… \\(Ctrl/⌘\\+B\\)', 'KEY', 'LOG_LEVEL', '\\w+=\\S+', 'https?://\\S+', 'docker ps .*', 'systemctl status norix-agent', '… [MG]B', 'AAAA', '\\S+@example\\.com',
  // examples inside a field
  '/data', 'api-platform', 'app-db', 'app\\.localhost', 'docker-compose\\.yml', 'edge-1', 'Engineering', 'eval-01', 'ghcr\\.io\\S+',
  'hello-go', 'nginx:alpine', 'alpine:3\\.20', 'npm run report', '0 9 1 \\* \\*', 'org/app', 'Staging', 'todo', 'token-hasher', 'value', 'web',
  // values of the API
  'app', 'auto', 'cpu_usage_percent', 'default', 'deploy', 'edge', 'image', 'info', 'local', 'main', 'oidc', 'ok', 'ready', 'saml', 'system', 'worker',
  // for programmers, or translated by localizeApiError
  'empty answer', '(domain|variable) line …', 'useSidebar must .*',
].join('|')})$`, 'i')

test('every text of the pages can be translated (#317)', () => {
  const found = findLiterals(fileURLToPath(new URL('../src', import.meta.url))).filter(({ text }) => !SAME.test(text))
  expect(found).toEqual([])
})
