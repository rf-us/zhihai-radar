import test from 'node:test'
import assert from 'node:assert/strict'
import { progressFromDetail, progressFromFacts } from './flowProgress.ts'
import type { OpportunityDetail, Quote } from '../types.ts'

function detailWithCost(cost: number | null): OpportunityDetail {
  return {
    opportunity: {
      id: 7, name: 'x', category: '', created_at: '',
      scores: { demand: 80, pain: 60, trend: 50, competition: 20, cost, overall: 70, confidence: cost == null ? 0.8 : 1 },
      verdict: '需进一步验证',
    },
    evidence: [], reasons: null, degraded: false,
  }
}

const selectedQuote = { id: 1, selected: true } as Quote
const unselectedQuote = { id: 2, selected: false } as Quote

test('没有详情时全部不算完成', () => {
  const p = progressFromDetail(null, [selectedQuote])
  assert.deepEqual(p, { detail: false, cost: false, quote: false })
})

test('有详情但成本未测算：cost=false', () => {
  const p = progressFromDetail(detailWithCost(null), [])
  assert.equal(p.detail, true)
  assert.equal(p.cost, false)
})

test('成本已回写：cost=true', () => {
  const p = progressFromDetail(detailWithCost(72), [])
  assert.equal(p.cost, true)
})

test('报价列表里有选中项才算比价完成', () => {
  assert.equal(progressFromDetail(detailWithCost(72), [unselectedQuote]).quote, false)
  assert.equal(progressFromDetail(detailWithCost(72), [selectedQuote]).quote, true)
  assert.equal(progressFromDetail(detailWithCost(72), null).quote, false)
})

test('progressFromFacts 在无详情时强制清零，避免状态跳变', () => {
  assert.deepEqual(progressFromFacts({ detail: false, cost: true, quote: true }), {
    detail: false, cost: false, quote: false,
  })
  assert.deepEqual(progressFromFacts({ detail: true, cost: true, quote: true }), {
    detail: true, cost: true, quote: true,
  })
})

test('same facts produce same progress regardless of data source shape', () => {
  // 详情+报价 与 显式事实 两条路径，对同样事实必须给出一致结果。
  const fromDetail = progressFromDetail(detailWithCost(88), [selectedQuote])
  const fromFacts = progressFromFacts({ detail: true, cost: true, quote: true })
  assert.deepEqual(fromDetail, fromFacts)
})
