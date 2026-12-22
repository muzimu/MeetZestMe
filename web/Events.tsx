import type { AppState, CreateEvent, Navigate, Notify, DialogProps, EventDetail, EventSummary } from './types.ts'
import React, { useEffect, useMemo, useState } from 'react'
import {
  ArrowRight,
  CalendarDays,
  Check,
  Clock3,
  Globe2,
  LockKeyhole,
  MapPin,
  Plus,
  Sparkles,
  UserPlus,
  Users,
} from 'lucide-react'
import { api, errorMessage } from './api.ts'
import { Avatar, AvatarStack, Button, EmptyState, Field, Modal, Select, isActiveRole, memberPlaceLabel } from './ui.tsx'

export function formatDate(value: string, withYear = false) {
  if (!value) return '时间待定'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const now = new Date()
  const options: Intl.DateTimeFormatOptions = {
    month: 'long',
    day: 'numeric',
    weekday: 'short',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }
  if (withYear || date.getFullYear() !== now.getFullYear()) options.year = 'numeric'
  return new Intl.DateTimeFormat('zh-CN', options).format(date)
}
export function formatPlanTime(unix: number, today: Date) {
  if (!unix) return ''
  const date = new Date(unix * 1000)
  const pad = (value: number) => String(value).padStart(2, '0')
  if (date.toDateString() === today.toDateString()) {
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`
  }
  const monthDay = `${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
  return date.getFullYear() === today.getFullYear() ? monthDay : `${date.getFullYear()}-${monthDay}`
}

export function eventOrganizationLabel(state: AppState, orgId: number) {
  if (orgId === 0) return '好友活动'
  if (orgId < 0) return '原组织已解散'
  return state.orgs.find((org) => org.id === orgId)?.name || '组织活动'
}

export function eventVisibilityLabel(value: string) {
  return value === 'public' ? '公开活动' : '未公开活动'
}

export function EventVisibilityBadge({ visibility }: { visibility: string }) {
  const isPublic = visibility === 'public'
  return (
    <span className={`event-visibility-badge ${isPublic ? 'public' : 'private'}`}>
      {isPublic ? <Globe2 size={12} /> : <LockKeyhole size={12} />}
      {eventVisibilityLabel(visibility)}
    </span>
  )
}

function EventVisibilityFields({
  visibility,
  onVisibility,
  details,
  onDetails,
  location,
  onLocation,
  contact,
  onContact,
}: {
  visibility: string
  onVisibility: (value: string) => void
  details: string
  onDetails: (value: string) => void
  location: string
  onLocation: (value: string) => void
  contact: string
  onContact: (value: string) => void
}) {
  return (
    <>
      <div className="field event-visibility-field">
        <span className="field-label">
          谁可以看到这场活动？
          <small>公开后无需登录即可在首页看到</small>
        </span>
        <div className="event-visibility-options" role="radiogroup" aria-label="活动公开范围">
          <button
            type="button"
            role="radio"
            aria-checked={visibility === 'private'}
            className={visibility === 'private' ? 'active' : ''}
            onClick={() => onVisibility('private')}
          >
            <span>
              <LockKeyhole size={17} />
            </span>
            <i>
              <b>未公开活动</b>
              <small>发起人和参与者可以查看并参与选址</small>
            </i>
            <em>{visibility === 'private' && <Check size={13} />}</em>
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={visibility === 'public'}
            className={visibility === 'public' ? 'active' : ''}
            onClick={() => onVisibility('public')}
          >
            <span>
              <Globe2 size={17} />
            </span>
            <i>
              <b>公开活动</b>
              <small>展示到首页，陌生人可查看详情并联系组织者</small>
            </i>
            <em>{visibility === 'public' && <Check size={13} />}</em>
          </button>
        </div>
      </div>
      {visibility === 'public' && (
        <div className="event-public-fields">
          <div className="public-fields-note">
            <Globe2 size={16} />
            <span>只公开下面的活动信息。参与人的出发位置、路线、选址方案和内部讨论仍保持私密。</span>
          </div>
          <Field label="活动详情" hint="必填，最多 2000 字">
            <textarea
              value={details}
              onChange={(event) => onDetails(event.target.value)}
              placeholder="活动内容、适合谁参加、需要准备什么、费用如何……"
              rows={4}
              maxLength={2000}
            />
          </Field>
          <div className="form-grid-two">
            <Field label="活动地点" hint="公开展示">
              <input
                value={location}
                onChange={(event) => onLocation(event.target.value)}
                placeholder="例如：西岸美术馆一层大厅"
                maxLength={120}
              />
            </Field>
            <Field label="组织者联系方式" hint="公开展示">
              <input
                value={contact}
                onChange={(event) => onContact(event.target.value)}
                placeholder="手机号、邮箱或微信号"
                maxLength={120}
              />
            </Field>
          </div>
        </div>
      )}
    </>
  )
}

export function CreateEventModal({
  open,
  onClose,
  state,
  onCreated,
  notify,
  preset = '',
  friendPreset = [],
}: DialogProps & {
  state: AppState
  onCreated: (id: number) => void
  notify: Notify
  preset?: string
  friendPreset?: number[]
}) {
  const orgs = state.orgs.filter((org) => isActiveRole(org.role))
  const friends = state.friends || []
  const friendPresetKey = friendPreset.join('|')
  const [orgId, setOrgId] = useState('')
  const [title, setTitle] = useState('')
  const [starts, setStarts] = useState('')
  const [visibility, setVisibility] = useState('private')
  const [details, setDetails] = useState('')
  const [location, setLocation] = useState('')
  const [contact, setContact] = useState('')
  const [guests, setGuests] = useState(new Set<number>())
  const [friendGuests, setFriendGuests] = useState(new Set<number>())
  const [ownerParticipates, setOwnerParticipates] = useState(true)
  const [allowGuestSetPlan, setAllowGuestSetPlan] = useState(true)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open) return
    const first = orgs[0]
    const availableFriends = new Set(friends.map((friend) => friend.id))
    const presetFriends = [...new Set(friendPreset)].filter((id) => availableFriends.has(id))
    setOrgId(presetFriends.length ? 'friends' : first ? String(first.id) : friends.length ? 'friends' : '')
    setTitle(preset ? `${preset}小聚` : '')
    const tomorrow = new Date(Date.now() + 86400000)
    tomorrow.setHours(19, 0, 0, 0)
    setStarts(
      `${tomorrow.getFullYear()}-${String(tomorrow.getMonth() + 1).padStart(2, '0')}-${String(tomorrow.getDate()).padStart(2, '0')}T19:00`,
    )
    setVisibility('private')
    setDetails('')
    setLocation('')
    setContact(state.users.find((user) => user.id === state.uid)?.email || '')
    setGuests(new Set())
    setFriendGuests(new Set(presetFriends))
    setOwnerParticipates(true)
    setAllowGuestSetPlan(true)
  }, [open, preset, friendPresetKey])
  const friendMode = orgId === 'friends'
  const friendPair = friendMode && friendGuests.size === 1
  const org = orgs.find((item) => String(item.id) === orgId)
  const members = org?.members?.filter((member) => isActiveRole(member.role)) || []
  const selfMember = members.some((member) => member.id === state.uid)
  const canParticipate = friendMode || selfMember
  const selfUser = state.users.find((item) => item.id === state.uid)
  const toggle = (id: number) =>
    setGuests((previous) => {
      const next = new Set(previous)
      next.has(id) ? next.delete(id) : next.add(id)
      return next
    })
  const toggleFriend = (id: number) =>
    setFriendGuests((previous) => {
      const next = new Set(previous)
      next.has(id) ? next.delete(id) : next.add(id)
      return next
    })
  async function submit(event: React.FormEvent) {
    event.preventDefault()
    if (!orgId) {
      notify('请先添加好友，或创建、加入一个组织', 'error')
      return
    }
    if (!title.trim()) {
      notify('给这次聚会起个名字吧', 'error')
      return
    }
    if (friendMode && friendGuests.size === 0) {
      notify('请至少选择一位好友', 'error')
      return
    }
    if (!friendMode && !(selfMember && ownerParticipates) && guests.size === 0) {
      notify('请至少选择一位参与人', 'error')
      return
    }
    if (visibility === 'public') {
      if (!details.trim()) {
        notify('请填写公开活动的活动详情', 'error')
        return
      }
      if (!location.trim()) {
        notify('请填写公开活动的活动地点', 'error')
        return
      }
      if (!contact.trim()) {
        notify('请填写组织者联系方式', 'error')
        return
      }
    }
    setBusy(true)
    try {
      const body = {
        Org: friendMode ? 0 : Number(orgId),
        Title: title.trim(),
        Starts: starts,
        Visibility: visibility,
        Details: details.trim(),
        Location: location.trim(),
        Contact: contact.trim(),
        Guests: friendMode ? [] : [...guests],
        Friends: friendMode ? [...friendGuests] : [],
        OwnerParticipates: canParticipate && ownerParticipates,
        AllowGuestSetPlan: allowGuestSetPlan,
      }
      const id = await api<number>('/api/event', {
        method: 'POST',
        body,
      })
      onCreated(id)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open={open} onClose={onClose} title="发起一场新聚会" size="medium">
      {orgs.length === 0 && friends.length === 0 ? (
        <EmptyState
          icon={UserPlus}
          title="先邀请几位伙伴"
          text="添加好友后可以直接发起双人活动，也可以多选好友自动组建新组织；你仍然可以创建或加入一个组织。"
        >
          <Button
            onClick={() => {
              onClose()
              window.location.hash = '#/friends'
            }}
          >
            去添加好友
          </Button>
        </EmptyState>
      ) : (
        <form className="form-stack" onSubmit={submit}>
          <Field label="给聚会起个名字">
            <input
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              placeholder="例如：周六羽毛球小分队"
              maxLength={60}
              autoFocus
            />
          </Field>
          <div className="form-grid-two">
            <Field label="所属组织">
              <Select
                value={orgId}
                onChange={(event) => {
                  setOrgId(event.target.value)
                  if (event.target.value !== 'friends') setGuests(new Set())
                }}
              >
                {friends.length > 0 && <option value="friends">我的好友</option>}
                {orgs.map((item) => (
                  <option value={item.id} key={item.id}>
                    {item.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="约定时间" hint="选填">
              <div className="input-with-icon">
                <CalendarDays size={17} />
                <input type="datetime-local" value={starts} onChange={(event) => setStarts(event.target.value)} />
              </div>
            </Field>
          </div>
          <EventVisibilityFields
            visibility={visibility}
            onVisibility={setVisibility}
            details={details}
            onDetails={setDetails}
            location={location}
            onLocation={setLocation}
            contact={contact}
            onContact={setContact}
          />
          <div className="field">
            <span className="field-label">
              谁会来参加？
              <small>
                {canParticipate ? '只为勾选的人计算路线和用时' : '平台管理员请选择活动成员'}
              </small>
            </span>
            <div className="member-select-grid">
              {canParticipate && (
                <button
                  type="button"
                  className={`member-option ${ownerParticipates ? 'checked' : ''}`}
                  onClick={() => {
                    if (ownerParticipates) setAllowGuestSetPlan(true)
                    setOwnerParticipates(!ownerParticipates)
                  }}
                  aria-pressed={ownerParticipates}
                >
                  <Avatar name={selfUser?.name} id={state.uid} avatar={selfUser?.avatar} />
                  <span>
                    <b>我（发起人）</b>
                    <small>{ownerParticipates ? '参加活动' : '仅组织，可设当前方案'}</small>
                  </span>
                  <i>{ownerParticipates && <Check size={13} />}</i>
                </button>
              )}
              {friendMode
                ? friends.map((friend) => (
                    <button
                      type="button"
                      key={friend.id}
                      className={`member-option ${friendGuests.has(friend.id) ? 'checked' : ''}`}
                      onClick={() => toggleFriend(friend.id)}
                      aria-pressed={friendGuests.has(friend.id)}
                    >
                      <Avatar name={friend.name} id={friend.id} avatar={friend.avatar} />
                      <span>
                        <b>{friend.name}</b>
                        <small>{memberPlaceLabel(friend)}</small>
                      </span>
                      <i>{friendGuests.has(friend.id) && <Check size={13} />}</i>
                    </button>
                  ))
                : members
                    .filter((member) => member.id !== state.uid)
                    .map((member) => (
                      <button
                        type="button"
                        key={member.id}
                        className={`member-option ${guests.has(member.id) ? 'checked' : ''}`}
                        onClick={() => toggle(member.id)}
                        aria-pressed={guests.has(member.id)}
                      >
                        <Avatar name={member.name} id={member.id} avatar={member.avatar} />
                        <span>
                          <b>{member.name}</b>
                          <small>{memberPlaceLabel(member)}</small>
                        </span>
                        <i>{guests.has(member.id) && <Check size={13} />}</i>
                      </button>
                    ))}
              {!friendMode && members.length === (selfMember ? 1 : 0) && (
                <div className="hint-box">组织里暂时还没有其他成员。分享邀请链接，邀请朋友加入后就能一起选址。</div>
              )}
            </div>
          </div>
          {friendMode && (
            <div className={`hint-box friend-event-rule ${friendPair ? 'pair' : ''}`}>
              {friendGuests.size === 0 && '选 1 位好友时，活动仅限你和这位好友。选 2 位及以上时会自动创建组织。'}
              {friendPair && '仅你和这位好友可查看内部选址。创建后无法追加其他人。'}
              {friendGuests.size > 1 &&
                `将自动创建新组织「${[
                  selfUser?.username,
                  ...[...friendGuests]
                    .map((id) => friends.find((friend) => friend.id === id)?.username)
                    .filter(Boolean),
                ].join('、')}」，你将成为组织管理员并可以修改组织名。`}
            </div>
          )}
          <button
            type="button"
            className={`toggle-option ${allowGuestSetPlan ? 'on' : ''}`}
            role="switch"
            aria-checked={allowGuestSetPlan}
            onClick={() => setAllowGuestSetPlan((allowed) => !allowed)}
          >
            <i><span /></i>
            <span>
              <b>允许参与者更改当前方案</b>
              <small>{allowGuestSetPlan ? '每位参与者都可以为大家选定方案' : '仅你可以为大家选定方案'}</small>
            </span>
          </button>
          <div className="modal-actions">
            <Button variant="ghost" onClick={onClose}>
              先不创建
            </Button>
            <Button type="submit" loading={busy} icon={Sparkles}>
              创建，并开始选址
            </Button>
          </div>
        </form>
      )}
    </Modal>
  )
}

export function EventVisibilityModal({
  open,
  onClose,
  event,
  notify,
  onSaved,
}: DialogProps & { event: EventDetail; notify: Notify; onSaved: () => void }) {
  const [visibility, setVisibility] = useState('private')
  const [details, setDetails] = useState('')
  const [location, setLocation] = useState('')
  const [contact, setContact] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open || !event) return
    setVisibility(event.Visibility === 'public' ? 'public' : 'private')
    setDetails(event.Details || '')
    setLocation(event.Location || '')
    setContact(event.Contact || '')
  }, [open, event?.ID])
  async function submit(submitEvent: React.FormEvent) {
    submitEvent.preventDefault()
    if (visibility === 'public' && (!details.trim() || !location.trim() || !contact.trim())) {
      notify('公开活动需要填写活动详情、活动地点和组织者联系方式', 'error')
      return
    }
    setBusy(true)
    try {
      await api(`/api/event/${event.ID}/visibility`, {
        method: 'POST',
        body: {
          Visibility: visibility,
          Details: details.trim(),
          Location: location.trim(),
          Contact: contact.trim(),
        },
      })
      await onSaved()
      notify(
        visibility === 'public'
          ? '已公开到首页，陌生人现在可以查看详情'
          : '已改为未公开活动，公开页面不再展示',
      )
      onClose()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      open={open && !!event}
      onClose={busy ? undefined : onClose}
      title="公开范围与活动详情"
      size="medium"
    >
      {event && (
        <form className="form-stack" onSubmit={submit}>
          <EventVisibilityFields
            visibility={visibility}
            onVisibility={setVisibility}
            details={details}
            onDetails={setDetails}
            location={location}
            onLocation={setLocation}
            contact={contact}
            onContact={setContact}
          />
          <div className="modal-actions">
            <Button variant="ghost" onClick={onClose} disabled={busy}>
              取消
            </Button>
            <Button type="submit" loading={busy} icon={visibility === 'public' ? Globe2 : LockKeyhole}>
              保存公开设置
            </Button>
          </div>
        </form>
      )}
    </Modal>
  )
}

export function EventCard({
  event,
  state,
  onOpen,
  featured = false,
}: {
  event: EventSummary
  state: AppState
  onOpen: (id: number) => void
  featured?: boolean
}) {
  const owner = state.users.find((item) => item.id === event.owner)
  const date = event.starts ? new Date(event.starts) : null
  return (
    <button className={`event-card ${featured ? 'event-card-featured' : ''}`} onClick={() => onOpen(event.id)}>
      <div className="event-date">
        <b>{date ? date.getDate() : '·'}</b>
        <span>{date ? `${date.getMonth() + 1} 月` : '待定'}</span>
      </div>
      <div className="event-card-main">
        <span className="event-card-labels">
          <span className="event-org">
            <i /> {eventOrganizationLabel(state, event.org)}
          </span>
          <EventVisibilityBadge visibility={event.visibility} />
        </span>
        <h3>{event.title}</h3>
        <div className="event-meta">
          <span>
            <Clock3 size={14} />
            {formatDate(event.starts)}
          </span>
          <span>
            <Users size={14} />
            {event.count} 人参与
          </span>
        </div>
      </div>
      <div className="event-card-side">
        <AvatarStack users={event.participants || []} max={3} />
        <span className="round-arrow">
          <ArrowRight size={17} />
        </span>
      </div>
    </button>
  )
}

export default function EventsPage({
  state,
  navigate,
  onCreate,
}: {
  state: AppState
  navigate: Navigate
  onCreate: CreateEvent
}) {
  const [scope, setScope] = useState('all')
  const now = Date.now()
  const events = state.events.filter(
    (event) =>
      scope === 'all' ||
      (scope === 'upcoming'
        ? !event.starts || new Date(event.starts).getTime() >= now - 7200000
        : event.starts && new Date(event.starts).getTime() < now - 7200000),
  )
  return (
    <div className="page-wrap">
      <header className="page-title-row">
        <div>
          <h1>我们的聚会</h1>
          <p>每一场见面，都值得被好好安排。</p>
        </div>
        <Button icon={Plus} onClick={() => onCreate()}>
          发起活动
        </Button>
      </header>
      <div className="filter-tabs">
        <button className={scope === 'all' ? 'active' : ''} onClick={() => setScope('all')}>
          全部 <i>{state.events.length}</i>
        </button>
        <button className={scope === 'upcoming' ? 'active' : ''} onClick={() => setScope('upcoming')}>
          即将到来
        </button>
        <button className={scope === 'past' ? 'active' : ''} onClick={() => setScope('past')}>
          往期相聚
        </button>
      </div>
      {events.length ? (
        <div className="events-grid">
          {events.map((event, index) => (
            <EventCard
              key={event.id}
              event={event}
              state={state}
              onOpen={(id) => navigate('activity', id)}
              featured={index === 0}
            />
          ))}
        </div>
      ) : (
        <EmptyState
          icon={CalendarDays}
          title="这里还没有聚会"
          text="从一场小小的见面开始吧。你可以选一个组织，邀请几位伙伴，让 AI 帮大家寻找最合适的聚会点。"
        >
          <Button icon={Plus} onClick={() => onCreate()}>
            发起第一场聚会
          </Button>
        </EmptyState>
      )}
    </div>
  )
}
