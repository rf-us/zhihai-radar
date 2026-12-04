/** 外部链接判断（无 DOM 依赖，便于单测）。 */
export function isExternalHttpUrl(href: string): boolean {
	return /^https?:\/\//i.test(href)
}
