import { loadReplay, installMock } from './mock.js'

const root = document.getElementById('root')
const status = document.getElementById('status')
const back = document.getElementById('back')
const categoryId = new URLSearchParams(location.search).get('c')
const returnUrl = new URL(back.href)
if (categoryId) returnUrl.searchParams.set('c', categoryId)
back.href = returnUrl.href

async function start() {
  const replay = await loadReplay(categoryId)
  installMock(replay)
  const { code, name } = replay.product

  await new Promise((resolve, reject) => {
    let loginSubmitted = false
    const observer = new MutationObserver(() => {
      if (root.querySelector('nav') && loginSubmitted) {
        finish(resolve)
        return
      }
      if (loginSubmitted) return
      const form = root.querySelector('form')
      const submit = form?.querySelector('button[type="submit"]:enabled')
      if (submit && form.textContent.includes(replay.session.username) && !form.querySelector('input[type="password"]')) {
        loginSubmitted = true
        form.requestSubmit(submit)
      }
    })
    const timer = setTimeout(() => finish(reject), 10000)
    function finish(settle) {
      observer.disconnect()
      clearTimeout(timer)
      settle()
    }
    observer.observe(root, { childList: true, subtree: true, attributes: true })
    import('./assets/index-CjWsqisC.js').catch(() => finish(reject))
  })

  status.textContent = `只读演示 · ${code} ${name}。在「BOM」中搜索 ${code} 并选中产品。`
  root.inert = false
  root.classList.remove('demo-starting')
}

start().catch(() => {
  status.textContent = '暂时无法打开此品类的 RFERP 演示。请刷新重试，或返回知海雷达。'
})
