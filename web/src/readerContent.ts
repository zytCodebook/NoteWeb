import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import go from 'highlight.js/lib/languages/go'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import python from 'highlight.js/lib/languages/python'
import typescript from 'highlight.js/lib/languages/typescript'

for (const [name, grammar] of Object.entries({ bash, go, javascript, json, python, typescript })) {
  hljs.registerLanguage(name, grammar)
}

const svgNamespace = 'http://www.w3.org/2000/svg'
const elements = new Set('svg g defs marker path rect circle ellipse line polyline polygon text tspan title desc'.split(' '))
const geometry = new Set('viewBox preserveAspectRatio x y x1 x2 y1 y2 dx dy cx cy r rx ry d points width height transform refX refY markerWidth markerHeight markerUnits orient text-anchor dominant-baseline alignment-baseline stroke-width stroke-dasharray stroke-linecap stroke-linejoin opacity'.split(' '))
const markerAttributes = new Set(['marker-start', 'marker-mid', 'marker-end'])
const svgIdentifier = /^[\w.:-]+$/
let nextDiagram = 0
let mermaidModule: Promise<typeof import('mermaid')['default']> | undefined

function mermaidEngine() {
  return mermaidModule ??= import('mermaid').then(({ default: api }) => {
    api.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      htmlLabels: false,
      suppressErrorRendering: true,
      logLevel: 'fatal',
      maxTextSize: 12000,
      maxEdges: 150,
    })
    return api
  })
}

function verifiedDiagram(markup: string, prefix: string): SVGElement {
  const source = new DOMParser().parseFromString(markup, 'image/svg+xml').documentElement
  if (source.namespaceURI !== svgNamespace || source.localName !== 'svg') throw new Error('Invalid diagram')

  function copy(node: Element): SVGElement | undefined {
    if (node.namespaceURI !== svgNamespace || !elements.has(node.localName)) return
    const result = document.createElementNS(svgNamespace, node.localName)
    for (const { localName, value, namespaceURI } of Array.from(node.attributes)) {
      if (namespaceURI) continue
      if (geometry.has(localName) && /^[a-zA-Z0-9,.%()+\-\s]+$/.test(value)) {
        result.setAttribute(localName, value)
      } else if (localName === 'class' && /^[\w\s-]+$/.test(value)) {
        result.setAttribute('class', value)
      } else if (localName === 'id' && svgIdentifier.test(value)) {
        result.id = prefix + '-' + value
      } else if (markerAttributes.has(localName)) {
        const marker = /^url\(#([\w.:-]+)\)$/.exec(value)
        if (marker) result.setAttribute(localName, 'url(#' + prefix + '-' + marker[1] + ')')
      } else if ((localName === 'fill' || localName === 'stroke') && /^(?:none|currentColor|#[a-f\d]{3,8})$/i.test(value)) {
        result.setAttribute(localName, value)
      }
    }
    for (const child of Array.from(node.childNodes)) {
      if (child.nodeType === Node.TEXT_NODE) {
        result.append(document.createTextNode(child.textContent ?? ''))
      } else if (child instanceof Element) {
        const verified = copy(child)
        if (verified) result.append(verified)
      }
    }
    return result
  }

  const result = copy(source)!
  result.removeAttribute('width')
  result.removeAttribute('height')
  result.setAttribute('role', 'img')
  result.setAttribute('aria-label', 'Mermaid 图表')
  return result
}

async function renderDiagram(block: HTMLElement, source: string) {
  const staging = document.createElement('div')
  staging.className = 'diagram-staging'
  const container = document.createElement('div')
  staging.append(container)
  const name = 'reader-diagram-' + (++nextDiagram)
  try {
    if (source.length > 12000 || !/^(?:flowchart|graph|sequenceDiagram)\b/.test(source.trimStart()) ||
        /%%\s*\{|@\{|<\s*[!\/a-z]|(?:\b(?:https?|data|javascript|file):|\burl\s*\()|(?:^|[;\n])\s*(?:click|links?|classDef|style)\b/i.test(source)) {
      throw new Error('Unsupported diagram')
    }
    const engine = await mermaidEngine()
    if (!block.isConnected) return
    document.body.append(staging)
    const rendered = await engine.render(name, source, container)
    const figure = document.createElement('figure')
    figure.className = 'reader-diagram'
    figure.append(verifiedDiagram(rendered.svg, name))
    if (block.isConnected) block.replaceWith(figure)
  } catch {
    if (!block.isConnected) return
    const message = document.createElement('p')
    message.className = 'diagram-fallback'
    message.textContent = '图表无法渲染，已显示 Mermaid 源码。'
    block.prepend(message)
  } finally {
    staging.remove()
  }
}

export async function decorateReader(article: HTMLElement) {
  const diagrams: Promise<void>[] = []
  for (const code of Array.from(article.querySelectorAll<HTMLElement>('pre:not(.markdown-inert-html) > code'))) {
    const pre = code.parentElement!
    if (pre.parentElement?.classList.contains('reader-code')) continue
    const source = code.textContent ?? ''
    const language = Array.from(code.classList).find(name => name.startsWith('language-'))?.slice(9).toLowerCase()
    const block = document.createElement('div')
    block.className = 'reader-code'
    const copy = document.createElement('button')
    copy.type = 'button'
    copy.textContent = '复制代码'
    copy.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(source)
        copy.textContent = '已复制'
      } catch {
        copy.textContent = '无法复制'
      }
    })
    pre.replaceWith(block)
    block.append(copy, pre)
    if (language === 'mermaid') {
      diagrams.push(renderDiagram(block, source))
    } else if (language && source.length <= 50000 && hljs.getLanguage(language)) {
      hljs.highlightElement(code)
    }
  }
  await Promise.all(diagrams)
}
