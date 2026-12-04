/**
 * 外部链接交给系统浏览器打开。
 *
 * Wails 的 WebView 不处理 target="_blank"（官方 wails#2783 视为设计行为），
 * 证据链等外部链接点了没反应。桌面壳里 window.go.main.App.OpenExternal 可用时，
 * 统一拦截 http/https 点击；网页/静态 demo 没有该绑定，保持原生行为。
 */

import { isExternalHttpUrl } from './external-links-core'

type DesktopBridge = {
	go?: { main?: { App?: { OpenExternal?: (url: string) => Promise<void> } } }
}

export function installExternalLinkHandler(doc: Document = document, win: Window = window): void {
	doc.addEventListener('click', (event) => {
		const target = event.target as Element | null
		const anchor = target?.closest?.('a[href]') as HTMLAnchorElement | null
		if (!anchor) return
		const href = anchor.getAttribute('href') || ''
		if (!isExternalHttpUrl(href)) return
		const bridge = (win as unknown as DesktopBridge).go?.main?.App
		if (!bridge?.OpenExternal) return
		event.preventDefault()
		void bridge.OpenExternal(href).catch(() => {
			win.open(href, '_blank', 'noopener')
		})
	})
}
