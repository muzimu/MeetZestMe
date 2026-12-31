import type {
  PageProps,
  Navigate,
  Place,
  Guest,
  IntercityPreferences,
  Participant,
  Candidate,
  Route as TravelRoute,
  Plan,
  ChatTurn,
  DialogProps,
  EventDetail,
  SearchOptions,
  ManualOptions,
} from './types.ts'
import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft,
  Bot,
  CalendarDays,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  CircleAlert,
  Clock3,
  Ellipsis,
  Info,
  Layers,
  LoaderCircle,
  LockKeyhole,
  MapPin,
  MessageCircle,
  Plus,
  RefreshCw,
  Route,
  Search,
  Send,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Square,
  Star,
  Trash2,
  TriangleAlert,
  UserPlus,
  Users,
  Wand2,
  X,
} from 'lucide-react'
import { api, ApiError, type ChatPacket, defaultCandidateCount, defaultSort, errorMessage, multipleCities, quickChatIntent, requestFollowups, session, streamLocalChat, streamPlatformChat, syncLocalChat } from './api.ts'
import MapView from './MapView.tsx'
import { eventOrganizationLabel, EventVisibilityBadge, EventVisibilityModal, formatDate, formatPlanTime } from './Events.tsx'
import {
  Avatar,
  AvatarStack,
  Button,
  Confirm,
  EmptyState,
  Field,
  IntercityFields,
  isActiveRole,
  memberPlaceLabel,
  Modal,
  ModeIcon,
  placeTitle,
  PlacePicker,
  Select,
  Spinner,
  TransitPreferences,
  transportLabel,
} from './ui.tsx'

const sortOptions = [
  { value: 'mean', title: '平均最快', subtitle: '大家平均用时最少', tip: '按所有参与者的平均到达时间从短到长排序' },
  {
    value: 'variance',
    title: '最均衡',
    subtitle: '所有人用时最接近',
    tip: '按总体用时方差从小到大排序，方差单位是分钟²',
  },
  { value: 'rating', title: '口碑优先', subtitle: '高分地点更靠前', tip: '先比较评分，评分相同时比较平均用时' },
  {
    value: 'balanced',
    title: '最远优先',
    subtitle: '先照顾跑得最远的人',
    tip: '先比较用时最远的成员，再比较平均用时、评分和方差；不把评分与分钟硬相加',
  },
]
const defaultOptions: SearchOptions = {
  keyword: '',
  count: defaultCandidateCount,
  sort: defaultSort,
  minRating: 0,
  minRatingExclusive: false,
  minCost: 0,
  minCostExclusive: false,
  maxCost: 0,
  maxCostExclusive: false,
  traffic: true,
  departure: '',
  reuse: false,
}
const fallbackPresets = {
  KTV: '找适合大家欢唱的 KTV',
  羽毛球: '找室内羽毛球馆',
  汤泉: '找适合朋友放松的汤泉',
  自助餐: '找适合聚会的自助餐厅',
  江西菜: '找评分好的江西菜馆',
  电影院: '找方便大家集合的电影院',
}
const categoryIcons: Record<string, string> = {
  KTV: '🎤',
  羽毛球: '🏸',
  汤泉: '♨️',
  自助餐: '🍱',
  江西菜: '🌶️',
  电影院: '🎬',
}

function normalizeOptions(raw: Partial<SearchOptions>) {
  if (!raw) return { ...defaultOptions }
  return {
    ...defaultOptions,
    ...raw,
    keyword: raw.keyword || '',
    count: Math.max(defaultCandidateCount, raw.count || 0),
    sort: raw.sort || defaultSort,
    minRating: raw.minRating || 0,
    minRatingExclusive: !!raw.minRatingExclusive && Number(raw.minRating) > 0,
    minCost: raw.minCost || 0,
    minCostExclusive: !!raw.minCostExclusive && Number(raw.minCost) > 0,
    maxCost: raw.maxCost || 0,
    maxCostExclusive: !!raw.maxCostExclusive && Number(raw.maxCost) > 0,
    traffic: !!raw.traffic,
    departure: raw.departure || '',
    reuse: false,
  }
}

function ratingLabel(value: number | undefined, exclusive = false) {
  if (!(Number(value) > 0)) return ''
  return `评分 ${exclusive ? '>' : '≥'} ${value}`
}

function budgetLabel(
  minimum: number | undefined,
  maximum: number | undefined,
  minimumExclusive = false,
  maximumExclusive = false,
) {
  const min = Number(minimum) || 0
  const max = Number(maximum) || 0
  if (min > 0 && max > 0) {
    if (!minimumExclusive && !maximumExclusive) return `人均 ¥${min}–${max}`
    return `人均 ${minimumExclusive ? '>' : '≥'} ¥${min}、${maximumExclusive ? '<' : '≤'} ¥${max}`
  }
  if (max > 0) return `人均 ${maximumExclusive ? '<' : '≤'} ¥${max}`
  if (min > 0) return `人均 ${minimumExclusive ? '>' : '≥'} ¥${min}`
  return ''
}
function transportName(mode: string) {
  return transportLabel(mode)
}

function ModeChooser({ place, onChange }: { place: Place; onChange: (place: Place) => void }) {
  const modes = [
    ['transit', '公共交通'],
    ['driving', '驾车'],
    ['bicycling', '骑行'],
    ['walking', '步行'],
    ['auto', '最快'],
  ]
  return (
    <div className="mode-choice">
      <div className="mode-choice-row">
        {modes.map(([value, label]) => (
          <button
            type="button"
            key={value}
            className={(place.Mode || 'transit') === value ? 'active' : ''}
            onClick={() => onChange({ ...place, Mode: value, Strategy: place.Strategy ?? 7 })}
          >
            <ModeIcon mode={value} size={15} />
            {label}
          </button>
        ))}
      </div>
      <TransitPreferences place={place} onChange={onChange} />
    </div>
  )
}

function GuestManager({
  open,
  onClose,
  event,
  state,
  notify,
  onChanged,
  refresh,
}: PageProps & DialogProps & { event: EventDetail; onChanged: () => void }) {
  const [chosen, setChosen] = useState<Record<number, Place>>({})
  const [overrides, setOverrides] = useState<Record<number, IntercityPreferences>>({})
  const crossCity = multipleCities(event.Guests.map((guest) => chosen[guest.ID] ?? guest.Place))
  const showIntercity = (place: Place) =>
    crossCity && (!place.Mode || place.Mode === 'transit' || place.Mode === 'auto') && place.Strategy !== 6
  const [saving, setSaving] = useState(false)
  const [addOpen, setAddOpen] = useState(false)
  const [defaultPrompt, setDefaultPrompt] = useState<Place | null>(null)
  const [defaultSaving, setDefaultSaving] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<Guest | null>(null)
  const org = state.orgs.find((item) => item.id === event.Org)
  const savedPlacesOf = (id: number) =>
    (state.users.find((user) => user.id === id)?.places || []).filter((item) => item?.Location)
  const candidates =
    org?.members?.filter(
      (member) => isActiveRole(member.role) && !event.Guests.some((guest) => guest.ID === member.id),
    ) || []
  const canAdd = event.Org > 0 && (state.admin || event.Owner === state.uid)
  useEffect(() => {
    if (open) {
      setChosen(Object.fromEntries(event.Guests.map((guest) => [guest.ID, { ...guest.Place }])))
      setOverrides({})
      setAddOpen(false)
    }
  }, [open, event.Revision])
  function updatePlace(id: number, place: Place) {
    setChosen((previous) => ({ ...previous, [id]: place }))
  }
  async function saveGuest(id: number) {
    const place = chosen[id]
    if (!place?.Location) {
      notify('请先从高德搜索结果选择地点', 'error')
      return
    }
    setSaving(true)
    try {
      await api(`/api/event/${event.ID}/guest`, {
        method: 'POST',
        body: { User: id, Place: place, Intercity: showIntercity(place) ? overrides[id] : undefined },
      })
      const me = state.users.find((user) => user.id === state.uid)
      const defaultLocation = me?.places?.[0]?.Location
      notify('本次出行信息已保存')
      await onChanged()
      onClose()
      if (id === state.uid && place.Location !== defaultLocation) setDefaultPrompt(place)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
    }
  }
  async function saveAsDefault() {
    if (!defaultPrompt) return
    setDefaultSaving(true)
    try {
      await api('/api/profile/default-place', { method: 'POST', body: { Place: defaultPrompt } })
      notify('已把此位置设为默认位置')
      await refresh()
      setDefaultPrompt(null)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setDefaultSaving(false)
    }
  }
  async function addGuest(id: number) {
    setSaving(true)
    try {
      await api(`/api/event/${event.ID}/guest`, { method: 'POST', body: { User: id } })
      notify('已添加参与人，将默认使用对方的默认位置')
      await onChanged()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
      setAddOpen(false)
    }
  }
  async function toggleGuestEdit(allow: boolean) {
    setSaving(true)
    try {
      await api(`/api/event/${event.ID}/guest-edit`, { method: 'POST', body: { Allow: allow } })
      notify(allow ? '已允许参与人互相修改本次位置' : '已改为仅本人、你和平台管理员可改')
      await onChanged()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
    }
  }
  async function toggleGuestRemove(allow: boolean) {
    setSaving(true)
    try {
      await api(`/api/event/${event.ID}/guest-edit`, { method: 'POST', body: { AllowRemove: allow } })
      notify(allow ? '已允许参与人移除其他参与人' : '已改为仅你和平台管理员可移除参与人')
      await onChanged()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
    }
  }
  async function removeGuest(id: number) {
    setSaving(true)
    try {
      await api(`/api/event/${event.ID}/guest`, { method: 'POST', body: { User: id, Remove: true } })
      notify('已移除该参与人')
      await onChanged()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
      setRemoveTarget(null)
    }
  }
  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        title="本次聚会，从哪里出发？"
        size="large"
      >
        <div className="guest-manager-intro">
          <MapPin size={18} />
          <p>
            这里修改的只是<strong>本次活动</strong>
            的出发位置，不会自动改动成员的个人默认位置，保存后可选择把本次位置设为你的默认位置。
            {event.CanEditOthersPlaces
              ? '你也可以修改其他参与人的本次位置。'
              : '其他人的本次位置只有本人、发起人和平台管理员可以修改。'}
          </p>
        </div>
        {event.Owner === state.uid && (
          <button
            type="button"
            className={`toggle-option ${event.AllowGuestEditPlaces ? 'on' : ''}`}
            role="switch"
            aria-checked={event.AllowGuestEditPlaces}
            disabled={saving}
            onClick={() => toggleGuestEdit(!event.AllowGuestEditPlaces)}
          >
            <i><span /></i>
            <span>
              <b>允许参与人修改其他人的本次位置</b>
              <small>
                {event.AllowGuestEditPlaces
                  ? '参与人可以互相修改本次位置，你和平台管理员也可以'
                  : '仅本人、你和平台管理员可以修改'}
              </small>
            </span>
          </button>
        )}
        {event.Owner === state.uid && (
          <button
            type="button"
            className={`toggle-option ${event.AllowGuestRemoveGuests ? 'on' : ''}`}
            role="switch"
            aria-checked={event.AllowGuestRemoveGuests}
            disabled={saving}
            onClick={() => toggleGuestRemove(!event.AllowGuestRemoveGuests)}
          >
            <i><span /></i>
            <span>
              <b>允许参与人移除其他参与人</b>
              <small>
                {event.AllowGuestRemoveGuests
                  ? '参与人可以移除其他参与人，你和平台管理员也可以'
                  : '仅你和平台管理员可以移除参与人'}
              </small>
            </span>
          </button>
        )}
        <div className="guest-edit-list">
          {event.Guests.map((guest) => {
            const editable = guest.ID === state.uid || event.CanEditOthersPlaces
            const place = chosen[guest.ID] || guest.Place
            return (
              <article className="guest-edit-card" key={guest.ID}>
                <div className="guest-edit-head">
                  <div className="guest-edit-person">
                    <Avatar name={guest.Name} id={guest.ID} avatar={guest.Avatar} />
                    <div>
                      <b>
                        {guest.Name}
                        {guest.ID === state.uid && <em>我</em>}
                      </b>
                      <small>{editable ? '修改仅用于本次活动' : '由成员本人或发起人设置本次出发点'}</small>
                    </div>
                  </div>
                  <span className="guest-edit-tools">
                    {editable ? (
                      <span className="editing-pill">可编辑</span>
                    ) : (
                      <span className="locked-pill">
                        <LockKeyhole size={12} /> 本人可改
                      </span>
                    )}
                    {event.CanRemoveGuests && guest.ID !== event.Owner && (
                      <button
                        type="button"
                        className="text-btn danger delete-action"
                        disabled={saving}
                        onClick={() => setRemoveTarget(guest)}
                      >
                        <Trash2 size={14} /> 移除
                      </button>
                    )}
                  </span>
                </div>
                {editable ? (
                  <>
                    <PlacePicker
                      value={place}
                      savedPlaces={savedPlacesOf(guest.ID)}
                      savedTitle={guest.ID === state.uid ? '我的常用地点' : `${guest.Name} 的常用地点`}
                      onChange={(next) => updatePlace(guest.ID, next ?? {
                        ...place, ID: '', Name: '', Address: '', Location: '', City: '', CityCode: undefined,
                      })}
                    />
                    <ModeChooser place={place} onChange={(next) => updatePlace(guest.ID, next)} />
                    {showIntercity(place) && (
                      <IntercityFields
                        value={overrides[guest.ID] ?? guest.Intercity}
                        defaults={state.users.find((user) => user.id === guest.ID)?.intercity ?? {}}
                        onChange={(next) => setOverrides((previous) => ({ ...previous, [guest.ID]: next }))}
                      />
                    )}
                    <div className="guest-save-row">
                      <small>
                        {event.Result ? '已有方案会保留，出行信息不一致时会标为过期。' : '地点与交通方式会用于本次计算。'}
                      </small>
                      <Button size="sm" loading={saving} onClick={() => saveGuest(guest.ID)}>
                        保存本次出行信息
                      </Button>
                    </div>
                  </>
                ) : (
                  <div className="guest-locked-place">
                    <span>
                      <MapPin size={16} />
                    </span>
                    <div>
                      <b>{place.Label || place.Name || '尚未选择位置'}</b>
                      <small>{place.Address || '等待该成员设置'}</small>
                    </div>
                    <span className="mode-pill">
                      <ModeIcon mode={place.Mode} size={13} />
                      {transportName(place.Mode)}
                    </span>
                  </div>
                )}
              </article>
            )
          })}
        </div>
        {canAdd && (
          <div className="add-guest-panel">
            <div className="add-guest-head">
              <div>
                <b>再邀请几位伙伴</b>
                <small>新参与人默认使用自己的默认位置与交通方式。</small>
              </div>
              {!addOpen && (
                <Button variant="soft" icon={UserPlus} onClick={() => setAddOpen(true)}>
                  添加参与人
                </Button>
              )}
            </div>
            {addOpen &&
              (candidates.length ? (
                <div className="add-guest-list">
                  {candidates.map((member) => (
                    <button key={member.id} disabled={saving} onClick={() => addGuest(member.id)}>
                      <Avatar name={member.name} id={member.id} avatar={member.avatar} />
                      <span>
                        <b>{member.name}</b>
                        <small>
                          {member.place
                            ? `${member.place.Label || member.place.Name} · ${transportName(member.place.Mode)}`
                            : memberPlaceLabel(member)}
                        </small>
                      </span>
                      <UserPlus size={17} />
                    </button>
                  ))}
                </div>
              ) : (
                <p className="no-request">这个组织里可添加的成员都在活动里了。</p>
              ))}
          </div>
        )}
        <div className="modal-actions">
          <Button variant="primary" className="guest-manager-done" onClick={onClose}>
            完成
          </Button>
        </div>
      </Modal>
      <Confirm
        open={!!defaultPrompt}
        title="设为默认位置？"
        text={
          defaultPrompt
            ? `是否把「${placeTitle(defaultPrompt)}」设置为你的默认位置？之后发起或参与活动会自动使用这个位置与交通方式。`
            : ''
        }
        confirmText="设为默认位置"
        cancelText="暂不设置"
        busy={defaultSaving}
        onConfirm={saveAsDefault}
        onClose={() => !defaultSaving && setDefaultPrompt(null)}
      />
      <Confirm
        open={!!removeTarget}
        title="移除这位参与人？"
        text={
          removeTarget
            ? `移除后，「${removeTarget.Name}」将无法再访问这场聚会，其本次位置会被删除。${event.Org > 0 ? '发起人可以重新添加。' : '好友活动无法重新添加，只能删除活动后重建。'}已有方案会因参与人变化标为过期。`
            : ''
        }
        confirmText="移除参与人"
        danger
        busy={saving}
        onConfirm={() => removeTarget && removeGuest(removeTarget.ID)}
        onClose={() => !saving && setRemoveTarget(null)}
      />
    </>
  )
}

function SortSelector({
  value,
  onChange,
  disabled,
}: {
  value: string
  onChange: (value: string) => void
  disabled: boolean
}) {
  return (
    <div className="sort-selector" role="radiogroup" aria-label="地点排序策略">
      {sortOptions.map((option) => (
        <button
          key={option.value}
          role="radio"
          aria-checked={value === option.value}
          disabled={disabled}
          className={value === option.value ? 'active' : ''}
          onClick={() => onChange(option.value)}
          title={option.tip}
        >
          <span className="sort-radio">{value === option.value && <Check size={13} />}</span>
          <span>
            <b>{option.title}</b>
            <small>{option.subtitle}</small>
          </span>
        </button>
      ))}
    </div>
  )
}

function RouteRow({
  guest,
  route,
  index,
  active,
  onSelect,
}: {
  guest: Guest
  route?: TravelRoute
  index: number
  active: boolean
  onSelect: () => void
}) {
  const color = ['#ef704c', '#2a8a74', '#9970c4', '#dba332', '#3186b5', '#cf5f8d'][index % 6]
  return (
    <button
      type="button"
      className={`route-row ${active ? 'active' : ''} ${route?.Error ? 'route-error' : ''}`}
      onClick={onSelect}
      title="点击在图上高亮这位成员的路线"
    >
      <i style={{ background: color }} />
      <Avatar name={guest.Name} id={guest.ID} avatar={guest.Avatar} />
      <span className="route-person">
        <b>{guest.Name}</b>
        <small>
          <ModeIcon mode={route?.Mode || guest.Place.Mode} size={12} />
          <span>{route?.Summary || transportName(route?.Mode || guest.Place.Mode)}</span>
        </small>
        {route?.PreferenceNote && <small className="route-preference-note">{route.PreferenceNote}</small>}
      </span>
      {route?.Error ? (
        <span className="route-missing">
          <TriangleAlert size={14} />
          {route.Error}
        </span>
      ) : (
        <span className="route-time">
          <b>
            {Math.round((route?.Seconds || 0) / 60)}
            <small> 分钟</small>
          </b>
          <small>{((route?.Meters || 0) / 1000).toFixed(1)} km</small>
        </span>
      )}
    </button>
  )
}

const featurePreviewCount = 6

function splitFeatures(raw?: string) {
  return [...new Set((raw || '').split(/[,，;；、\n]+/).map((item) => item.trim()).filter(Boolean))]
}

function CandidateCard({
  candidate,
  rank,
  event,
  selected,
  onSelect,
  highlightGuest,
  setHighlightGuest,
}: {
  candidate: Candidate
  rank: number
  event: EventDetail
  selected: boolean
  onSelect: () => void
  highlightGuest: number | null
  setHighlightGuest: (id: number | null) => void
}) {
  const [open, setOpen] = useState(rank === 0)
  const [showAllFeatures, setShowAllFeatures] = useState(false)
  const features = splitFeatures(candidate.Place.Features)
  const visibleFeatures = showAllFeatures ? features : features.slice(0, featurePreviewCount)
  const insightText = [candidate.Place.Floor, candidate.Place.Facilities && '关联设施 ' + candidate.Place.Facilities].filter(Boolean).join(' · ')
  const complete = candidate.Missing === 0
  const score = candidate.Place.Rating
  const worst =
    candidate.Worst ||
    Math.max(0, ...(candidate.Routes || []).map((route) => (route.Error ? 0 : (route.Seconds || 0) / 60)))
  return (
    <article className={`candidate-card ${selected ? 'selected' : ''} ${rank === 0 ? 'top-pick' : ''}`}>
      <button
        className="candidate-summary"
        onClick={() => {
          onSelect()
          setOpen((value) => !value)
        }}
        aria-expanded={open}
      >
        <span className={`candidate-rank ${rank === 0 ? 'first' : ''}`}>{rank + 1}</span>
        <span className="candidate-main">
          <span className="candidate-title-line">
            {rank === 0 && (
              <em>
                <Sparkles size={12} /> 首推
              </em>
            )}
            <b>{candidate.Place.Name}</b>
          </span>
          <small className="candidate-address">
            <MapPin size={12} />
            <span>{candidate.Place.Address}</span>
          </small>
          <span className="candidate-tags">
            {score > 0 && (
              <i>
                <Star size={12} fill="currentColor" /> {score.toFixed(1)} 分
              </i>
            )}
            {candidate.Place.Cost > 0 && <i>人均 ¥{Math.round(candidate.Place.Cost)}</i>}
            <i>{candidate.Place.BusinessArea || candidate.Place.Address.slice(0, 3)}</i>
          </span>
        </span>
        <span className="candidate-stats">
          {complete ? (
            <>
              <span>
                <small>全员平均</small>
                <b>
                  {candidate.Mean.toFixed(1)}
                  <em> 分钟</em>
                </b>
              </span>
              <span>
                <small>最远成员</small>
                <b>
                  {worst.toFixed(1)}
                  <em> 分钟</em>
                </b>
              </span>
            </>
          ) : (
            <span className="incomplete">
              <small>路线不完整</small>
              <b>
                {candidate.Routes.length - candidate.Missing}/{candidate.Routes.length}
                <em> 人可达</em>
              </b>
            </span>
          )}
          <ChevronDown size={17} className={open ? 'rotated' : ''} />
        </span>
      </button>
      {open && (
        <div className="candidate-details">
          {(features.length > 0 || insightText || candidate.Place.OpenHours) && (
            <div className="candidate-insight">
              <Info size={16} />
              <div>
                {features.length > 0 && (
                  <div className="feature-chips">
                    {visibleFeatures.map((feature) => (
                      <span key={feature}>{feature}</span>
                    ))}
                    {features.length > featurePreviewCount && (
                      <button type="button" className="feature-more" onClick={() => setShowAllFeatures((value) => !value)}>
                        {showAllFeatures ? '收起' : `+${features.length - featurePreviewCount} 更多`}
                      </button>
                    )}
                  </div>
                )}
                {insightText && <div>{insightText}</div>}
                {candidate.Place.OpenHours && (
                  <div>
                    <span>营业时间参考</span>
                    <div>{candidate.Place.OpenHours}</div>
                  </div>
                )}
              </div>
            </div>
          )}
          {!complete && (
            <div className="candidate-insight">
              <CircleAlert size={16} />
              <p>有 {candidate.Missing} 位成员暂未找到可达路线。为了公平比较，这个地点排在完整路线地点之后。</p>
            </div>
          )}
          <div className="route-list">
            {(candidate.Routes || []).map((route, index) => {
              const guest = event.Guests.find((item) => item.ID === route.User) || event.Guests[index]
              return guest ? (
                <RouteRow
                  key={guest.ID}
                  guest={guest}
                  route={route}
                  index={index}
                  active={highlightGuest === guest.ID}
                  onSelect={() => {
                    onSelect()
                    setHighlightGuest(highlightGuest === guest.ID ? null : guest.ID)
                  }}
                />
              ) : null
            })}
          </div>
          <div className="candidate-formula">
            {candidate.Routes?.some((route) => route.Intercity) && (
              <span>跨城用时含接驳，班次、余票和返程请按出行日核实。</span>
            )}
            <span>
              <Info size={13} /> 平均用时 = 每人分钟之和 ÷ {candidate.Routes.length}
            </span>
            <span>最远成员 = 所有参与人中用时最长的一位</span>
            <span>方差 = 各人与平均值差值的平方的平均</span>
          </div>
        </div>
      )}
    </article>
  )
}

function ChatQuestion({
  turn,
  me,
}: {
  turn: { uid: number; question: string; name?: string; avatar?: string }
  me: Participant
}) {
  const mine = turn.uid === me.id
  const sender = mine ? me : turn
  const name = sender.name || (mine ? '我' : '活动成员')
  return (
    <div className={`chat-question ${mine ? 'mine' : ''}`} aria-label={mine ? '我' : name}>
      <Avatar name={name} id={turn.uid} avatar={sender.avatar} />
      <div>
        {!mine && <small>{name}</small>}
        <p>{turn.question}</p>
      </div>
    </div>
  )
}

function PlanScrollButtons({
  tabs,
  plans,
  active,
}: {
  tabs: React.RefObject<HTMLDivElement | null>
  plans: Plan[]
  active: number
}) {
  const [canScrollLeft, setCanScrollLeft] = useState(false)
  const [canScrollRight, setCanScrollRight] = useState(false)
  const activeIndex = plans.findIndex((plan) => plan.ID === active)

  useEffect(() => {
    const list = tabs.current
    if (!list) return
    const measure = () => {
      setCanScrollLeft(list.scrollLeft > 1)
      setCanScrollRight(list.scrollWidth - list.clientWidth - list.scrollLeft > 1)
    }
    const observer = new ResizeObserver(measure)
    observer.observe(list)
    for (const tab of list.children) observer.observe(tab)
    list.addEventListener('scroll', measure)
    measure()
    return () => {
      observer.disconnect()
      list.removeEventListener('scroll', measure)
    }
  }, [tabs, plans])

  useEffect(() => {
    const list = tabs.current
    const selected = list?.querySelector('[aria-selected="true"]')
    if (!list || !selected) return
    const bounds = list.getBoundingClientRect()
    const card = selected.getBoundingClientRect()
    if (card.left < bounds.left) list.scrollBy({ left: card.left - bounds.left })
    else if (card.right > bounds.right) list.scrollBy({ left: card.right - bounds.right })
  }, [tabs, active, activeIndex])

  if (!canScrollLeft && !canScrollRight) return null
  function scroll(direction: number) {
    const list = tabs.current
    if (list) list.scrollBy({ left: direction * list.clientWidth * 0.8 })
  }
  return (
    <div className="plan-scroll-buttons">
      <button type="button" aria-label="向左滚动方案" disabled={!canScrollLeft} onClick={() => scroll(-1)}>
        <ChevronLeft size={16} />
      </button>
      <button type="button" aria-label="向右滚动方案" disabled={!canScrollRight} onClick={() => scroll(1)}>
        <ChevronRight size={16} />
      </button>
    </div>
  )
}

function PlanTab({
  plan,
  today,
  active,
  current,
  disabled,
  onSelect,
}: {
  plan: Plan
  today: Date
  active: boolean
  current: boolean
  disabled: boolean
  onSelect: () => void
}) {
  const { Creator: creator, Options: options = {} } = plan
  const title = plan.Title || '未命名方案'
  const filters = [
    budgetLabel(options.minCost, options.maxCost, options.minCostExclusive, options.maxCostExclusive),
    ratingLabel(options.minRating, options.minRatingExclusive),
    options.departure && `${options.departure} 出发`,
  ].filter(Boolean)
  const detail = filters.join(' · ') || plan.Preview
  const created = formatPlanTime(plan.Created, today)
  const metadata = `${plan.Count} 个候选 · ${created}`
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      className={`plan-tab ${active ? 'active' : ''}`}
      onClick={onSelect}
      disabled={disabled}
      title={[creator?.name, title, ...filters, plan.Preview, metadata].filter(Boolean).join(' · ')}
    >
      <span className="plan-tab-heading">
        {creator?.id > 0 && (
          <>
            <Avatar name={creator.name} id={creator.id} avatar={creator.avatar} />
            <span className="plan-tab-owner">{creator.name || '活动成员'}</span>
            <i aria-hidden="true">·</i>
          </>
        )}
        <b>{title}</b>
        {current && <em>当前方案</em>}
        {plan.Stale && <em className="plan-stale">已过期</em>}
      </span>
      <small>
        <span className="plan-tab-detail-main">{detail || `${plan.Count} 个候选`}</span>
        <span className="plan-tab-time">{created}</span>
      </small>
    </button>
  )
}

function modelLabel(model: string, local: boolean | undefined, name: string) {
  const author = local ? (name || '活动成员') + '本地模型' : '碰个面 AI'
  return author + ' · ' + model.replace(/^deepseek\//, '')
}

function readLocalChats(key: string): ChatTurn[] {
  try {
    const chats = JSON.parse(sessionStorage.getItem(key) || '[]')
    return Array.isArray(chats) ? chats.filter((turn) => turn?.local && Number.isInteger(turn.plan)) : []
  } catch {
    return []
  }
}

interface LiveChat {
  plan: number
  model: string
  question: string
  answer: string
  status: string
  error: string
  local: boolean
  followups: string[]
}

export default function Activity({
  state,
  eventId,
  navigate,
  refresh,
  notify,
}: PageProps & { eventId: number; navigate: Navigate }) {
  const [loadedEvent, setEvent] = useState<EventDetail | null>(null)
  const [newChat, setNewChat] = useState(false)
  const event = useMemo(() => {
    if (!newChat || !loadedEvent) return loadedEvent
    return {
      ...loadedEvent, ActivePlan: 0, Result: null, Stale: false, Sort: defaultOptions.sort,
      Chats: [], Preferences: undefined,
    }
  }, [loadedEvent, newChat])
  const [today, setToday] = useState(() => new Date())
  useEffect(() => {
    const midnight = new Date(today)
    midnight.setHours(24, 0, 0, 0)
    const timer = setTimeout(() => setToday(new Date()), midnight.getTime() - Date.now())
    return () => clearTimeout(timer)
  }, [today])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [options, setOptions] = useState({ ...defaultOptions })
  const [manualOptions, setManualOptions] = useState<ManualOptions>({})
  const [question, setQuestion] = useState('')
  const [selectedCandidate, setSelectedCandidate] = useState('')
  const [highlightGuest, setHighlightGuest] = useState<number | null>(null)
  const [searching, setSearching] = useState(false)
  const [switchingPlan, setSwitchingPlan] = useState(false)
  const [removePlan, setRemovePlan] = useState<Plan | null>(null)
  const [searchError, setSearchError] = useState('')
  const [chatting, setChatting] = useState(false)
  const [live, setLive] = useState<LiveChat | null>(null)
  const historyKey = `mezm_chats_${state.uid}_${eventId}`
  const [localHistory, setLocalHistory] = useState(() => readLocalChats(historyKey))
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [managerOpen, setManagerOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deletingEvent, setDeletingEvent] = useState(false)
  const [activePreset, setActivePreset] = useState('')
  const [selectedModel, setSelectedModel] = useState(
    session.model || state.ai?.Model || state.ai?.Models?.[0] || 'deepseek-flash',
  )
  const chatScroll = useRef<HTMLDivElement | null>(null)
  const chatAbort = useRef<AbortController | null>(null)
  const pendingFollowups = useRef(new Set<number>())
  const composer = useRef<HTMLTextAreaElement | null>(null)
  const planMenu = useRef<HTMLDetailsElement | null>(null)
  const planTabs = useRef<HTMLDivElement | null>(null)
  const localAI = session.localAI
  const me = state.users.find((user) => user.id === state.uid) || {
    id: state.uid,
    name: '',
    avatar: '',
    quota: 3,
    usage: {},
  }
  const used = Object.values<number>(me.usage || {}).reduce((sum, value) => sum + value, 0)
  const remaining = Math.max(0, (me.quota ?? 3) - used)
  const models = state.ai?.Models?.length ? state.ai.Models : ['deepseek-flash']
  const prompts: Record<string, string> = { ...fallbackPresets, ...(state.ai?.Prompts || {}) }
  const result = event?.Result
  const busy = searching || chatting || switchingPlan || deletingEvent
  const viewedPlan = event?.Plans?.find((plan) => plan.ID === event.ActivePlan)
  const lastChat = event?.Chats?.[event.Chats.length - 1]
  const turns = useMemo(() => {
    if (!event?.ActivePlan) return []
    return [...event.Chats, ...localHistory]
      .filter((turn) => turn.plan === event.ActivePlan)
      .sort((a, b) => a.time - b.time)
  }, [event, localHistory])
  const selected =
    result?.Candidates?.find((candidate) => candidate.Place.ID === selectedCandidate) || result?.Candidates?.[0]

  function editOption<K extends keyof SearchOptions>(
    field: K,
    value: SearchOptions[K],
    extra: Partial<SearchOptions> = {},
  ) {
    setOptions((previous) => ({
      ...previous,
      brand: field === 'keyword' ? undefined : previous.brand,
      [field]: value,
      ...extra,
    }))
    setManualOptions((previous) => ({ ...previous, [field]: true }))
  }

  function startChat() {
    setNewChat(true)
    setLive(null)
    setQuestion('')
    setSearchError('')
    setActivePreset('')
    setOptions({ ...defaultOptions })
    setManualOptions({})
    setHighlightGuest(null)
    composer.current?.focus()
  }

  function displayEvent(data: EventDetail, resetOptions = false) {
    setEvent(data)
    // 轮询和参与人更新只刷新活动信息，保留尚未发送的新会话。
    if (newChat && !resetOptions) return
    setNewChat(false)
    const changedPlan = data.ActivePlan !== event?.ActivePlan
    const changedSort = data.Sort !== event?.Sort
    if (changedPlan) {
      setActivePreset('')
      setLive((previous) => (previous?.plan === data.ActivePlan ? previous : null))
      setQuestion('')
      if (!data.Result) {
        setOptions({ ...defaultOptions })
        setManualOptions({})
      }
    }
    if ((changedPlan || resetOptions) && data.Result) {
      setOptions(normalizeOptions(data.Result.Options))
      setManualOptions({})
    } else if (changedSort) {
      setOptions((previous) => ({ ...previous, sort: data.Sort || defaultOptions.sort }))
    }
    if (changedPlan || changedSort || resetOptions) {
      setHighlightGuest(null)
      setSelectedCandidate(data.Result?.Candidates?.[0]?.Place.ID || '')
    }
  }

  async function fetchEvent(useResultOptions = false) {
    try {
      const data = await api<EventDetail>(`/api/event/${eventId}`)
      displayEvent(data, useResultOptions)
      setError('')
      return data
    } catch (err) {
      setError(errorMessage(err))
      if (err instanceof ApiError && (err.status === 404 || err.status === 401)) {
        refresh()
        // 被移出参与名单或活动已删除时，不能继续展示旧数据。
        if (err.status === 404) setEvent(null)
      }
      return null
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    setLoading(true)
    setLive(null)
    setHighlightGuest(null)
    fetchEvent(true)
  }, [eventId])
  useEffect(() => {
    if (!event) return
    const plans = new Set(event.Plans.map((plan) => plan.ID))
    const synced = new Set(event.Chats.filter((turn) => turn.uid === state.uid && turn.localId).map((turn) => turn.localId))
    setLocalHistory((previous) => previous.filter((turn) =>
      plans.has(turn.plan) && !(turn.plan === event.ActivePlan && turn.localId && synced.has(turn.localId)),
    ))
  }, [event?.Plans, event?.Chats, state.uid])
  // 上次离开页面时推荐问题可能还没生成或未保存，进入页面时补一次。
  useEffect(() => {
    if (!event || loading || newChat || chatting) return
    const last = turns.at(-1)
    if (!last?.id || last.uid !== me.id || last.followups?.length) return
    void loadFollowups(last.id)
  }, [event?.Chats, event?.ActivePlan, loading, newChat, chatting, me.id])
  useEffect(() => {
    try {
      if (localHistory.length) sessionStorage.setItem(historyKey, JSON.stringify(localHistory))
      else sessionStorage.removeItem(historyKey)
    } catch {
      // 隐私浏览或存储空间不足时，仍可在当前页面继续对话。
    }
  }, [historyKey, localHistory])
  useEffect(() => {
    if (!event || busy || managerOpen || settingsOpen || deleteOpen || removePlan) return
    let cancelled = false
    const revision = event.Revision
    let timer: ReturnType<typeof setTimeout>
    async function checkUpdates() {
      try {
        if (document.hidden) return
        const data = await api<EventDetail | null>(`/api/event/${eventId}?revision=${revision}`)
        if (!cancelled && data) displayEvent(data)
      } catch (err) {
        if (!cancelled && err instanceof ApiError && (err.status === 401 || err.status === 404)) {
          setEvent(null)
          setError(errorMessage(err))
          refresh()
        }
      } finally {
        if (!cancelled) timer = setTimeout(checkUpdates, 5000)
      }
    }
    timer = setTimeout(checkUpdates, 5000)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [eventId, event, busy, managerOpen, settingsOpen, deleteOpen, removePlan])
  useEffect(() => {
    const closeMenu = (clickEvent: PointerEvent) => {
      if (planMenu.current?.open && clickEvent.target instanceof Node && !planMenu.current.contains(clickEvent.target))
        planMenu.current.open = false
    }
    const closeOnEscape = (keyEvent: KeyboardEvent) => {
      if (keyEvent.key === 'Escape' && planMenu.current?.open) planMenu.current.open = false
    }
    document.addEventListener('pointerdown', closeMenu)
    document.addEventListener('keydown', closeOnEscape)
    return () => {
      document.removeEventListener('pointerdown', closeMenu)
      document.removeEventListener('keydown', closeOnEscape)
    }
  }, [])
  useEffect(() => {
    if (!models.includes(selectedModel)) setSelectedModel(models[0])
  }, [state.ai?.Models?.join('|')])
  useEffect(() => {
    const scroll = chatScroll.current
    if (scroll) scroll.scrollTop = scroll.scrollHeight
  }, [event?.ActivePlan, lastChat?.id, localHistory.length, live?.answer, live?.error, chatting])

  function pickPreset(key: string) {
    setActivePreset(key)
    editOption('keyword', key)
    setQuestion(prompts[key] || key)
  }
  async function runSearch() {
    if (busy) return
    const payload = { ...options, count: Number(options.count) || defaultCandidateCount, minRating: Number(options.minRating) || 0, reuse: false }
    setSearching(true)
    setSearchError('')
    setHighlightGuest(null)
    try {
      const data = await api<EventDetail>(`/api/event/${eventId}/search`, { method: 'POST', body: payload })
      displayEvent(data, true)
      notify(`已按「${sortOptions.find((item) => item.value === data.Sort)?.title || '平均最快'}」完成比较`)
    } catch (err) {
      setSearchError(errorMessage(err))
      notify(errorMessage(err), 'error')
    } finally {
      setSearching(false)
    }
  }
  async function deleteEvent() {
    if (busy || event?.Owner !== state.uid) return
    setDeletingEvent(true)
    try {
      await api(`/api/event/${eventId}`, { method: 'DELETE' })
      setLocalHistory([])
      await refresh()
      navigate('events')
      notify('已删除活动')
    } catch (err) {
      notify(errorMessage(err), 'error')
    } finally {
      setDeletingEvent(false)
      setDeleteOpen(false)
    }
  }
  async function updatePlan(body: { Plan?: number; SetCurrent?: boolean; Sort?: string }, deleting = false) {
    if (busy) return
    setSwitchingPlan(true)
    setSearchError('')
    try {
      const path = `/api/event/${eventId}/plan`
      const data = deleting
        ? await api<EventDetail>(`${path}/${body.Plan}`, { method: 'DELETE' })
        : await api<EventDetail>(path, { method: 'POST', body })
      displayEvent(data, newChat)
      if (deleting) notify('已删除方案')
      if (body.SetCurrent) notify('已为大家设置当前方案')
    } catch (err) {
      notify(errorMessage(err), 'error')
      if (err instanceof ApiError && (err.status === 400 || err.status === 403)) await fetchEvent()
    } finally {
      if (planMenu.current) planMenu.current.open = false
      setRemovePlan(null)
      setSwitchingPlan(false)
    }
  }
  function changeSort(sort: string) {
    if (sort === options.sort || busy) return
    if (event?.ActivePlan) updatePlan({ Plan: event.ActivePlan, Sort: sort })
    else setOptions((previous) => ({ ...previous, sort }))
  }
  async function retrySync(turn: ChatTurn) {
    if (busy) return
    setChatting(true)
    try {
      await syncLocalChat(eventId, turn)
      await fetchEvent()
    } catch (error) {
      notify('对话同步失败，' + errorMessage(error), 'error')
    } finally {
      setChatting(false)
    }
  }
  async function loadFollowups(chat: number) {
    if (!chat || pendingFollowups.current.has(chat)) return
    pendingFollowups.current.add(chat)
    try {
      const followups = await requestFollowups(eventId, chat)
      if (followups.length) await fetchEvent()
    } catch {
      // 推荐问题失败不影响主流程。
    } finally {
      pendingFollowups.current.delete(chat)
    }
  }
  async function sendQuestion(text = question) {
    const content = text.trim()
    if (!content) {
      notify('先说说想去哪里，或者点一个活动灵感', 'error')
      return
    }
    if (!event || busy) return
    if (event.Guests.some((guest) => !guest.Place?.Location)) {
      notify('有参与人还没有设置出发位置，请先点「参与人」补充', 'error')
      setManagerOpen(true)
      return
    }
    const payload = {
      Plan: event.ActivePlan,
      NewChat: newChat,
      Question: content,
      Model: localAI.enabled ? localAI.model : selectedModel,
      Options: { ...options, count: Number(options.count), minRating: Number(options.minRating) },
      Manual: manualOptions,
    }
    setChatting(true)
    const controller = new AbortController()
    chatAbort.current = controller
    setQuestion('')
    setSearchError('')
    setLive({
      plan: event.ActivePlan,
      model: payload.Model,
      question: content,
      status: localAI.enabled ? '正在连接你的模型…' : '正在理解聚会需求…',
      answer: '',
      error: '',
      local: localAI.enabled,
      followups: [],
    })
    let streamError = ''
    let finished = false
    let targetPlan = event.ActivePlan
    let savedChat = 0
    let switching: Promise<EventDetail | null> | undefined
    function handlePacket({ status, text, done, error, plan, copyHistory, chat }: ChatPacket) {
      if (chat) savedChat = chat
      if (plan && Number(plan) !== targetPlan) {
        targetPlan = Number(plan)
        if (copyHistory) {
          // 旧版私有记录仅在本机延续，已同步的问答由服务端随方案复制。
          const copies = turns.filter((turn) => turn.local && !turn.localId).map((turn) => ({ ...turn, plan: targetPlan }))
          if (copies.length) setLocalHistory((previous) => [...previous, ...copies])
        }
        setLive((previous) => previous && { ...previous, plan: targetPlan })
        switching = fetchEvent(true)
      }
      if (status) setLive((previous) => previous && { ...previous, status })
      if (text) setLive((previous) => previous && { ...previous, answer: previous.answer + text, status: '' })
      if (done) finished = true
      if (error) {
        streamError = error
        setLive((previous) => previous && { ...previous, error, status: '' })
      }
    }
    try {
      if (localAI.enabled) {
        const response = await streamLocalChat(
          { ...event, Chats: turns, NewChat: newChat },
          content,
          payload.Options,
          handlePacket,
          manualOptions,
          controller.signal,
        )
        if (streamError) throw new ApiError(streamError)
        const turn: ChatTurn = {
          plan: response.plan, model: response.model, question: content, answer: response.answer,
          intent: response.intent, venueOrder: response.venueOrder,
          preferences: response.preferences,
          preferenceChanges: response.preferenceChanges, localId: crypto.getRandomValues(new Uint32Array(4)).join('-'),
          time: Math.floor(Date.now() / 1000), uid: me.id, name: me.name, avatar: me.avatar, local: true,
        }
        setLive((previous) => previous && { ...previous, answer: turn.answer, status: '正在同步对话…' })
        setLocalHistory((previous) => [...previous, turn])
        try {
          savedChat = await syncLocalChat(eventId, turn)
          if (savedChat) void loadFollowups(savedChat)
        } catch (error) {
          notify('对话同步失败，' + errorMessage(error), 'error')
        }
      } else {
        await streamPlatformChat(eventId, payload, handlePacket, controller.signal)
        if (streamError) throw new ApiError(streamError)
        if (!finished) throw new ApiError('选址连接中断，请稍后重试')
      }
      await switching
      await fetchEvent(true)
      setLive(null)
      await refresh()
    } catch (err) {
      await switching
      if (!switching) await fetchEvent()
      if (controller.signal.aborted) {
        setLive(null)
        notify('已停止生成')
        return
      }
      setLive(
        (previous) =>
          previous && { ...previous, status: '', error: errorMessage(err) || 'AI 暂时无法回答，请稍后重试' },
      )
    } finally {
      if (chatAbort.current === controller) chatAbort.current = null
      setChatting(false)
    }
  }
  function stopChat() {
    chatAbort.current?.abort()
  }
  function handleModel(value: string) {
    setSelectedModel(value)
    session.model = value
  }
  if (loading)
    return (
      <div className="page-wrap">
        <Spinner label="正在打开这场聚会…" />
      </div>
    )
  if (!event)
    return (
      <div className="page-wrap">
        <EmptyState
          icon={CalendarDays}
          title="没有找到这场聚会"
          text={error || '它可能已被删除，或者你不在这场的参与名单里。'}
          action={<Button onClick={() => navigate('events')}>返回我的聚会</Button>}
        />
      </div>
    )
  const showingLive = live && live.plan === event.ActivePlan
  const lastTurn = turns.at(-1)
  const liveSaved = showingLive && lastTurn?.uid === me.id && lastTurn.question === live.question &&
    !!lastTurn.local === live.local && (!lastTurn.answer || (chatting && lastTurn.answer === live.answer))
  const visibleTurns = liveSaved ? turns.slice(0, -1) : turns
  const followups = live && showingLive && !live.error ? live.followups : lastTurn?.followups || []
  const completeCount = result?.Candidates?.filter((candidate) => candidate.Missing === 0).length || 0
  const quickIntent = quickChatIntent(event, question, options, manualOptions)?.intent
  const sendLabel = newChat || (!viewedPlan && !result) ? '让AI帮我选地方' : '发送'
  const isOwner = event.Owner === state.uid
  const canSetVisibility = isOwner || (state.admin && event.Org !== 0)
  return (
    <div className="page-wrap activity-page">
      <div className="activity-nav">
        <button className="back-link" onClick={() => navigate('events')}>
          <ArrowLeft size={15} /> 返回聚会列表
        </button>
        {isOwner && (
          <button className="text-btn danger delete-action" disabled={busy} onClick={() => setDeleteOpen(true)}>
            <Trash2 size={15} /> 删除活动
          </button>
        )}
      </div>
      <header className="activity-head">
        <div className="activity-head-main">
          <div className="activity-title-line">
            <span className="event-org">
              <i /> {eventOrganizationLabel(state, event.Org)}
            </span>
            <EventVisibilityBadge visibility={event.Visibility} />
            <span className="status-pill">
              <span /> {result ? '已找到见面灵感' : '等待选址'}
            </span>
          </div>
          <h1>{event.Title}</h1>
          <div className="activity-head-meta">
            <span>
              <CalendarDays size={15} />
              {formatDate(event.Starts, true)}
            </span>
            <button onClick={() => setManagerOpen(true)}>
              <Users size={15} />
              {event.Guests.length} 位参与者 · 查看本次位置
            </button>
          </div>
        </div>
        <div className="activity-head-side">
          <AvatarStack
            users={event.Guests.map((guest) => ({ id: guest.ID, name: guest.Name, avatar: guest.Avatar }))}
            max={5}
          />
          {canSetVisibility && (
            <Button variant="soft" icon={Settings2} onClick={() => setSettingsOpen(true)}>
              公开设置
            </Button>
          )}
          <Button variant="soft" icon={Users} onClick={() => setManagerOpen(true)}>
            参与人及位置
          </Button>
        </div>
      </header>
      <div className="activity-layout">
        <section className="planner-card">
          <div className="planner-head">
            <div className="ai-mark">
              <Sparkles size={19} />
            </div>
            <div>
              <h2>碰个面 AI</h2>
            </div>
            <div className="planner-model">
              {localAI.enabled ? (
                <>
                  <LockKeyhole size={13} />
                  <span title={localAI.model}>{localAI.model}</span>
                  <i>本地</i>
                </>
              ) : (
                <>
                  <Bot size={14} />
                  <Select
                    value={selectedModel}
                    onChange={(event) => handleModel(event.target.value)}
                    aria-label="选择平台 AI 模型"
                  >
                    {models.map((model) => (
                      <option value={model} key={model}>
                        {model.replace(/^deepseek\//, '')}
                      </option>
                    ))}
                  </Select>
                </>
              )}
            </div>
          </div>
          {localAI.enabled ? (
            <div className="privacy-banner local">
              <LockKeyhole size={16} />
              <div>
                <b>你的密钥只在这台浏览器里</b>
                <p>提问、回答和模型名会自动同步到方案，活动成员可见。直连个人模型不消耗平台额度。</p>
              </div>
            </div>
          ) : (
            <div className="privacy-banner">
              <ShieldCheck size={16} />
              <div>
                <b>用一句话，把聚会交给我们</b>
                <p>会调用高德查地点、算每个人的路线，再告诉你为什么推荐这里。</p>
              </div>
            </div>
          )}
          <div className="planner-body">
            {loadedEvent && (newChat || viewedPlan) && (
              <div className="chat-session">
                <b>{newChat ? '新会话' : viewedPlan?.Title || '未命名方案'}</b>
                <Button
                  variant="soft"
                  icon={newChat ? ArrowLeft : Plus}
                  disabled={busy}
                  onClick={newChat ? () => displayEvent(loadedEvent, true) : startChat}
                >
                  {newChat ? '返回原会话' : '新建会话'}
                </Button>
              </div>
            )}
            <div className="chat-scroll" ref={chatScroll}>
              {turns.length === 0 && !showingLive && (
                <div className="chat-welcome">
                  <span>
                    <Sparkles size={24} />
                  </span>
                  <h3>{viewedPlan ? '聊聊这份方案' : '先选一个此刻的心情'}</h3>
                  <p>{viewedPlan ? '可以问我哪家更合适，或调整条件再找一批。' : '点下面的聚会灵感，或直接告诉我想玩什么。'}</p>
                </div>
              )}
              {visibleTurns.map((turn, index) => (
                <div className="chat-turn" key={`${turn.time}-${index}`}>
                  <ChatQuestion turn={turn} me={me} />
                  <div className="chat-answer">
                    <span className="bot-avatar">
                      <Sparkles size={14} />
                    </span>
                    <div>
                      <small>{modelLabel(turn.model, turn.local, turn.name)}</small>
                      <p>{turn.answer || '这条提问还没有回复'}</p>
                      {turn.localId && !turn.id && (
                        <button className="text-btn" disabled={busy} onClick={() => retrySync(turn)}>
                          未同步 · 重试同步
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              ))}
              {showingLive && (
                <div className="chat-turn live">
                  <ChatQuestion turn={{ ...live, uid: state.uid }} me={me} />
                  <div className="chat-answer">
                    <span className="bot-avatar">
                      <Sparkles size={14} />
                    </span>
                    <div>
                      <small>{modelLabel(live.model, live.local, me.name)}</small>
                      {live.error ? (
                        <p className="live-error">
                          <TriangleAlert size={16} /> {live.error}
                        </p>
                      ) : (
                        <>
                          {live.answer ? (
                            <p>
                              {live.answer}
                              <span className="stream-caret" />
                            </p>
                          ) : (
                            <div className="thinking-line">
                              <LoaderCircle size={15} className="spin" />
                              <span>{live.status || '正在想一想…'}</span>
                            </div>
                          )}
                          {live.answer && live.status && (
                            <div className="thinking-line small">
                              <LoaderCircle size={13} className="spin" />
                              <span>{live.status}</span>
                            </div>
                          )}
                        </>
                      )}
                    </div>
                  </div>
                </div>
              )}
              {followups.length > 0 && (
                <div className="followup-questions">
                  <b>你可能想问</b>
                  <div>
                    {followups.map((item) => (
                      <button key={item} type="button" disabled={busy} onClick={() => sendQuestion(item)}>
                        {item}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
            <div className="preset-chips">
              {Object.keys(prompts).map((key) => (
                <button key={key} className={activePreset === key ? 'active' : ''} onClick={() => pickPreset(key)}>
                  <span>{categoryIcons[key] || '✨'}</span>
                  {key}
                </button>
              ))}
            </div>
            <form
              className="chat-composer"
              onSubmit={(event) => {
                event.preventDefault()
                sendQuestion()
              }}
            >
              <textarea
                ref={composer}
                disabled={busy}
                value={question}
                onChange={(event) => {
                  setQuestion(event.target.value)
                  setActivePreset('')
                }}
                placeholder="例如：周六想打羽毛球，大家住得比较远…"
                rows={3}
                maxLength={800}
                aria-label="输入聚会需求"
                onKeyDown={(event) => {
                  if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
                    event.preventDefault()
                    sendQuestion()
                  }
                }}
              />
              <div className="composer-foot">
                <small>
                  {quickIntent === 'sort' ? '直接排序 · 不扣额度' : localAI.enabled ? '直连个人模型 · 不扣平台额度' : `本次预计消耗 1 次 · 今日剩余 ${remaining} 次`}
                </small>
                {chatting ? (
                  <Button type="button" icon={Square} className="send-btn" onClick={stopChat}>
                    停止
                  </Button>
                ) : (
                  <Button type="submit" icon={localAI.enabled ? Sparkles : Send} className="send-btn" disabled={busy}>
                    {sendLabel}
                  </Button>
                )}
              </div>
            </form>
            <button className="local-ai-switch" onClick={() => navigate('profile', 'ai')}>
              <LockKeyhole size={13} />
              {localAI.enabled
                ? '正在使用个人 API Key · 点击管理'
                : '有个人 API Key？开启本地直连，不扣额度'}{' '}
              <span>去设置 →</span>
            </button>
          </div>
        </section>
        <div className="activity-main">
          {event.Stale && (
            <div className="plan-stale-notice" role="status">
              <TriangleAlert size={16} />
              <span>这份方案已过期。地图标记的是当前出发点，路线和用时按原方案显示。恢复原出行信息后，过期标记会自动消失。</span>
            </div>
          )}
          <MapView event={event} candidate={selected} selectedGuest={highlightGuest} />
          <section className="results-panel">
            <div className="results-head">
              <div>
                <h2>大家一起选的见面地点</h2>
                <p>
                  {result
                    ? `${result.Candidates.length} 个候选 · ${completeCount} 个全员可达 · 点击成员路线可在地图高亮`
                    : '选好排序策略，让每个人的时间都被认真对待。'}
                </p>
              </div>
              {result && (
                <span className="result-summary-pill">
                  <Route size={15} /> 本次比较 {result.Candidates[0]?.Routes?.length ?? event.Guests.length} 人 × {result.Candidates.length} 个地点
                </span>
              )}
            </div>
            {event.Plans?.length > 0 && (
              <div className="plan-switcher">
                <div className="plan-switcher-head">
                  <div className="plan-switcher-label">
                    <Layers size={14} />
                    <span>方案</span>
                    <small>{event.Plans.length} 个</small>
                    {!event.CurrentPlan && <small>· 尚未设置当前方案</small>}
                    {switchingPlan && <LoaderCircle size={12} className="spin" />}
                  </div>
                  <div className="plan-actions">
                    {!event.CanSetCurrentPlan && (
                      <span className="plan-permission-hint">
                        <LockKeyhole size={12} />
                        {event.Guests.some((guest) => guest.ID === state.uid)
                          ? '仅发起人可设当前方案'
                          : '仅发起人和获授权的参与者可设当前方案'}
                      </span>
                    )}
                    <PlanScrollButtons tabs={planTabs} plans={event.Plans} active={event.ActivePlan} />
                    {viewedPlan &&
                      ((viewedPlan.ID !== event.CurrentPlan && event.CanSetCurrentPlan) ||
                        viewedPlan.Creator?.id === state.uid) && (
                        <details className="plan-menu" ref={planMenu}>
                          <summary aria-label={`管理正在查看的方案：${viewedPlan.Title || '未命名方案'}`} title="方案操作">
                            <Ellipsis size={18} />
                          </summary>
                          <div className="plan-menu-popover" role="menu" aria-label="方案操作">
                            <div className="plan-menu-caption">
                              <small>正在查看</small>
                              <b>{viewedPlan.Creator?.name ? `${viewedPlan.Creator.name} · ` : ''}{viewedPlan.Title || '未命名方案'}</b>
                            </div>
                            {viewedPlan.ID !== event.CurrentPlan && event.CanSetCurrentPlan && (
                              <button type="button" role="menuitem" disabled={busy} onClick={() => updatePlan({ Plan: viewedPlan.ID, SetCurrent: true })}>
                                <Check size={16} />
                                <span><b>设为当前方案</b><small>所有参与者都会看到这个标记</small></span>
                              </button>
                            )}
                            {viewedPlan.Creator?.id === state.uid && (
                              <button
                                type="button"
                                role="menuitem"
                                className="danger"
                                disabled={busy}
                                onClick={() => {
                                  if (planMenu.current) planMenu.current.open = false
                                  setRemovePlan(viewedPlan)
                                }}
                              >
                                <Trash2 size={16} />
                                <span><b>删除方案</b><small>仅删除你生成的这一份</small></span>
                              </button>
                            )}
                          </div>
                        </details>
                      )}
                  </div>
                </div>
                <div className="plan-tabs" ref={planTabs} role="tablist" aria-label="查看方案">
                  {event.Plans.map((plan) => (
                    <PlanTab
                      key={plan.ID}
                      plan={plan}
                      today={today}
                      active={plan.ID === event.ActivePlan}
                      current={plan.ID === event.CurrentPlan}
                      disabled={busy}
                      onSelect={() => {
                        if (plan.ID !== event.ActivePlan) updatePlan({ Plan: plan.ID })
                      }}
                    />
                  ))}
                </div>
              </div>
            )}
            <div className="strategy-card">
              <div className="strategy-title">
                <div>
                  <SlidersHorizontal size={17} />
                  <b>按什么排序？</b>
                </div>
                <small>切换后自动用已找到的地点重新计算，不重复搜索</small>
              </div>
              <SortSelector value={options.sort} onChange={changeSort} disabled={searching || chatting || switchingPlan} />
              <div className="strategy-current">
                <Info size={14} />
                <span>{sortOptions.find((item) => item.value === options.sort)?.tip}</span>
              </div>
            </div>
            <div className={`advanced-search ${advancedOpen ? 'open' : ''}`}>
              <button className="advanced-toggle" onClick={() => setAdvancedOpen((value) => !value)}>
                <span>
                  <Settings2 size={16} />
                  <b>搜索条件</b>
                  <small>
                    关键词「{options.keyword || '由 AI 识别'}」· {options.traffic ? '路线锚点' : '地理中心'} · 新搜索取前{' '}
                    {options.count} 个{options.minRating > 0 ? ` · ${ratingLabel(options.minRating, options.minRatingExclusive)}` : ''}
                    {budgetLabel(options.minCost, options.maxCost, options.minCostExclusive, options.maxCostExclusive)
                      ? ` · ${budgetLabel(options.minCost, options.maxCost, options.minCostExclusive, options.maxCostExclusive)}`
                      : ''}
                  </small>
                </span>
                {advancedOpen ? <ChevronUp size={17} /> : <ChevronDown size={17} />}
              </button>
              {advancedOpen && (
                <div className="advanced-body">
                  <div className="advanced-grid">
                    <Field label="地点关键词">
                      <input
                        value={options.keyword}
                        onChange={(event) => {
                          editOption('keyword', event.target.value)
                          setActivePreset('')
                        }}
                        placeholder="如：KTV、羽毛球馆、江西菜"
                      />
                    </Field>
                    <Field label="候选数量">
                      <Select
                        value={options.count}
                        onChange={(event) => editOption('count', Number(event.target.value))}
                      >
                        {Array.from(new Set([3, 5, 8, 10, 15, 20, options.count])).sort((a, b) => a - b).map((value) => (
                          <option value={value} key={value}>
                            前 {value} 个
                          </option>
                        ))}
                      </Select>
                    </Field>
                    <Field label="最低评分" hint="0 为不限">
                      <input
                        type="number"
                        min="0"
                        max="5"
                        step="0.1"
                        inputMode="decimal"
                        value={options.minRating}
                        onChange={(event) =>
                          editOption('minRating', Math.min(5, Math.max(0, Number(event.target.value) || 0)), {
                            minRatingExclusive: false,
                          })
                        }
                        placeholder="如 4.5"
                      />
                    </Field>
                    <Field label="最低人均" hint="0 为不限">
                      <input
                        type="number"
                        min="0"
                        inputMode="decimal"
                        value={options.minCost}
                        onChange={(event) =>
                          editOption('minCost', Number(event.target.value) || 0, { minCostExclusive: false })
                        }
                        placeholder="如 60"
                      />
                    </Field>
                    <Field label="最高人均" hint="高德未返回价格时不纳入">
                      <input
                        type="number"
                        min="0"
                        inputMode="decimal"
                        value={options.maxCost}
                        onChange={(event) =>
                          editOption('maxCost', Number(event.target.value) || 0, { maxCostExclusive: false })
                        }
                        placeholder="如 120"
                      />
                    </Field>
                    <Field label="预计出发时间" hint="公交路线用">
                      <input
                        type="time"
                        value={options.departure}
                        onChange={(event) => editOption('departure', event.target.value)}
                      />
                    </Field>
                  </div>
                  <div className="advanced-bottom">
                    <button
                      type="button"
                      className={`toggle-option ${options.traffic ? 'on' : ''}`}
                      onClick={() => editOption('traffic', !options.traffic)}
                      aria-pressed={options.traffic}
                    >
                      <i>
                        <span />
                      </i>
                      <span>
                        <b>考虑交通公平</b>
                        <small>
                          {options.traffic
                            ? '市内沿路线选点，跨城优先比较沿途车站等枢纽周边的全员用时'
                            : '以所有人的地理中心为圆心搜索'}
                        </small>
                      </span>
                    </button>
                    <Button
                      icon={Search}
                      variant="dark"
                      loading={searching}
                      disabled={chatting || switchingPlan || !options.keyword.trim()}
                      onClick={() => runSearch()}
                    >
                      用当前条件搜索地点
                    </Button>
                  </div>
                  {!options.keyword.trim() && (
                    <small className="advanced-hint">输入关键词，或点上方灵感并直接问 AI。</small>
                  )}
                </div>
              )}
            </div>
            {searchError && (
              <div className="result-error">
                <CircleAlert size={17} />
                <div>
                  <b>这次没能算出路线</b>
                  <p>{searchError}</p>
                </div>
                <button onClick={() => setSearchError('')}>
                  <X size={15} />
                </button>
              </div>
            )}
            {searching ? (
              <div className="results-loading">
                <div className="skeleton title" />
                <div className="skeleton card" />
                <div className="skeleton card" />
                <p>
                  <LoaderCircle size={16} className="spin" /> 正在用高德逐一计算 {event.Guests.length} 位成员的路线…
                </p>
              </div>
            ) : result?.Candidates?.length ? (
              <div className="candidate-list">
                {result.Candidates.map((candidate, index) => (
                  <CandidateCard
                    key={candidate.Place.ID || index}
                    candidate={candidate}
                    rank={index}
                    event={event}
                    selected={selected?.Place.ID === candidate.Place.ID}
                    onSelect={() => {
                      setSelectedCandidate(candidate.Place.ID)
                      setHighlightGuest(null)
                    }}
                    highlightGuest={highlightGuest}
                    setHighlightGuest={setHighlightGuest}
                  />
                ))}
              </div>
            ) : (
              !searchError && (
                <div className="results-empty">
                  <div className="results-empty-visual">
                    <span>
                      <MapPin size={25} />
                    </span>
                    <i />
                    <i />
                    <i />
                  </div>
                  <h3>好地方，值得大家一起挑</h3>
                  <p>
                    上面点一个「KTV」或「羽毛球」灵感，再让 AI 帮我选地方；
                    <br className="desktop-only" />
                    也可以展开搜索条件，直接按最远成员、平均用时或方差比较候选地点。
                  </p>
                  <button
                    className="example-question"
                    onClick={() => {
                      pickPreset('KTV')
                      sendQuestion(prompts.KTV)
                    }}
                    disabled={chatting}
                  >
                    <Sparkles size={15} />“{prompts.KTV}” <span>试试这样问 →</span>
                  </button>
                </div>
              )
            )}
          </section>
        </div>
      </div>
      <div className="activity-footnote">
        <MapPin size={14} />
        <span>地点与路线来自高德地图。AI 只基于真实候选与路线推荐，线下营业、价格和预订以商家为准。</span>
        <span>
          <LockKeyhole size={14} />{' '}
          {event.Org === 0
            ? '好友活动的本次位置和内部选址仅你们两人可见'
            : '本次活动使用的位置对发起人、参与者和平台管理员可见'}
        </span>
      </div>
      <GuestManager
        open={managerOpen}
        onClose={() => setManagerOpen(false)}
        event={event}
        state={state}
        notify={notify}
        refresh={refresh}
        onChanged={async () => {
          setHighlightGuest(null)
          const latest = await fetchEvent(false)
          if (latest) setOptions((previous) => ({ ...previous, reuse: false }))
        }}
      />
      {isOwner && (
        <Confirm
          open={deleteOpen}
          title="删除活动？"
          text={`「${event.Title}」及所有参与人的本次位置、选址方案和讨论记录将永久删除，无法恢复。`}
          confirmText="删除活动"
          danger
          busy={deletingEvent}
          onClose={() => !deletingEvent && setDeleteOpen(false)}
          onConfirm={deleteEvent}
        />
      )}
      {canSetVisibility && (
        <EventVisibilityModal
          open={settingsOpen}
          onClose={() => setSettingsOpen(false)}
          event={event}
          notify={notify}
          onSaved={async () => {
            await fetchEvent(false)
            await refresh(true)
          }}
        />
      )}
      <Confirm
        open={!!removePlan}
        title="删除这个方案？"
        text={`「${removePlan?.Title || '未命名方案'}」和对应的聊天记录会从活动中永久删除。${removePlan?.ID === event.CurrentPlan ? '大家将暂时没有当前方案，' : ''}其他方案会保留，正在查看这份方案的成员会回到可用方案。`}
        confirmText="删除方案"
        cancelText="保留"
        danger
        busy={switchingPlan}
        onClose={() => !switchingPlan && setRemovePlan(null)}
        onConfirm={() => removePlan && updatePlan({ Plan: removePlan.ID }, true)}
      />
    </div>
  )
}
