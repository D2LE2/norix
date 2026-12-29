import { expect, test } from '@playwright/test'
import { rank } from '../src/features/dashboard/find'

const groups = [
  { kind: 'apps', places: [{ name: 'blog', words: 'nginx' }, { name: 'tienda-web' }, { name: 'web' }] },
  { kind: 'inside', deep: true, places: [{ name: 'Registros de web', words: 'logs' }] },
  { kind: 'pages', places: [{ name: 'Métricas' }, { name: 'Webhooks' }] },
]

for (const [query, found, why] of [
  ['', ['blog', 'tienda-web', 'web', 'Métricas', 'Webhooks'], 'nothing written: all but the sections of the applications'],
  ['metricas', ['Métricas'], 'accents are not needed'],
  ['NGINX', ['blog'], 'the image also finds the application'],
  ['logs web', ['Registros de web'], 'every word counts, in any order'],
  ['web', ['web', 'tienda-web', 'Webhooks', 'Registros de web'], 'names that start with the text go first'],
  ['nothing-like-this', [], 'no results'],
] as const) {
  test(`search (#599): ${why}`, () => {
    expect(rank(groups, query).flatMap((group) => group.places.map((place) => place.name))).toEqual([...found])
  })
}
