# 第三方声明

本项目的第三方依赖与其许可：

| 组件 | 许可 | 用途 |
|---|---|---|
| modernc.org/sqlite | BSD-3-Clause | 纯 Go SQLite 驱动 |
| github.com/signintech/gopdf | MIT | PDF 生成 |
| PDF.js (pdfjs-dist) | Apache-2.0 | PDF 正文预览与目录定位，见 `web/public/pdfjs-license.txt` |
| github.com/wailsapp/wails/v2 | MIT | 桌面客户端壳 |
| Noto Sans SC（内嵌子集） | SIL OFL 1.1 | PDF 中文字体，见 `docs/FONT-LICENSE.txt` |
| 结巴中文分词词典（jieba `dict.txt`） | MIT | 报告高频词分词词表，见 `internal/report/assets/words.txt.gz`；由 `scripts/make_worddict.py` 生成 |

知乎开放平台接口由知乎提供，本项目只按其开放规则调用，不分发其内容。

RFERP 仅作为外部运行环境通过 HTTP API 被本产品调用；本仓库不包含也不修改其源码。
