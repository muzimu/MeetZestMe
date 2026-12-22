import type { Candidate, EventDetail } from './types.ts'
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { LocateFixed, Map as MapIcon, Navigation } from 'lucide-react'
import { session } from './api.ts'
import { offsetLine, routeRuns, type Position, type RouteRun } from './routeLines.ts'
import { Avatar, ModeIcon, avatarSrc, transportLabel } from './ui.tsx'

type MapProps = { event: EventDetail; candidate?: Candidate; selectedGuest: number | null }
type Rect = { left: number; top: number; right: number; bottom: number }
type Pixel = { x: number; y: number; getX?: () => number; getY?: () => number }
type Marker = { setOffset: (offset: Pixel) => void }
type PersonMarker = { marker: Marker; content: HTMLElement; position: Position }
type Polyline = { setPath: (path: Position[]) => void }

interface MapInstance {
  getZoom(): number
  lngLatToContainer(position: Position): Pixel | null
  containerToLngLat(point: Pixel): { getLng(): number; getLat(): number }
  clearMap(): void
  destroy(): void
  add(overlays: object[]): void
  setFitView(overlays: object[], immediately: boolean, padding: number[], maxZoom: number): void
  setZoomAndCenter(zoom: number, center: Position): void
  setZoom(zoom: number): void
  on(event: string, handler: () => void): void
  off(event: string, handler: () => void): void
}

interface MapSDK {
  Map: new (
    container: HTMLElement,
    options: { zoom: number; resizeEnable: boolean; mapStyle: string; features: string[] },
  ) => MapInstance
  Marker: new (options: { position: Position; content: HTMLElement; offset: Pixel; zIndex?: number }) => Marker
  Pixel: new (x: number, y: number) => Pixel
  Polyline: new (options: {
    path: Position[]
    strokeColor: string
    strokeOpacity: number
    strokeWeight: number
    lineJoin: string
    showDir: boolean
  }) => Polyline
}

declare global {
  interface Window {
    AMap?: MapSDK
    _AMapSecurityConfig?: { serviceHost: string }
  }
}

declare module 'react' {
  interface CSSProperties {
    '--route-color'?: string
  }
}

const routeColors = ['#ef704c', '#2a8a74', '#9970c4', '#dba332', '#3186b5', '#cf5f8d']

function parseLocation(value?: string): Position | null {
  const [lng, lat] = String(value || '')
    .split(',')
    .map(Number)
  return Number.isFinite(lng) && Number.isFinite(lat) ? [lng, lat] : null
}
function parsePath(value?: string) {
  return String(value || '')
    .split(';')
    .map((point) => parseLocation(point))
    .filter((point) => point !== null)
}

function pointOf(map: MapInstance, position: Position) {
  const point = map.lngLatToContainer(position)
  if (!point) return null
  return { x: point.getX?.() ?? point.x, y: point.getY?.() ?? point.y }
}

function displayRun(AMap: MapSDK, map: MapInstance, { path, offset }: RouteRun): Position[] {
  if (!offset) return path
  const pixels: Position[] = []
  for (const position of path) {
    const point = pointOf(map, position)
    if (!point) return path
    pixels.push([point.x, point.y])
  }
  return offsetLine(pixels, offset).map(([x, y]) => {
    const point = map.containerToLngLat(new AMap.Pixel(x, y))
    return [point.getLng(), point.getLat()]
  })
}

const markerAnchor = 14
const destinationAnchor = 18
const markerGap = 4
const edgeRevealMargin = 32

function overlapArea(first: Rect, second: Rect) {
  const width = Math.min(first.right, second.right) - Math.max(first.left, second.left)
  const height = Math.min(first.bottom, second.bottom) - Math.max(first.top, second.top)
  return width > 0 && height > 0 ? width * height : 0
}

function isBetterRank(rank: number[], current: number[]) {
  if (rank[0] !== current[0]) return rank[0] < current[0]
  if (rank[1] !== current[1]) return rank[1] < current[1]
  if (Math.abs(rank[2] - current[2]) > 0.5) return rank[2] < current[2]
  return rank[3] < current[3] - 0.5
}

function markerSizeClass(zoom: number) {
  if (zoom < 9.5) return 'tiny'
  if (zoom < 11.5) return 'mini'
  if (zoom < 13.5) return 'compact'
  return ''
}

function layoutPersonMarkers(
  AMap: MapSDK,
  mapInstance: MapInstance,
  entries: PersonMarker[],
  destination: PersonMarker | null,
  container: HTMLElement | null,
) {
  if (!entries.length) return
  const zoom = typeof mapInstance.getZoom === 'function' ? mapInstance.getZoom() : 14
  const sizeClass = markerSizeClass(zoom)
  for (const entry of entries) {
    entry.content.classList.remove('compact', 'mini', 'tiny')
    if (sizeClass) entry.content.classList.add(sizeClass)
  }
  if (destination) {
    destination.content.classList.remove('compact', 'mini', 'tiny')
    if (sizeClass) destination.content.classList.add(sizeClass)
  }
  const placed: Rect[] = []
  if (destination) {
    const point = pointOf(mapInstance, destination.position)
    if (point) {
      const width = destination.content.offsetWidth || 150
      const height = destination.content.offsetHeight || 42
      const anchor = Math.max(10, Math.round(height / 2))
      destination.marker.setOffset(new AMap.Pixel(-anchor, -anchor))
      placed.push({
        left: point.x - anchor - markerGap,
        top: point.y - anchor - markerGap,
        right: point.x - anchor + width + markerGap,
        bottom: point.y - anchor + height + markerGap,
      })
    }
  }
  const mapWidth = container?.clientWidth || 0
  const mapHeight = container?.clientHeight || 0
  for (const entry of entries) {
    const point = pointOf(mapInstance, entry.position)
    if (!point) continue
    const width = entry.content.offsetWidth || 56
    const height = entry.content.offsetHeight || 28
    const anchor = Math.max(8, Math.round(height / 2))
    const overflowX = mapWidth ? Math.max(0, -point.x, point.x - mapWidth) : 0
    const overflowY = mapHeight ? Math.max(0, -point.y, point.y - mapHeight) : 0
    const offscreen = Math.hypot(overflowX, overflowY) > edgeRevealMargin
    entry.content.classList.toggle('offscreen', offscreen)
    if (offscreen) {
      entry.marker.setOffset(new AMap.Pixel(-anchor, -anchor))
      continue
    }
    const stepX = width + markerGap
    const stepY = height + markerGap
    const originX = point.x - anchor
    const originY = point.y - anchor
    const buildRect = (deltaX: number, deltaY: number) => ({
      left: originX + deltaX,
      top: originY + deltaY,
      right: originX + deltaX + width,
      bottom: originY + deltaY + height,
    })
    const fitsInside = (rect: Rect) =>
      !mapWidth ||
      !mapHeight ||
      (rect.left >= markerGap &&
        rect.top >= markerGap &&
        rect.right <= mapWidth - markerGap &&
        rect.bottom <= mapHeight - markerGap)
    const candidates = []
    for (let dy = -entries.length; dy <= entries.length; dy += 1) {
      for (let dx = -3; dx <= 3; dx += 1) {
        candidates.push({ deltaX: dx * stepX, deltaY: dy * stepY })
      }
    }
    for (const other of placed) {
      candidates.push({ deltaX: other.left - markerGap - (originX + width), deltaY: 0 })
      candidates.push({ deltaX: other.right + markerGap - originX, deltaY: 0 })
      candidates.push({ deltaX: 0, deltaY: other.top - markerGap - (originY + height) })
      candidates.push({ deltaX: 0, deltaY: other.bottom + markerGap - originY })
    }
    if (mapWidth && mapHeight) {
      candidates.push({ deltaX: mapWidth - markerGap - (originX + width), deltaY: 0 })
      candidates.push({ deltaX: markerGap - originX, deltaY: 0 })
      candidates.push({ deltaX: 0, deltaY: mapHeight - markerGap - (originY + height) })
      candidates.push({ deltaX: 0, deltaY: markerGap - originY })
    }
    let best = null
    for (const candidate of candidates) {
      const rect = buildRect(candidate.deltaX, candidate.deltaY)
      let overlap = 0
      for (const other of placed) overlap += overlapArea(rect, other)
      const distance = Math.hypot(candidate.deltaX, candidate.deltaY)
      const rank = [overlap > 0.5 ? 1 : 0, fitsInside(rect) ? 0 : 1, overlap, distance]
      if (!best || isBetterRank(rank, best.rank)) {
        best = { ...candidate, rect, rank }
      }
    }
    if (!best) continue
    placed.push(best.rect)
    entry.marker.setOffset(new AMap.Pixel(-anchor + best.deltaX, -anchor + best.deltaY))
  }
}

function SchematicMap({ event, candidate, selectedGuest, runs }: MapProps & { runs: RouteRun[][] }) {
  const guests = event.Guests || []
  const locatedGuests = guests.flatMap((guest) => {
    const position = parseLocation(guest.Place?.Location)
    return position ? [{ guest, position }] : []
  })
  const destinationLocation = candidate ? parseLocation(candidate.Place?.Location) : null
  const allPoints = [
    ...locatedGuests.map(({ position }) => position),
    ...(destinationLocation ? [destinationLocation] : []),
  ]
  if (!allPoints.length)
    return (
      <div className="map-empty">
        <span>
          <MapIcon size={30} />
        </span>
        <h3>地图正在等大家的位置</h3>
        <p>为参与人设置本次出发点后，这里会出现路线和会合地点。</p>
      </div>
    )
  let minX = Math.min(...allPoints.map((point) => point[0])),
    maxX = Math.max(...allPoints.map((point) => point[0]))
  let minY = Math.min(...allPoints.map((point) => point[1])),
    maxY = Math.max(...allPoints.map((point) => point[1]))
  const dx = Math.max(0.008, maxX - minX),
    dy = Math.max(0.008, maxY - minY)
  minX -= dx * 0.32
  maxX += dx * 0.32
  minY -= dy * 0.32
  maxY += dy * 0.32
  const project = (point: Position) => ({
    x: 6 + ((point[0] - minX) / (maxX - minX)) * 88,
    y: 92 - ((point[1] - minY) / (maxY - minY)) * 84,
  })
  const destination = destinationLocation ? project(destinationLocation) : null
  const centerPoint = locatedGuests.length
    ? project([
        locatedGuests.reduce((sum, { position }) => sum + position[0], 0) / locatedGuests.length,
        locatedGuests.reduce((sum, { position }) => sum + position[1], 0) / locatedGuests.length,
      ])
    : null
  return (
    <div className="schematic-map">
      <svg viewBox="0 0 800 520" preserveAspectRatio="xMidYMid slice">
        <defs>
          <pattern id="city-grid" width="64" height="64" patternUnits="userSpaceOnUse">
            <path d="M64 0H0V64" fill="none" stroke="#e9e4d8" strokeWidth="1" />
          </pattern>
        </defs>
        <rect width="800" height="520" fill="#f1ede2" />
        <rect width="800" height="520" fill="url(#city-grid)" />
        <path
          d="M-40 144c138-56 240 24 350-14s222-118 521-15"
          fill="none"
          stroke="#d9e8dd"
          strokeWidth="41"
          strokeLinecap="round"
        />
        <path
          d="M-40 144c138-56 240 24 350-14s222-118 521-15"
          fill="none"
          stroke="#f7fbf7"
          strokeWidth="21"
          strokeLinecap="round"
        />
        <g fill="#e2dfd1" opacity=".85">
          <rect x="56" y="322" width="92" height="58" rx="8" />
          <rect x="171" y="368" width="65" height="72" rx="8" />
          <rect x="653" y="328" width="86" height="67" rx="8" />
          <rect x="580" y="66" width="58" height="70" rx="8" />
          <rect x="256" y="55" width="80" height="42" rx="8" />
        </g>
        <g fill="none" stroke="#fffdf7" strokeWidth="11" strokeLinecap="round">
          <path d="M-20 295C163 230 279 276 411 220s226-80 410-28" />
          <path d="M128 545c-18-153 80-233 128-350S289 37 330-26" />
          <path d="M527 550c-42-125 28-217 36-337s25-162-20-241" />
        </g>
        {locatedGuests.map(({ guest, position }, index) => {
          const from = project(position)
          const routeIndex = candidate?.Routes?.findIndex((item) => item.User === guest.ID) ?? -1
          const points = (runs[routeIndex] || []).flatMap(({ path, offset }) => {
            const pixels = path.map((position): Position => {
              const point = project(position)
              return [point.x * 8, point.y * 5.2]
            })
            return offsetLine(pixels, offset)
          })
          if (event.Stale && points.length < 2) return null
          const to = destination || centerPoint || from
          const curve =
            points.length > 1
              ? points.map(([x, y], i) => `${i ? 'L' : 'M'} ${x} ${y}`).join(' ')
              : `M ${from.x * 8} ${from.y * 5.2} Q ${(from.x + to.x) * 4} ${(from.y + to.y) * 2.6 - 38} ${to.x * 8} ${to.y * 5.2}`
          return (
            <path
              key={guest.ID}
              d={curve}
              fill="none"
              stroke={routeColors[index % routeColors.length]}
              strokeWidth={candidate ? '4' : '3'}
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeDasharray={candidate ? 'none' : '4 9'}
              opacity={selectedGuest === null || selectedGuest === guest.ID ? '.9' : '.23'}
            />
          )
        })}
        {centerPoint && !destination && (
          <circle cx={centerPoint.x * 8} cy={centerPoint.y * 5.2} r="15" fill="#f36f4b" opacity=".18" />
        )}
      </svg>
      {locatedGuests.map(({ guest, position }, index) => {
        const point = project(position)
        const route = candidate?.Routes?.find((item) => item.User === guest.ID)
        return (
          <div
            key={guest.ID}
            className={`schema-marker schema-origin ${selectedGuest !== null && selectedGuest !== guest.ID ? 'dimmed' : ''}`}
            style={{
              left: `${point.x}%`,
              top: `${point.y}%`,
              '--route-color': routeColors[index % routeColors.length],
            }}
          >
            <Avatar name={guest.Name} id={guest.ID} avatar={guest.Avatar} />
            <div>
              <b>{guest.Name}</b>
              <small>{guest.Place?.Label || guest.Place?.Name}</small>
              {route && <em>{route.Error ? '暂无路线' : `${Math.round(route.Seconds / 60)} 分钟`}</em>}
            </div>
          </div>
        )
      })}
      {destination && candidate && (
        <div
          className="schema-marker schema-destination"
          style={{ left: `${destination.x}%`, top: `${destination.y}%` }}
        >
          <i>★</i>
          <div>
            <b>{candidate.Place.Name}</b>
            <small>{candidate.Missing ? '部分路线缺失' : `全员平均 ${candidate.Mean.toFixed(1)} 分钟`}</small>
          </div>
        </div>
      )}
      <span className="map-credit">
        <MapIcon size={13} /> 高德路线示意 · 路线点来自导航 API
      </span>
    </div>
  )
}

export default function MapView({ event, candidate, selectedGuest }: MapProps) {
  const container = useRef<HTMLDivElement | null>(null)
  const map = useRef<MapInstance | null>(null)
  const amap = useRef<MapSDK | null>(null)
  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState(false)
  const paths = useMemo(
    () => (candidate?.Routes || []).map((route) => (route.Error ? [] : parsePath(route.Path))),
    [candidate?.Routes],
  )
  const runs = useMemo(() => routeRuns(paths, selectedGuest === null ? 5 : 6.5), [paths, selectedGuest])
  useEffect(() => {
    let cancelled = false
    async function boot() {
      try {
        const warm = await fetch('/api/sdk', { headers: { Authorization: `Bearer ${session.token}` } })
        if (!warm.ok) throw new Error('map unavailable')
        warm.body?.cancel()
        if (cancelled) return
        window._AMapSecurityConfig = { serviceHost: `${window.location.origin}/_AMapService` }
        if (!window.AMap && !document.getElementById('mezm-amap')) {
          await new Promise((resolve, reject) => {
            const script = document.createElement('script')
            script.id = 'mezm-amap'
            script.src = '/api/sdk'
            script.async = true
            script.onload = resolve
            script.onerror = reject
            document.head.appendChild(script)
          })
        }
        if (!window.AMap) {
          const started = Date.now()
          while (!window.AMap && Date.now() - started < 7000) await new Promise((resolve) => setTimeout(resolve, 100))
        }
        if (cancelled || !window.AMap || !container.current) throw new Error('map sdk failed')
        amap.current = window.AMap
        map.current = new window.AMap.Map(container.current, {
          zoom: 12,
          resizeEnable: true,
          mapStyle: 'amap://styles/whitesmoke',
          features: ['bg', 'road', 'building'],
        })
        setReady(true)
      } catch {
        if (!cancelled) setFailed(true)
      }
    }
    boot()
    return () => {
      cancelled = true
      if (map.current) {
        map.current.destroy()
        map.current = null
      }
    }
  }, [])
  useEffect(() => {
    if (!ready || !map.current || !amap.current) return
    const AMap = amap.current
    const mapInstance = map.current
    mapInstance.clearMap()
    const overlays = []
    const people: PersonMarker[] = []
    const sharedLines: { line: Polyline; runs: RouteRun[] }[] = []
    let destinationOverlay: PersonMarker | null = null
    for (const [index, guest] of (event.Guests || []).entries()) {
      const position = parseLocation(guest.Place?.Location)
      if (!position) continue
      const content = document.createElement('div')
      content.className = `amap-person ${selectedGuest !== null && selectedGuest !== guest.ID ? 'dimmed' : ''}`
      content.style.setProperty('--route-color', routeColors[index % routeColors.length])
      content.innerHTML = `<img class="avatar avatar-photo" alt="" aria-hidden="true" /><span></span>`
      content.querySelector('img')!.src = avatarSrc(guest.Name, guest.ID, guest.Avatar)
      content.querySelector('span')!.textContent = guest.Name
      const marker = new AMap.Marker({
        position,
        content,
        offset: new AMap.Pixel(-markerAnchor, -markerAnchor),
      })
      people.push({ marker, content, position })
      overlays.push(marker)
    }
    if (candidate) {
      const destination = parseLocation(candidate.Place.Location)
      for (const [index, route] of (candidate.Routes || []).entries()) {
        const path = paths[index]
        if (!path.length) continue
        const line = new AMap.Polyline({
          path,
          strokeColor: routeColors[index % routeColors.length],
          strokeOpacity: selectedGuest === null || selectedGuest === route.User ? 0.86 : 0.15,
          strokeWeight: selectedGuest === route.User ? 7 : 4,
          lineJoin: 'round',
          showDir: false,
        })
        overlays.push(line)
        if (runs[index].some((run) => run.offset)) sharedLines.push({ line, runs: runs[index] })
      }
      if (destination) {
        const dest = document.createElement('div')
        dest.className = 'amap-destination'
        dest.innerHTML = `<span>★</span><div><b></b><small></small></div>`
        dest.querySelector('b')!.textContent = candidate.Place.Name
        dest.querySelector('small')!.textContent = candidate.Missing
          ? '部分路线缺失'
          : `平均 ${candidate.Mean.toFixed(1)} 分钟`
        const destMarker = new AMap.Marker({
          position: destination,
          content: dest,
          offset: new AMap.Pixel(-destinationAnchor, -destinationAnchor),
          zIndex: 120,
        })
        overlays.push(destMarker)
        destinationOverlay = { marker: destMarker, content: dest, position: destination }
      }
    }
    mapInstance.add(overlays)
    if (overlays.length) {
      mapInstance.setFitView(overlays, true, [70, 70, 70, 70], 14)
    } else {
      const origin = (event.Guests || []).map((guest) => parseLocation(guest.Place?.Location)).find(Boolean)
      if (origin) mapInstance.setZoomAndCenter(12, origin)
      else mapInstance.setZoom(11)
    }
    if (!people.length && !sharedLines.length) return
    let lastZoom: number | undefined
    const layout = () => {
      const zoom = mapInstance.getZoom()
      if (zoom !== lastZoom) {
        for (const shared of sharedLines) {
          shared.line.setPath(shared.runs.flatMap((run) => displayRun(AMap, mapInstance, run)))
        }
        lastZoom = zoom
      }
      layoutPersonMarkers(AMap, mapInstance, people, destinationOverlay, container.current)
    }
    let frame = 0
    const scheduleLayout = () => {
      if (frame) return
      frame = window.requestAnimationFrame(() => {
        frame = 0
        layout()
      })
    }
    layout()
    const layoutEvents = ['mapmove', 'moveend', 'zoomend', 'resize']
    for (const name of layoutEvents) mapInstance.on(name, scheduleLayout)
    return () => {
      if (frame) window.cancelAnimationFrame(frame)
      for (const name of layoutEvents) mapInstance.off(name, scheduleLayout)
    }
  }, [ready, event.Guests, event.Result, candidate?.Place?.ID, selectedGuest, paths, runs])
  const modes = useMemo(
    () => [...new Set((event.Guests || []).map((guest) => guest.Place?.Mode || 'transit'))],
    [event.Guests],
  )
  const hasMapLocations =
    (event.Guests || []).some((guest) => parseLocation(guest.Place?.Location)) ||
    Boolean(candidate && parseLocation(candidate.Place?.Location))
  return (
    <section className="map-panel">
      <div className="map-toolbar">
        <div className="map-title">
          <span>
            <LocateFixed size={15} />
          </span>
          <b>{candidate ? candidate.Place.Name : '大家的会合地图'}</b>
          {candidate && <small>{candidate.Place.Address}</small>}
        </div>
        <div className="map-mode-tags">
          {modes.map((mode) => (
            <span key={mode}>
              <ModeIcon mode={mode} size={13} />
              {transportLabel(mode)}
            </span>
          ))}
        </div>
      </div>
      <div className="map-stage">
        <div ref={container} className={`amap-container ${ready ? 'visible' : ''}`} aria-label="高德地图会合路线" />
        {(!ready || !hasMapLocations) && (
          <SchematicMap event={event} candidate={candidate} selectedGuest={selectedGuest} runs={runs} />
        )}
        {ready && hasMapLocations && (
          <div className="amap-overlay-credit">
            <MapIcon size={13} /> 高德地图 · 路线由高德导航 API 计算
          </div>
        )}
      </div>
      {event.Guests?.length > 0 && (
        <div className="map-legend">
          {(event.Guests || []).map((guest, index) => {
            const route = candidate?.Routes?.find((item) => item.User === guest.ID)
            return (
              <div
                key={guest.ID}
                className={route?.Error ? 'missing' : ''}
                style={{ '--route-color': routeColors[index % routeColors.length] }}
              >
                <Avatar name={guest.Name} id={guest.ID} avatar={guest.Avatar} />
                <span>
                  <b>{guest.Name}</b>
                  <small>{guest.Place?.Label || guest.Place?.Name}</small>
                </span>
                <em>
                  {route?.Error
                    ? '暂无路线'
                    : route
                      ? `${Math.round(route.Seconds / 60)} 分钟`
                      : transportLabel(guest.Place?.Mode)}
                </em>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
