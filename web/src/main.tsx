import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
import { installExternalLinkHandler } from './external-links'
import './styles/tokens.css'
import './styles/app.css'

// 桌面壳（Wails WebView）不处理 target="_blank"：统一把外部链接交给系统浏览器。
installExternalLinkHandler()

const root = document.getElementById('root')
if (!root) throw new Error('#root not found in index.html')

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
