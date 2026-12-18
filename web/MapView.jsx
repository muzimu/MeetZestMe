import React, { useEffect, useMemo, useRef, useState } from 'react'
import { LocateFixed, Map as MapIcon, Navigation, Route } from 'lucide-react'
import { session } from './api.js'
import { Avatar, ModeIcon, avatarSrc, transportLabel } from './ui.jsx'

const routeColors = ['#ef704c', '#2a8a74', '#9970c4', '#dba332', '#3186b5', '#cf5f8d']

function parseLocation(value) {
  const [lng, lat] = String(value || '')
    .split(',')
    .map(Number)
  return Number.isFinite(lng) && Number.isFinite(lat) ? [lng, lat] : null
}
function parsePath(value) {
  return String(value || '')
    .split(';')
    .map((point) => parseLocation(point))
    .filter(Boolean)
}

const markerAnchor = 14

function rectsOverlap(first, second) {
  return (
    first.left < second.right &&
    first.right > second.left &&
    first.top < second.bottom &&
    first.bottom > second.top
  )
}

function layoutPersonMarkers(AMap, mapInstance, entries, container) {
  if (!entries.length) return
  const placed = []
  const mapWidth = container?.clientWidth || 0
  const mapHeight = container?.clientHeight || 0
  for (const entry of entries) {
    const point = mapInstance.lngLatToContainer(entry.position)
    if (!point) continue
    const anchorX = typeof point.getX === 'function' ? point.getX() : point.x
    const anchorY = typeof point.getY === 'function' ? point.getY() : point.y
    const width = entry.content.offsetWidth || 56
    const height = entry.content.offsetHeight || 28
    const stepY = height + 4
    const stepX = width + 4
    const candidates = [{ deltaX: 0, deltaY: 0 }]
    for (let ring = 1; ring <= entries.length; ring += 1) {
      candidates.push({ deltaX: 0, deltaY: ring * stepY })
      candidates.push({ deltaX: 0, deltaY: -ring * stepY })
    }
    for (let ring = 1; ring <= 2; ring += 1) {
      candidates.push({ deltaX: ring * stepX, deltaY: 0 })
      candidates.push({ deltaX: -ring * stepX, deltaY: 0 })
    }
    const buildRect = (candidate) => ({
      left: anchorX - markerAnchor + candidate.deltaX,
      top: anchorY - markerAnchor + candidate.deltaY,
      right: anchorX - markerAnchor + candidate.deltaX + width,
      bottom: anchorY - markerAnchor + candidate.deltaY + height,
    })
    const fitsInside = (rect) =>
      !mapWidth ||
      !mapHeight ||
      (rect.left >= 4 && rect.top >= 4 && rect.right <= mapWidth - 4 && rect.bottom <= mapHeight - 4)
    const isFree = (rect) => !placed.some((other) => rectsOverlap(rect, other))
    const chosen =
      candidates.find((candidate) => {
        const rect = buildRect(candidate)
        return fitsInside(rect) && isFree(rect)
      }) ||
      candidates.find((candidate) => isFree(buildRect(candidate))) ||
      candidates[candidates.length - 1]
    placed.push(buildRect(chosen))
    entry.marker.setOffset(
      new AMap.Pixel(-markerAnchor + chosen.deltaX, -markerAnchor + chosen.deltaY),
    )
  }
}

function SchematicMap({ event, candidate, selectedGuest }) {
  const guests = event.Guests || []
  const locatedGuests = guests.filter((guest) => parseLocation(guest.Place?.Location))
  const destinationLocation = candidate ? parseLocation(candidate.Place?.Location) : null
  const allPoints = [
    ...locatedGuests.map((guest) => parseLocation(guest.Place?.Location)),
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
  const project = (point) => ({
    x: 6 + ((point[0] - minX) / (maxX - minX)) * 88,
    y: 92 - ((point[1] - minY) / (maxY - minY)) * 84,
  })
  const destination = destinationLocation ? project(destinationLocation) : null
  const centerPoint = locatedGuests.length
    ? project([
        locatedGuests.reduce((sum, guest) => sum + parseLocation(guest.Place.Location)[0], 0) / locatedGuests.length,
        locatedGuests.reduce((sum, guest) => sum + parseLocation(guest.Place.Location)[1], 0) / locatedGuests.length,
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
        {locatedGuests.map((guest, index) => {
          const from = project(parseLocation(guest.Place.Location))
          const route = candidate?.Routes?.find((item) => item.User === guest.ID)
          const points = route?.Error ? [] : parsePath(route?.Path).map(project)
          const to = destination || centerPoint
          const curve =
            points.length > 1
              ? points.map((point, i) => `${i ? 'L' : 'M'} ${point.x * 8} ${point.y * 5.2}`).join(' ')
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
      {locatedGuests.map((guest, index) => {
        const point = project(parseLocation(guest.Place.Location))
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
              {candidate && <em>{route?.Error ? '暂无路线' : `${Math.round((route?.Seconds || 0) / 60)} 分钟`}</em>}
            </div>
          </div>
        )
      })}
      {destination && (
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

export default function MapView({ event, candidate, selectedGuest }) {
  const container = useRef(null)
  const map = useRef(null)
  const amap = useRef(null)
  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState(false)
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
    if (!ready || !map.current) return
    const AMap = amap.current
    const mapInstance = map.current
    mapInstance.clearMap()
    const overlays = []
    const people = []
    for (const [index, guest] of (event.Guests || []).entries()) {
      const position = parseLocation(guest.Place?.Location)
      if (!position) continue
      const content = document.createElement('div')
      content.className = `amap-person ${selectedGuest !== null && selectedGuest !== guest.ID ? 'dimmed' : ''}`
      content.style.setProperty('--route-color', routeColors[index % routeColors.length])
      content.innerHTML = `<img class="avatar avatar-photo" alt="" aria-hidden="true" /><span></span>`
      content.querySelector('img').src = avatarSrc(guest.Name, guest.ID, guest.Avatar)
      content.querySelector('span').textContent = guest.Name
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
        if (route.Error) continue
        const path = parsePath(route.Path)
        if (!path.length) continue
        overlays.push(
          new AMap.Polyline({
            path,
            strokeColor: routeColors[index % routeColors.length],
            strokeOpacity: selectedGuest === null || selectedGuest === route.User ? 0.86 : 0.15,
            strokeWeight: selectedGuest === route.User ? 7 : 4,
            lineJoin: 'round',
            showDir: false,
          }),
        )
      }
      if (destination) {
        const dest = document.createElement('div')
        dest.className = 'amap-destination'
        dest.innerHTML = `<span>★</span><div><b></b><small></small></div>`
        dest.querySelector('b').textContent = candidate.Place.Name
        dest.querySelector('small').textContent = candidate.Missing
          ? '部分路线缺失'
          : `平均 ${candidate.Mean.toFixed(1)} 分钟`
        overlays.push(
          new AMap.Marker({ position: destination, content: dest, offset: new AMap.Pixel(-18, -18), zIndex: 120 }),
        )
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
    if (!people.length) return
    const layoutMarkers = () => layoutPersonMarkers(AMap, mapInstance, people, container.current)
    layoutMarkers()
    mapInstance.on('zoomend', layoutMarkers)
    mapInstance.on('resize', layoutMarkers)
    return () => {
      mapInstance.off('zoomend', layoutMarkers)
      mapInstance.off('resize', layoutMarkers)
    }
  }, [ready, event.Guests, event.Result, candidate?.Place?.ID, selectedGuest])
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
        {(!ready || !hasMapLocations) && <SchematicMap event={event} candidate={candidate} selectedGuest={selectedGuest} />}
        {ready && hasMapLocations && (
          <div className="amap-overlay-credit">
            <MapIcon size={13} /> 高德地图 · 路线由高德导航 API 计算
          </div>
        )}
        {ready && event.Result?.Options && (
          <div className="map-route-note">
            <Route size={15} />
            <span>
              {event.Result.Options.traffic ? '交通中点' : '地理中点'} · {event.Guests.length} 位参与者
            </span>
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
