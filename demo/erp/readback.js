export async function showReadback(categoryId) {
  const status = document.getElementById('status')
  const back = document.getElementById('back')

  try {
    const response = await fetch('../data/replay.json')
    if (!response.ok) throw new Error('Replay data unavailable')
    const { categories } = await response.json()
    const category = categoryId === null
      ? categories[0]
      : categories.find((entry) => entry.id === categoryId)
    const receipt = category?.adopt_result
    const product = category?.adopt_preview
    if (!product?.code || receipt?.status !== 'ok') {
      status.textContent = '未找到此品类的模拟导入回执。请返回知海雷达查看对应案例。'
      return
    }

    const opportunity = category.detail.opportunity
    const bom = (category.cost?.cost ?? category.cost)?.bom ?? []
    if (bom.length !== receipt.bom_created) throw new Error('Replay BOM does not match receipt')

    const returnUrl = new URL(back.href)
    returnUrl.searchParams.set('c', category.id)
    back.href = returnUrl.href
    document.title = `${product.code} ${product.name} · RFERP 演示`
    document.getElementById('product-name').textContent = product.name
    document.getElementById('product-code').textContent = product.code
    document.getElementById('product-category').textContent = opportunity.category || '—'
    document.getElementById('product-unit').textContent = product.unit || '—'
    document.getElementById('bom-count').textContent = `${bom.length} 行`

    const rows = document.getElementById('bom-rows')
    for (const part of bom) {
      const row = rows.insertRow()
      for (const value of [part.part_name, part.qty, `${part.loss_rate}%`]) {
        row.insertCell().textContent = value
      }
    }

    rows.closest('table').hidden = bom.length === 0
    document.getElementById('empty-bom').hidden = bom.length > 0
    document.getElementById('readback').hidden = false
    status.hidden = true
  } catch {
    status.textContent = '暂时无法读取模拟导入数据。请刷新页面重试。'
  }
}
