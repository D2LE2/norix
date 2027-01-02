import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { DomainPage } from '../../domains/services/domain-page-api'
import type { ProjectResource } from '../services/project-page-api'
import { projectMap } from './project-map.ts'

const item = (kind: ProjectResource['kind'], id: string, domain = '') => ({ kind, id, name: id, domain }) as ProjectResource
const domain = (id: string, app_id: string) => ({ id, hostname: `${id}.example.com`, app_id }) as DomainPage
const join = (app_id: string, database_id: string) => ({ app_id, database_id })

test('an app with two databases has two lines, and one with everything goes first', () => {
  const map = projectMap([item('app', 'alone'), item('app', 'api'), item('database', 'cache'), item('database', 'db')], [domain('d1', 'api')], [join('api', 'db'), join('api', 'cache')])
  assert.deepEqual(map.apps.map((app) => [app.resource.id, app.slot, app.databases]), [['api', 0, ['db', 'cache']], ['alone', 1, []]])
  assert.deepEqual(map.databases.map((found) => [found.resource.id, found.slot, found.apps]), [['cache', 0, ['api']], ['db', 1, ['api']]])
  assert.equal(map.slots, 2)
})

test('each domain has its place, and a database is next to its app', () => {
  const map = projectMap([item('app', 'a'), item('app', 'b'), item('database', 'db')], [domain('d1', 'a'), domain('d2', 'a'), domain('d3', 'b'), domain('other', 'z')], [join('b', 'db')])
  assert.deepEqual(map.apps.map((app) => [app.resource.id, app.slot, app.domains.map((found) => found.slot)]), [['b', 0, [0]], ['a', 1, [1, 2]]])
  assert.deepEqual(map.databases.map((found) => found.slot), [0])
  assert.equal(map.slots, 3)
})

test('Compose apps and jobs are there without connections, and so is a database that nobody uses', () => {
  const map = projectMap([item('job', 'nightly'), item('compose', 'todo', 'todo.example.com'), item('database', 'db')], [], [join('gone', 'db'), join('todo', 'of-another-environment')])
  assert.deepEqual(map.apps.map((app) => [app.resource.id, app.domains.map((found) => found.domain.hostname), app.databases]), [['todo', ['todo.example.com'], []], ['nightly', [], []]])
  assert.deepEqual(map.databases.map((found) => found.apps), [[]])
  assert.equal(projectMap([], [], []).slots, 1)
})
