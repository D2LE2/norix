import assert from 'node:assert/strict'
import { test } from 'node:test'
import { requests, type ExampleApp } from './requests.ts'

const app = (name: string, more: Partial<ExampleApp> = {}): ExampleApp => ({ name, status: 'running', replicas: 1, scale: true, sleep: true, previous: true, ...more })
const say = (apps: ExampleApp[]) => {
  const { look, change } = requests(apps)
  return [look, change].map((list) => list.map(({ text, app }) => [text.replace('requests.', ''), app].filter(Boolean).join(' ')))
}

test('without apps, only the questions that need none', () => {
  assert.deepEqual(say([]), [['broken', 'servers'], []])
})

test('the names are the ones of the person, and only an app that fails has a reason', () => {
  assert.deepEqual(say([app('web')]), [['memory', 'broken', 'logs web', 'servers'], ['deploy web', 'scale web', 'rollback web', 'sleep web']])
  assert.deepEqual(say([app('api', { status: 'failed', sleep: false }), app('web')]), [['memory', 'broken', 'why api', 'logs web', 'servers'], ['deploy web', 'scale api', 'rollback api', 'sleep web']])
})

test('nothing that the app cannot do', () => {
  const [, change] = say([app('files', { scale: false, sleep: false, previous: false }), app('big', { replicas: 3, sleep: false, previous: false })])
  assert.deepEqual(change, ['deploy files'])
})
