import { useEffect, useRef } from 'react'
import { getDocument, GlobalWorkerOptions, type PDFDocumentProxy } from 'pdfjs-dist'
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { EventBus, LinkTarget, PDFLinkService, PDFViewer } from 'pdfjs-dist/web/pdf_viewer.mjs'
import '../styles/report-preview.css'

GlobalWorkerOptions.workerSrc = workerUrl

export type PreviewChapter = { title: string; jump: () => void }
type Destination = { title: string; dest: string | unknown[] }

const legacyHeadings = new Set([
  '结论', '市场信号', '用户在说什么', '竞争与供给', '成本结构', '供应链',
  '风险与下一步', '合规与认证', '物流与包装', '售后与退换',
])

async function destinations(pdf: PDFDocumentProxy): Promise<Destination[]> {
  const outline = await pdf.getOutline()
  if (outline?.length) {
    return outline.flatMap(({ title, dest }) => dest ? [{ title, dest }] : [])
  }
  const chapters: Destination[] = []
  for (let index = 0; index < pdf.numPages; index++) {
    const page = await pdf.getPage(index + 1)
    const { items } = await page.getTextContent()
    for (const item of items) {
      if (!('str' in item)) continue
      const recordedHeading = Math.abs(item.height - 14) < 0.1 && /^[一二三四五六七八九十]+、/.test(item.str)
      const unbookmarkedHeading = Math.abs(item.height - 15) < 0.1 && legacyHeadings.has(item.str)
      if (!recordedHeading && !unbookmarkedHeading) continue
      chapters.push({ title: item.str, dest: [index, { name: 'XYZ' }, 0, item.transform[5] + 18, null] })
    }
  }
  return chapters
}

export default function ReportPreview({ bytes, onReady, onError }: {
  bytes: Uint8Array
  onReady: (chapters: PreviewChapter[]) => void
  onError: (message: string) => void
}) {
  const region = useRef<HTMLDivElement>(null)
  const container = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const host = container.current
    if (!host) return
    const controller = new AbortController()
    const { signal } = controller
    const eventBus = new EventBus()
    const linkService = new PDFLinkService({ eventBus, externalLinkTarget: LinkTarget.BLANK, ignoreDestinationZoom: true })
    const viewerOptions = { container: host, eventBus, linkService, removePageBorders: true, abortSignal: signal }
    const viewer = new PDFViewer(viewerOptions)
    linkService.setViewer(viewer)
    const fitWidth = () => { if (viewer.pagesCount) viewer.currentScaleValue = 'page-width' }
    const resize = new ResizeObserver(fitWidth)
    resize.observe(host)
    eventBus.on('pagesinit', fitWidth, { signal })
    const loading = getDocument({ data: bytes.slice(), useWasm: false })

    void loading.promise.then(async (pdf) => {
      if (signal.aborted) return
      linkService.setDocument(pdf)
      viewer.setDocument(pdf)
      const chapters = await destinations(pdf)
      await viewer.firstPagePromise
      if (signal.aborted) return
      onReady(chapters.map(({ title, dest }) => ({
        title,
        jump: () => {
          region.current?.scrollIntoView({ block: 'start' })
          void linkService.goToDestination(dest)
        },
      })))
    }).catch((err: unknown) => {
      if (!signal.aborted) onError(err instanceof Error ? err.message : '无法打开 PDF')
    })

    return () => {
      resize.disconnect()
      controller.abort()
      viewer.setDocument(null)
      linkService.setDocument(null)
      void loading.destroy()
    }
  }, [bytes, onReady, onError])

  return (
    <div ref={region} className="report-preview">
      <div ref={container} className="report-preview__scroll" role="region" aria-label="报告 PDF 正文" tabIndex={0}>
        <div className="pdfViewer" />
      </div>
    </div>
  )
}
