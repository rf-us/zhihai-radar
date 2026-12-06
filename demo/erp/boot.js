import { loadReplay, installMock } from './mock.js'

const root = document.getElementById('root')
const status = document.getElementById('status')
const back = document.getElementById('back')
const diagnostic = document.getElementById('diagnostic')
const categoryId = new URLSearchParams(location.search).get('c')
const returnUrl = new URL(back.href)
if (categoryId) returnUrl.searchParams.set('c', categoryId)
back.href = returnUrl.href
const diagnosticUrl = new URL(diagnostic.href)
if (categoryId) diagnosticUrl.searchParams.set('c', categoryId)
diagnostic.href = diagnosticUrl.href

async function start() {
  const replay = await loadReplay(categoryId)
  window.__RADAR_ERP_TOKEN__ = installMock(replay)
  const { code, name } = replay.product

  try {
    await import('./assets/index-Cc-vCKm4.js')
  } finally {
    delete window.__RADAR_ERP_TOKEN__
  }

  status.textContent = `只读演示 · ${code} ${name}`
  root.inert = false
  root.classList.remove('demo-starting')
}

start().catch(() => {
  status.textContent = '暂时无法打开此品类的 RFERP 演示。'
  diagnostic.hidden = false
})
