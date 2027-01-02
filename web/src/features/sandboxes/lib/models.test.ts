import { expect, test } from 'bun:test'
import { create } from '@bufbuild/protobuf'
import { SandboxModelBudgetSchema, SandboxModelSchema } from '../../../gen/v1/sandbox_pb'
import { blocker, decimal, lastDays, percent, short, wholeNumber } from './models'

test('the numbers that a person writes', () => {
  expect(['2000000', '2.000.000', '2,000,000', '2 000 000'].map(wholeNumber)).toEqual([2e6, 2e6, 2e6, 2e6])
  expect(['', '0', '-5', '1e6', 'x'].map(wholeNumber)).toEqual([null, null, null, null, null])
  expect(['3', '0.3', '0,3', ' 15 '].map(decimal)).toEqual([3, 0.3, 0.3, 15])
  expect(['', '-1', '1.2.3', 'x'].map(decimal)).toEqual([null, null, null, null])
  expect([short('en', 9999n), short('en', 1_250_000)]).toEqual(['9,999', '1.3M'])
})

test('two weeks have fourteen days, and today is the last one', () => {
  const days = lastDays(Date.UTC(2027, 0, 2, 23))
  expect([days.length, days[0], days[13]]).toEqual([14, '2026-12-20', '2027-01-02'])
})

test('what stops a model is the budget that comes back last', () => {
  const budget = (id: string, scope: string, used: number, resetsAt: number) => create(SandboxModelBudgetSchema, { id, scope, used, limit: 100, resetsAt: BigInt(resetsAt) })
  const model = create(SandboxModelSchema, { budgets: [budget('day', 'organization', 100, 1), budget('month', 'organization', 120, 9), budget('each', 'sandbox', 200, 99), budget('week', 'organization', 99.9, 50)] })
  expect(blocker(model)?.id).toBe('month')
  // 99.9 is not all of it.
  expect(percent(model.budgets[3])).toBe(99)
})
