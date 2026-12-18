const SVG_NS = 'http://www.w3.org/2000/svg'
const MAX_SVG_SOURCE_LENGTH = 200000
const MAX_SVG_LENGTH = 60000
const MAX_ELEMENTS = 1200
const MAX_DEPTH = 24

const TAG_NAMES = new Map([
  ['svg', 'svg'],
  ['g', 'g'],
  ['defs', 'defs'],
  ['clippath', 'clipPath'],
  ['mask', 'mask'],
  ['lineargradient', 'linearGradient'],
  ['radialgradient', 'radialGradient'],
  ['stop', 'stop'],
  ['circle', 'circle'],
  ['ellipse', 'ellipse'],
  ['rect', 'rect'],
  ['path', 'path'],
  ['polygon', 'polygon'],
  ['polyline', 'polyline'],
  ['line', 'line'],
  ['title', 'title'],
  ['desc', 'desc'],
])

const ATTR_NAMES = new Map([
  ['viewbox', 'viewBox'],
  ['width', 'width'],
  ['height', 'height'],
  ['fill', 'fill'],
  ['fill-opacity', 'fill-opacity'],
  ['fill-rule', 'fill-rule'],
  ['stroke', 'stroke'],
  ['stroke-width', 'stroke-width'],
  ['stroke-linecap', 'stroke-linecap'],
  ['stroke-linejoin', 'stroke-linejoin'],
  ['stroke-opacity', 'stroke-opacity'],
  ['stroke-dasharray', 'stroke-dasharray'],
  ['stroke-dashoffset', 'stroke-dashoffset'],
  ['stroke-miterlimit', 'stroke-miterlimit'],
  ['opacity', 'opacity'],
  ['transform', 'transform'],
  ['cx', 'cx'],
  ['cy', 'cy'],
  ['r', 'r'],
  ['rx', 'rx'],
  ['ry', 'ry'],
  ['x', 'x'],
  ['y', 'y'],
  ['x1', 'x1'],
  ['y1', 'y1'],
  ['x2', 'x2'],
  ['y2', 'y2'],
  ['d', 'd'],
  ['points', 'points'],
  ['offset', 'offset'],
  ['stop-color', 'stop-color'],
  ['stop-opacity', 'stop-opacity'],
  ['clip-path', 'clip-path'],
  ['clip-rule', 'clip-rule'],
  ['clippathunits', 'clipPathUnits'],
  ['mask', 'mask'],
  ['maskunits', 'maskUnits'],
  ['maskcontentunits', 'maskContentUnits'],
  ['id', 'id'],
  ['gradientunits', 'gradientUnits'],
  ['gradienttransform', 'gradientTransform'],
  ['spreadmethod', 'spreadMethod'],
  ['fx', 'fx'],
  ['fy', 'fy'],
  ['fr', 'fr'],
  ['style', 'style'],
])

function normalizeViewBox(raw) {
  const parts = String(raw).trim().split(/[\s,]+/)
  if (parts.length !== 4) return ''
  const values = parts.map((part) => Number(part))
  if (values.some((value) => !Number.isFinite(value) || Math.abs(value) > 10000)) return ''
  if (values[2] <= 0 || values[3] <= 0 || values[2] > 10000 || values[3] > 10000) return ''
  return values.map((value) => String(value)).join(' ')
}

function parseDimension(raw) {
  const value = String(raw).trim().toLowerCase().replace(/px$/, '')
  if (!/^-?(?:\d+\.?\d*|\.\d+)$/.test(value)) return 0
  const number = Number(value)
  return number > 0 && number <= 10000 ? number : 0
}

function sanitizeAttrValue(name, raw) {
  const value = String(raw ?? '').trim()
  if (!value) return null
  const limit = name === 'd' || name === 'points' ? 20000 : name === 'style' ? 500 : 1000
  if (value.length > limit || /[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(value)) return null
  if (name === 'viewBox') return normalizeViewBox(value)
  if (name === 'id') return /^[A-Za-z_][A-Za-z0-9_-]{0,64}$/.test(value) ? value : null
  if (name === 'style' && !/^[A-Za-z0-9#%.,()\s:;-]+$/.test(value)) return null
  const compact = value.toLowerCase().replace(/\s+/g, '')
  if (/javascript:|vbscript:|data:|@import|expression|behavior|-moz-binding|<|>/.test(compact)) return null
  if (compact.includes('url(') && !/^url\(\s*#[A-Za-z_][A-Za-z0-9_-]*\s*\)$/i.test(value)) return null
  return value
}

export function sanitizeAvatarSVG(raw) {
  if (typeof raw !== 'string') return ''
  const source = raw.trim()
  if (!source || source.length > MAX_SVG_SOURCE_LENGTH) return ''
  let parsed
  try {
    parsed = new DOMParser().parseFromString(source, 'image/svg+xml')
  } catch {
    return ''
  }
  if (!parsed || parsed.getElementsByTagName('parsererror').length) return ''
  const sourceRoot = parsed.documentElement
  if (!sourceRoot || String(sourceRoot.localName || '').toLowerCase() !== 'svg') return ''

  const state = { count: 0 }
  function cloneElement(sourceElement, tag, depth, isRoot) {
    if (depth > MAX_DEPTH || ++state.count > MAX_ELEMENTS) return null
    const element = document.createElementNS(SVG_NS, tag)
    let rootViewBox = ''
    let rootWidth = 0
    let rootHeight = 0
    for (const attr of Array.from(sourceElement.attributes || [])) {
      const rawName = attr.name.toLowerCase()
      if (rawName === 'xmlns' || rawName.startsWith('xmlns:')) continue
      const name = ATTR_NAMES.get(rawName)
      if (!name) continue
      const value = sanitizeAttrValue(name, attr.value)
      if (value === null) continue
      if (isRoot && name === 'viewBox') {
        rootViewBox = value
        continue
      }
      if (isRoot && name === 'width') {
        rootWidth = parseDimension(value)
        continue
      }
      if (isRoot && name === 'height') {
        rootHeight = parseDimension(value)
        continue
      }
      element.setAttribute(name, value)
    }
    if (isRoot) {
      if (!rootViewBox && rootWidth > 0 && rootHeight > 0) {
        rootViewBox = `0 0 ${rootWidth} ${rootHeight}`
      }
      element.setAttribute('viewBox', rootViewBox || '0 0 120 120')
      element.setAttribute('width', '120')
      element.setAttribute('height', '120')
    }
    for (const child of Array.from(sourceElement.childNodes || [])) {
      if (child.nodeType === 1) {
        const childTag = TAG_NAMES.get(String(child.localName || '').toLowerCase())
        if (!childTag || childTag === 'svg') continue
        const cloned = cloneElement(child, childTag, depth + 1, false)
        if (cloned) element.appendChild(cloned)
      } else if (child.nodeType === 3 && (tag === 'title' || tag === 'desc')) {
        const text = String(child.nodeValue || '').trim().slice(0, 160)
        if (text) element.appendChild(document.createTextNode(text))
      }
    }
    return element
  }

  const root = cloneElement(sourceRoot, 'svg', 0, true)
  if (!root) return ''
  let output = ''
  try {
    output = new XMLSerializer().serializeToString(root)
  } catch {
    return ''
  }
  if (!output || output.length > MAX_SVG_LENGTH) return ''
  return output
}

function normalizeSeed(raw) {
  const seed = String(raw ?? '')
    .replace(/[\u0000-\u001f\u007f]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/^["'`]+|["'`]+$/g, '')
  return [...seed].slice(0, 48).join('').trim()
}

function collectSeeds(value, out) {
  if (typeof value === 'string') {
    out.push(value)
  } else if (Array.isArray(value)) {
    for (const item of value) collectSeeds(item, out)
  } else if (value && typeof value === 'object' && 'seeds' in value) {
    collectSeeds(value.seeds, out)
  }
}

function stripCodeFences(text) {
  const start = text.indexOf('```')
  if (start < 0) return text
  let body = text
  const newline = body.indexOf('\n', start + 3)
  if (newline >= 0) body = body.slice(newline + 1)
  const end = body.lastIndexOf('```')
  if (end >= 0) body = body.slice(0, end)
  return body.trim()
}

export function parseAvatarSeeds(content) {
  const raw = String(content || '')
  if (!raw.trim()) return []
  const candidates = []
  const consider = (text) => {
    const trimmed = String(text || '').trim()
    if (!trimmed) return
    try {
      collectSeeds(JSON.parse(stripCodeFences(trimmed)), candidates)
    } catch {}
    try {
      collectSeeds(JSON.parse(trimmed), candidates)
    } catch {}
  }
  consider(raw)
  if (!candidates.length) {
    const clean = raw.replace(/```(?:json)?/gi, '')
    for (const line of clean.split(/\r?\n/)) {
      const match = line.match(/^\s*(?:[-*•·]|\d{1,2}[.)、])\s*(.+)$/)
      if (match) candidates.push(match[1])
    }
  }
  const seeds = []
  const seen = new Set()
  for (const candidate of candidates) {
    const seed = normalizeSeed(candidate)
    const key = seed.toLowerCase()
    if (!seed || seen.has(key)) continue
    seen.add(key)
    seeds.push(seed)
    if (seeds.length >= 6) break
  }
  return seeds
}

const avatarURLCache = new Map()

export function avatarURL(svg) {
  if (!svg) return ''
  const cached = avatarURLCache.get(svg)
  if (cached) return cached
  const url = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  if (avatarURLCache.size >= 120) {
    avatarURLCache.delete(avatarURLCache.keys().next().value)
  }
  avatarURLCache.set(svg, url)
  return url
}
