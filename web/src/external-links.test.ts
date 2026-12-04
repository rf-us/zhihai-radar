import test from 'node:test'
import assert from 'node:assert/strict'
import { isExternalHttpUrl } from './external-links-core.ts'

// 回归：桌面壳只把 http/https 交给系统浏览器，避免 file:// 等被带进浏览器。
test('http and https links are intercepted', () => {
	assert.equal(isExternalHttpUrl('https://www.zhihu.com/question/1/answer/2'), true)
	assert.equal(isExternalHttpUrl('http://example.com/a'), true)
	assert.equal(isExternalHttpUrl('HTTPS://EXAMPLE.COM'), true)
})

// 回归：站内链接、锚点与其它 scheme 保持原生行为（不拦截）。
test('site-relative and non-http links are left alone', () => {
	assert.equal(isExternalHttpUrl('/opportunity/4'), false)
	assert.equal(isExternalHttpUrl('./report.pdf'), false)
	assert.equal(isExternalHttpUrl('#/'), false)
	assert.equal(isExternalHttpUrl('mailto:a@b.c'), false)
	assert.equal(isExternalHttpUrl('javascript:alert(1)'), false)
	assert.equal(isExternalHttpUrl(''), false)
})
