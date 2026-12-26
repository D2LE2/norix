import { expect, test } from '@playwright/test'
import { localizeApiError, messages } from '../src/shared/i18n/messages'

// The words of the panel are listed in web/design/NORIX_UI.md. These are the ones that it stopped using.
const RETIRED = {
  en: /\bworkloads?\b|heartbeat|\bcordon|\bdrain|\benroll|\bfleet\b|\begress|\boverlay|\bmesh\b|allowlist|endpoint|join token|\boffline|\bonline\b|redeploy|\broll(ing)? ?back|\bapplications?\b(?!\/)|\bprobes?\b|readiness|liveness|reconcil|placement|control.plane|unschedul|host port/i,
  es: /\bworkloads?\b|heartbeat|\bcordon|acordon|\bdrain|\bdren|\benrol|\bfleet\b|\begress|\boverlay|\bmesh\b|allowlist|endpoint|\bjoin\b|\boffline|\bonline\b|en línea|redeploy|\bdeploys?\b(?! keys)|\broll(ing)? ?back|aplicaci[oó]n|\bprobes?\b|readiness|liveness|reconcil|placement|control.plane|plano de control|unschedul|puerto host|\bbackups?\b|\bbuilds?\b|\bruntimes?\b|\bstacks?\b/i,
}

for (const locale of ['en', 'es'] as const) {
  test(`the ${locale} texts do not use a retired word`, () => {
    const found = Object.entries(messages[locale])
      .filter(([key]) => !key.startsWith('find.words.')) // people may still search for the old words
      .filter(([key]) => !['nav.backups', 'ops.title', 'ops.breadcrumb'].includes(key)) // the name of the page
      .map(([key, text]) => [key, text.replace(/\{\w+\}/g, '').replace(/NORIX_\w+/g, '')])
      .filter(([, text]) => RETIRED[locale].test(text))
    expect(found).toEqual([])
  })
}

test('an error of the API says “app”, like the rest of the panel', () => {
  expect(localizeApiError('en', new Error('[invalid_argument] volume "x" is not declared on this workload')))
    .toBe('volume "x" is not declared on this app')
  expect(localizeApiError('es', new Error('[failed_precondition] unschedulable: no node'))).toContain('Mira en Nodos')
})
