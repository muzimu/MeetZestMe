import type { LucideIcon } from 'lucide-react'
import type { Place, Toast, Participant, Guest, SharedPlace, DialogProps, IntercityPreferences } from './types.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Bookmark,
  Bike,
  Building2,
  BusFront,
  Car,
  Check,
  ChevronDown,
  CircleAlert,
  Footprints,
  Home,
  LoaderCircle,
  MapPin,
  Search,
  TrainFront,
  Trash2,
  X,
  Zap,
} from 'lucide-react'
import { api, errorMessage } from './api.ts'
import { avatarURL } from './avatar.ts'

export function Logo({ light = false, compact = false }) {
  return (
    <div className={`logo ${light ? 'logo-light' : ''} ${compact ? 'logo-compact' : ''}`}>
      <span className="logo-mark" aria-hidden="true">
        <svg viewBox="0 0 40 40" fill="none">
          <path
            d="M20 3.5c-7.8 0-13.5 5.4-13.5 12.8 0 9.3 10.3 17.6 12.5 19.2a1.6 1.6 0 0 0 2 0c2.2-1.6 12.5-9.9 12.5-19.2C33.5 8.9 27.8 3.5 20 3.5Z"
            fill="currentColor"
          />
          <circle cx="20" cy="16.2" r="5.2" fill="#fff9ef" />
          <path d="M20 13v6.4M16.8 16.2h6.4" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" />
        </svg>
        <i />
      </span>
      {!compact && (
        <span className="logo-type">
          <b>碰个面</b>
          <small>MeetZestMe</small>
        </span>
      )}
    </div>
  )
}

const avatarTones = ['#f2a98f', '#a9cbb8', '#efc66f', '#aab9df', '#d6afcc', '#82c2bd', '#e1b48f']
export function avatarSrc(name = '友', id = 0, avatar = '') {
  if (avatar) return avatarURL(avatar)
  const seed = Math.abs(Number(id) || [...name].reduce((sum, char) => sum + char.charCodeAt(0), 0))
  return `/avatars/friend${seed % 8}.svg`
}
export function Avatar({
  name = '友',
  id = 0,
  size = '',
  avatar = '',
  photo,
  className = '',
}: {
  name?: string
  id?: number
  size?: string
  avatar?: string
  photo?: string
  className?: string
}) {
  const src = photo || avatarSrc(name, id, avatar)
  return <img className={`avatar avatar-photo ${size} ${className}`} src={src} alt="" aria-hidden="true" />
}

export function AvatarStack({ users = [], max = 4 }: { users?: Partial<Participant & Guest>[]; max?: number }) {
  const visible = users.slice(0, max)
  return (
    <span className="avatar-stack">
      {visible.map((user, index) => (
        <Avatar
          key={user.id || user.ID || index}
          name={user.name || user.Name}
          id={user.id || user.ID}
          avatar={user.avatar || user.Avatar}
        />
      ))}
      {users.length > max && <span className="avatar avatar-extra">+{users.length - max}</span>}
    </span>
  )
}

export function Button({
  children,
  variant = 'primary',
  size = '',
  icon: Icon,
  loading,
  className = '',
  type = 'button',
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: string
  size?: string
  icon?: LucideIcon
  loading?: boolean
}) {
  return (
    <button
      type={type}
      className={`btn btn-${variant} ${size ? `btn-${size}` : ''} ${className}`}
      disabled={loading || props.disabled}
      {...props}
    >
      {loading ? <LoaderCircle className="spin" size={17} /> : Icon ? <Icon size={17} /> : null}
      {children}
    </button>
  )
}

export function Modal({
  open,
  onClose,
  title,
  children,
  size = '',
}: {
  open: boolean
  onClose?: () => void
  title: string
  children: React.ReactNode
  size?: string
}) {
  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose?.()
    }
    document.addEventListener('keydown', onKey)
    document.body.classList.add('modal-open')
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.classList.remove('modal-open')
    }
  }, [open, onClose])
  if (!open) return null
  return (
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose?.()
      }}
    >
      <section
        className={`modal-card ${size ? `modal-${size}` : ''}`}
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <header className="modal-head">
          <div>
            {title && <h2>{title}</h2>}
          </div>
          <button className="icon-btn subtle" onClick={onClose} aria-label="关闭">
            <X size={20} />
          </button>
        </header>
        <div className="modal-body">{children}</div>
      </section>
    </div>
  )
}

export function Toasts({ items, dismiss }: { items: Toast[]; dismiss: (id: number) => void }) {
  return (
    <div className="toast-stack" aria-live="polite">
      {items.map((item) => (
        <div key={item.id} className={`toast toast-${item.type || 'success'}`}>
          <span>{item.type === 'error' ? <CircleAlert size={18} /> : <Check size={18} />}</span>
          <p>{item.message}</p>
          <button onClick={() => dismiss(item.id)} aria-label="关闭提示">
            <X size={15} />
          </button>
        </div>
      ))}
    </div>
  )
}

export function EmptyState({
  icon: Icon = MapPin,
  title,
  text,
  action,
}: {
  icon?: LucideIcon
  title: string
  text?: string
  action?: React.ReactNode
  children?: React.ReactNode
}) {
  return (
    <div className="empty">
      <span className="empty-icon">
        <Icon size={25} />
      </span>
      <h3>{title}</h3>
      {text && <p>{text}</p>}
      {action}
    </div>
  )
}

export function Spinner({ label = '正在准备…' }) {
  return (
    <div className="loading-panel">
      <LoaderCircle className="spin" size={25} />
      <span>{label}</span>
    </div>
  )
}

export function Field({
  label,
  hint,
  children,
  className = '',
}: {
  label: React.ReactNode
  hint?: React.ReactNode
  children: React.ReactNode
  className?: string
}) {
  return (
    <label className={`field ${className}`}>
      <span className="field-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      {children}
    </label>
  )
}

export function Select({ children, ...props }: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <span className="select-wrap">
      <select {...props}>{children}</select>
      <ChevronDown size={15} />
    </span>
  )
}

const modeOptions = [
  { value: 'transit', label: '公共交通', detail: '公交、地铁等公共交通', icon: BusFront },
  { value: 'driving', label: '驾车', detail: '实时路况', icon: Car },
  { value: 'bicycling', label: '骑行', detail: '骑行路线', icon: Bike },
  { value: 'walking', label: '步行', detail: '步行路线', icon: Footprints },
  { value: 'auto', label: '最快', detail: '自动比较', icon: Zap },
]
export const transportLabel = (mode: string) => modeOptions.find((item) => item.value === mode)?.label || '公共交通'
export function ModeIcon({ mode, size = 15 }: { mode: string; size?: number }) {
  const Icon = modeOptions.find((item) => item.value === mode)?.icon || BusFront
  return <Icon size={size} />
}

const intercityModes = [
  ['highspeed', '高铁动车'],
  ['train', '普通火车'],
  ['flight', '飞机'],
  ['coach', '客车大巴'],
] as const
const transferModes = [['transit', '公交地铁'], ['taxi', '打车']] as const

export function TransitPreferences({ place, onChange }: { place: Place; onChange: (place: Place) => void }) {
  if ((place.Mode || 'transit') !== 'transit') return null
  return (
    <label className="strategy-row">
      <span>市内公交偏好</span>
      <Select value={place.Strategy ?? 7} onChange={(event) => onChange({ ...place, Strategy: Number(event.target.value) })}>
        <option value="7">地铁优先</option>
        <option value="0">推荐方案</option>
        <option value="2">最少换乘</option>
        <option value="3">最少步行</option>
        <option value="5">不乘地铁</option>
        <option value="8">时间短</option>
      </Select>
    </label>
  )
}

export function IntercityFields({
  value,
  defaults,
  onChange,
}: {
  value: IntercityPreferences
  defaults?: IntercityPreferences
  onChange: (next: IntercityPreferences) => void
}) {
  return (
    <div className="intercity-preferences">
      <div className="mini-field">
        <span>跨城交通工具</span>
        <div className="mode-select-row" role="group" aria-label="跨城交通工具">
          {intercityModes.map(([mode, name]) => (
            <button
              type="button"
              key={mode}
              aria-pressed={(value.IntercityMode || defaults?.IntercityMode || 'highspeed') === mode}
              onClick={() => onChange({ ...value, IntercityMode: mode })}
            >
              {name}
            </button>
          ))}
        </div>
      </div>
      <div className="mini-field">
        <span>接驳方式</span>
        <div className="mode-select-row" role="group" aria-label="接驳方式">
          {transferModes.map(([mode, name]) => (
            <button
              type="button"
              key={mode}
              aria-pressed={(value.TransferMode || defaults?.TransferMode || 'transit') === mode}
              onClick={() => onChange({ ...value, TransferMode: mode })}
            >
              {name}
            </button>
          ))}
        </div>
      </div>
      {defaults && (value.IntercityMode || value.TransferMode) && (
        <button type="button" className="fold-btn" onClick={() => onChange({})}>
          恢复个人默认
        </button>
      )}
      <small>优先匹配高德返回的跨城方案，缺少首选时会标明替代路线。</small>
    </div>
  )
}

export const placeTitle = (place?: Place) => place?.Label || place?.Name || '未选择地点'
export const isActiveRole = (role: string) => role === 'member' || role === 'admin'
export const visibilityLabel = (value = '') =>
  ({ activity: '仅活动内可见', org: '组织内可见', public: '公开' })[value] || '仅活动内可见'
export function memberPlaceLabel(member: SharedPlace) {
  if (member?.place) return placeTitle(member.place)
  if (member?.has_place && member?.friend_place_visible === false) return '默认位置对好友隐藏'
  if (member?.has_place && member?.place_visibility === 'activity') return '位置仅活动内可见'
  if (member?.has_place) return '默认位置暂不可见'
  return '尚未设置默认位置'
}

export function PlacePicker({
  value,
  onChange,
  placeholder = '搜索小区、公司或地铁站…',
  compact = false,
  savedPlaces = [],
  savedTitle = '我的常用地点',
}: {
  value: Place | null
  onChange: (place: Place | null) => void
  placeholder?: string
  compact?: boolean
  savedPlaces?: Place[]
  savedTitle?: string
}) {
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<Place[]>([])
  const [searching, setSearching] = useState(false)
  const [open, setOpen] = useState(false)
  const [message, setMessage] = useState('')
  const seq = useRef(0)
  const saved = (savedPlaces || []).filter((item) => item?.Location)
  useEffect(() => {
    const q = query.trim()
    if (q.length < 2) {
      seq.current += 1
      setResults([])
      setMessage('')
      setSearching(false)
      setOpen(false)
      return
    }
    const handle = setTimeout(async () => {
      const marker = ++seq.current
      setSearching(true)
      setMessage('')
      try {
        const data = await api<Place[]>(`/api/map?q=${encodeURIComponent(q)}`)
        if (marker !== seq.current) return
        setResults(data || [])
        setOpen(true)
        if (!data?.length) setMessage('没有找到匹配地点，换个名称试试')
      } catch (error) {
        if (marker === seq.current) {
          setResults([])
          setMessage(errorMessage(error))
        }
      } finally {
        if (marker === seq.current) setSearching(false)
      }
    }, 320)
    return () => clearTimeout(handle)
  }, [query])
  const choose = (item: Place) => {
    const current: Partial<Place> = value || {}
    onChange({
      ...item,
      Mode: current.Mode || 'transit',
      Strategy: current.Strategy ?? 7,
      Label: current.Label || '',
    })
    setQuery('')
    setResults([])
    setOpen(false)
  }
  const chooseSaved = (item: Place) => {
    onChange({ ...item, Mode: item.Mode || 'transit', Strategy: item.Strategy ?? 7 })
    setQuery('')
    setResults([])
    setOpen(false)
  }
  return (
    <div className={`place-picker ${compact ? 'place-picker-compact' : ''}`}>
      {value?.Location && !query && (
        <div className="picked-place">
          <span className="pin-soft">
            <MapPin size={16} />
          </span>
          <div>
            <b>{value.Name}</b>
            <small>{value.Address}</small>
          </div>
          <button type="button" onClick={() => onChange(null)} aria-label="清除地点">
            <X size={16} />
          </button>
        </div>
      )}
      {saved.length > 0 && (
        <div className="saved-places">
          <span className="saved-places-head">
            <Bookmark size={12} />
            <b>{savedTitle}</b>
            <small>点击直接选用</small>
          </span>
          <div className="saved-places-list">
            {saved.map((item, index) => {
              const active = !!value?.Location && value.Location === item.Location
              return (
                <button
                  type="button"
                  key={`${item.ID || item.Location}-${index}`}
                  className={`saved-place-chip ${active ? 'active' : ''}`}
                  onClick={() => chooseSaved(item)}
                  title={`${item.Name}${item.Address ? ` · ${item.Address}` : ''}`}
                  aria-pressed={active}
                >
                  <MapPin size={12} />
                  <b>{item.Label || item.Name}</b>
                  {index === 0 && <em>默认</em>}
                  {active && <Check size={12} />}
                </button>
              )
            })}
          </div>
        </div>
      )}
      <div className="search-input">
        <Search size={17} />
        <input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onFocus={() => results.length && setOpen(true)}
          placeholder={value?.Location ? '更换地点…' : placeholder}
          aria-label={placeholder}
        />
        {searching && <LoaderCircle size={16} className="spin" />}
      </div>
      {open && results.length > 0 && (
        <div className="search-results">
          {results.map((item, index) => (
            <button type="button" key={`${item.ID}-${index}`} onClick={() => choose(item)}>
              <span className="pin-soft">
                <MapPin size={15} />
              </span>
              <span>
                <b>{item.Name}</b>
                <small>{item.Address}</small>
              </span>
            </button>
          ))}
          <small className="result-source">地点与路线由高德地图提供</small>
        </div>
      )}
      {message && <small className="inline-message">{message}</small>}
    </div>
  )
}

const placeLabels = [
  { label: '家', icon: Home },
  { label: '公司', icon: Building2 },
  { label: '地铁站', icon: TrainFront },
]

export function PlaceFields({
  place,
  onChange,
  onRemove,
  isDefault,
  onDefault,
  index,
}: {
  place: Place
  onChange: (place: Place) => void
  onRemove: () => void
  isDefault: boolean
  onDefault: () => void
  index: number
}) {
  const update = (patch: Partial<Place>) => onChange({ ...place, ...patch })
  const [expanded, setExpanded] = useState(!place.Location)
  return (
    <div className={`place-card ${isDefault ? 'place-default' : ''}`}>
      <div className="place-card-head">
        <div className="place-card-title">
          <span className="place-index">{index + 1}</span>
          <div>
            <b>
              {placeTitle(place)}
              {place.Label && place.Name && place.Label !== place.Name && <> · {place.Name}</>}
            </b>
            <small>
              {isDefault ? '默认出发地' : '常用地点'} · {transportLabel(place.Mode)}
            </small>
          </div>
        </div>
        <div className="place-card-actions">
          {!isDefault && place.Location && (
            <button type="button" className="text-btn" onClick={onDefault}>
              设为默认
            </button>
          )}
          <button type="button" className="icon-btn subtle tiny" onClick={onRemove} aria-label="删除地点">
            <Trash2 size={15} />
          </button>
        </div>
      </div>
      {expanded ? (
        <>
          <PlacePicker
            value={place}
            onChange={(next) => {
              if (!next) update({ ID: '', Name: '', Address: '', Location: '', City: '', CityCode: undefined })
              else onChange(next)
            }}
          />
          <div className="place-options">
            <div className="mini-field">
              <span>地点标签</span>
              <div className="place-label-row">
                <input
                  aria-label="地点标签"
                  value={place.Label || ''}
                  onChange={(event) => update({ Label: event.target.value.slice(0, 16) })}
                  placeholder="自定义标签"
                  maxLength={16}
                />
                <div className="mode-select-row" role="group" aria-label="预设地点标签">
                  {placeLabels.map(({ label, icon: Icon }) => {
                    const selected = place.Label === label
                    return (
                      <button
                        key={label}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => update({ Label: selected ? '' : label })}
                      >
                        <Icon size={15} />
                        {label}
                      </button>
                    )
                  })}
                </div>
              </div>
            </div>
            <div className="mini-field">
              <span>默认交通方式</span>
              <div className="mode-select-row">
                {modeOptions.map((item) => (
                  <button
                    type="button"
                    key={item.value}
                    className={place.Mode === item.value ? 'active' : ''}
                    onClick={() => update({ Mode: item.value, Strategy: place.Strategy ?? 7 })}
                    title={item.detail}
                  >
                    <item.icon size={15} />
                    <span>{item.label}</span>
                  </button>
                ))}
              </div>
            </div>
          </div>
          {place.Location && <TransitPreferences place={place} onChange={onChange} />}
          {place.Location && (
            <button type="button" className="fold-btn" onClick={() => setExpanded(false)}>
              收起设置
            </button>
          )}
        </>
      ) : (
        <button type="button" className="fold-btn" onClick={() => setExpanded(true)}>
          编辑地点与交通方式
        </button>
      )}
    </div>
  )
}

export function Confirm({
  open,
  title,
  text,
  confirmText = '确认',
  cancelText = '取消',
  danger = false,
  onConfirm,
  onClose,
  busy,
}: DialogProps & {
  title: string
  text: React.ReactNode
  confirmText?: string
  cancelText?: string
  danger?: boolean
  onConfirm: () => void
  busy?: boolean
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} size="small">
      <p className="confirm-text">{text}</p>
      <div className="modal-actions">
        <Button variant="ghost" onClick={onClose}>
          {cancelText}
        </Button>
        <Button variant={danger ? 'danger' : 'primary'} loading={busy} onClick={onConfirm}>
          {confirmText}
        </Button>
      </div>
    </Modal>
  )
}
