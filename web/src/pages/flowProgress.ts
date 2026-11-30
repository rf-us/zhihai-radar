import type { OpportunityDetail, Quote } from '../types'

// #27 阶段完成状态的唯一推导入口。
//
// 四个业务页（验证卡/成本/比价/报告）都调用这里，避免各页各写一套判断
// 导致同一个机会在不同页面显示不同的进度。规则只认后端事实：
//   - 识别/验证：机会详情读到了；
//   - 测算：scores.cost 非空（不是本地草稿，也不是"已保存"的临时状态）；
//   - 比价：存在 selected 的报价；
//   - 采纳：前端没有可靠数据源，不标完成（不确定就不骗人）。

export type FlowProgress = {
  detail: boolean
  cost: boolean
  quote: boolean
}

/** 从机会详情推导进度；detail 为空表示还没读到机会。 */
export function progressFromDetail(detail: OpportunityDetail | null | undefined, quotes?: Quote[] | null): FlowProgress {
  const hasDetail = !!detail
  return {
    detail: hasDetail,
    cost: hasDetail && detail!.opportunity.scores.cost != null,
    quote: hasDetail && (quotes ?? []).some((q) => q.selected),
  }
}

/** 只关心成本事实（成本页/报告页已有详情时可用）。 */
export function progressFromFacts(facts: { detail: boolean; cost: boolean; quote?: boolean }): FlowProgress {
  return {
    detail: facts.detail,
    cost: facts.detail && facts.cost,
    quote: facts.detail && !!facts.quote,
  }
}
