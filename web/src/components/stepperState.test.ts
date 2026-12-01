import test from 'node:test'
import assert from 'node:assert/strict'
import { STAGES, stageState } from './stepperState.ts'

// 回归：当前阶段永远高亮，哪怕同时满足了完成条件。
test('current stage wins over completion flags', () => {
	assert.equal(stageState('cost', { current: 'cost', costDone: true }), 'current')
	assert.equal(stageState('decide', { current: 'decide', adopted: true }), 'current')
})

// 回归：验证/测算完成只看 costDone。
test('validate and cost follow costDone', () => {
	const facts = { current: 'supply' as const }
	assert.equal(stageState('validate', { ...facts, costDone: true }), 'done')
	assert.equal(stageState('cost', { ...facts, costDone: true }), 'done')
	assert.equal(stageState('validate', { ...facts, costDone: false }), 'todo')
	assert.equal(stageState('cost', { ...facts }), 'todo')
})

// 回归：比价完成只看 supplyDone。
test('supply follows supplyDone', () => {
	assert.equal(stageState('supply', { current: 'decide', supplyDone: true }), 'done')
	assert.equal(stageState('supply', { current: 'decide', supplyDone: false }), 'todo')
	assert.equal(stageState('supply', { current: 'decide' }), 'todo')
})

// 回归：决策完成只认 adopted，拿不到就保持 todo。
test('decide follows adopted only', () => {
	assert.equal(stageState('decide', { current: 'supply', adopted: true }), 'done')
	assert.equal(stageState('decide', { current: 'supply', adopted: false }), 'todo')
	assert.equal(stageState('decide', { current: 'supply' }), 'todo')
})

// 回归：阶段顺序固定为 验证→测算→比价→决策，编号从 2 起。
test('stage order and numbering', () => {
	assert.deepEqual(STAGES.map((s) => s.key), ['validate', 'cost', 'supply', 'decide'])
	assert.deepEqual(STAGES.map((s) => s.num), ['2', '3', '4', '5'])
	for (const stage of STAGES) {
		assert.ok(stage.label.length > 0, '每个阶段都要有标签')
		assert.ok(stage.hint.length > 0, '每个阶段都要有说明')
	}
})

// 回归：未知事实不应把后续阶段提前标完成。
test('unknown facts never fabricate completion', () => {
	const states = STAGES.map((s) => stageState(s.key, { current: 'validate' }))
	assert.deepEqual(states, ['current', 'todo', 'todo', 'todo'])
})
