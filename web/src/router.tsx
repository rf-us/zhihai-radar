import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type MouseEvent,
  type ReactNode,
} from 'react'

// 很小的 history 路由:只覆盖本项目的三条业务路由与登录页,
// 不引入第三方路由库。刷新不 404 由服务端的 SPA 回退负责(见 internal/httpapi/static.go)。
//
// 例外:纯静态回放站(GitHub Pages)没有服务端回退,由 demo/replay.js 在启动前
// 设置 __RADAR_HASH_ROUTER__,改用 hash 路由——刷新、直链、分享都不会 404。

export const HASH_MODE =
  typeof window !== 'undefined' &&
  (window as { __RADAR_HASH_ROUTER__?: boolean }).__RADAR_HASH_ROUTER__ === true

export type Location = { pathname: string; search: string }

type RouterValue = {
  location: Location
  navigate: (to: string, opts?: { replace?: boolean }) => void
}

const RouterContext = createContext<RouterValue | null>(null)

function readLocation(): Location {
  if (HASH_MODE) {
    const raw = window.location.hash.replace(/^#/, '')
    const [path, search = ''] = raw.split('?')
    return { pathname: path || '/', search: search ? `?${search}` : '' }
  }
  return { pathname: window.location.pathname, search: window.location.search }
}

export function RouterProvider({ children }: { children: ReactNode }) {
  const [location, setLocation] = useState<Location>(readLocation)

  useEffect(() => {
    const onPop = () => setLocation(readLocation())
    const event = HASH_MODE ? 'hashchange' : 'popstate'
    window.addEventListener(event, onPop)
    return () => window.removeEventListener(event, onPop)
  }, [])

  const navigate = useCallback((to: string, opts?: { replace?: boolean }) => {
    const target = HASH_MODE ? `#${to}` : to
    if (opts?.replace) window.history.replaceState(null, '', target)
    else window.history.pushState(null, '', target)
    setLocation(readLocation())
  }, [])

  const value = useMemo<RouterValue>(() => ({ location, navigate }), [location, navigate])
  return <RouterContext.Provider value={value}>{children}</RouterContext.Provider>
}

export function useRouter(): RouterValue {
  const ctx = useContext(RouterContext)
  if (!ctx) throw new Error('useRouter must be used inside <RouterProvider>')
  return ctx
}

export function useQuery(name: string): string | null {
  const { location } = useRouter()
  return new URLSearchParams(location.search).get(name)
}

export function Link({
  to,
  className,
  children,
}: {
  to: string
  className?: string
  children: ReactNode
}) {
  const { navigate } = useRouter()
  return (
    <a
      href={HASH_MODE ? `#${to}` : to}
      className={className}
      onClick={(e: MouseEvent<HTMLAnchorElement>) => {
        // 保留浏览器默认行为(新标签页、下载等),其余交给客户端路由。
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        navigate(to)
      }}
    >
      {children}
    </a>
  )
}
