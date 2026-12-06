import test from 'node:test'
import assert from 'node:assert/strict'
import { STAGES, stageState } from './stepperState.ts'

test('empty dialogue keeps the four opportunity stages unavailable', () => {
  const states = STAGES.map(({ key }) => stageState(key, { current: 'dialogue' }))
  assert.deepEqual(states, [
    { current: true, complete: false, reachable: true },
    ...Array(4).fill({ current: false, complete: false, reachable: false }),
  ])
})

test('analysis independently completes dialogue and validation', () => {
  const facts = { current: 'validate' as const, analyzed: true }
  assert.deepEqual(stageState('validate', facts), { current: true, complete: true, reachable: true })
  assert.equal(stageState('dialogue', facts).complete, true)
  assert.deepEqual(stageState('cost', facts), { current: false, complete: false, reachable: true })
})

test('saved costs and selected quotes only affect completion', () => {
  const facts = { current: 'cost' as const, analyzed: true, costDone: true, supplyDone: true }
  assert.equal(stageState('cost', facts).complete, true)
  assert.equal(stageState('supply', facts).complete, true)
  assert.deepEqual(stageState('decide', facts), { current: false, complete: false, reachable: true })
  assert.equal(stageState('decide', { ...facts, adopted: true }).complete, true)
})

test('an existing opportunity can open comparison and reports before saving cost or quotes', () => {
  const facts = { current: 'decide' as const, analyzed: true, costDone: false, supplyDone: false }
  assert.deepEqual(stageState('supply', facts), { current: false, complete: false, reachable: true })
  assert.deepEqual(stageState('decide', facts), { current: true, complete: false, reachable: true })
})
