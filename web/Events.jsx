import React, { useEffect, useMemo, useState } from 'react'
import { ArrowRight, CalendarDays, Check, Clock3, MapPin, Plus, Sparkles, Users, X } from 'lucide-react'
import { api } from './api.js'
import { Avatar, AvatarStack, Button, EmptyState, Field, Modal, Select, isActiveRole, memberPlaceLabel } from './ui.jsx'

export function formatDate(value, withYear = false) {
  if (!value) return '时间待定'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const now = new Date()
  const options = { month: 'long', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit', hour12: false }
  if (withYear || date.getFullYear() !== now.getFullYear()) options.year = 'numeric'
  return new Intl.DateTimeFormat('zh-CN', options).format(date)
}
export function timeAgo(unix) {
  if (!unix) return ''
  const seconds = Math.max(0, Math.floor(Date.now() / 1000 - unix))
  if (seconds < 60) return '刚刚'
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} 小时前`
  return formatDate(new Date(unix * 1000).toISOString())
}

export function CreateEventModal({ open, onClose, state, onCreated, notify, preset = '' }) {
  const orgs = state.orgs.filter((org) => isActiveRole(org.role))
  const [orgId, setOrgId] = useState('')
  const [title, setTitle] = useState('')
  const [starts, setStarts] = useState('')
  const [guests, setGuests] = useState(new Set())
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open) return
    const first = orgs[0]
    setOrgId(first ? String(first.id) : '')
    setTitle(preset ? `${preset}小聚` : '')
    const tomorrow = new Date(Date.now() + 86400000)
    tomorrow.setHours(19, 0, 0, 0)
    setStarts(
      `${tomorrow.getFullYear()}-${String(tomorrow.getMonth() + 1).padStart(2, '0')}-${String(tomorrow.getDate()).padStart(2, '0')}T19:00`,
    )
    setGuests(new Set())
  }, [open, preset])
  const org = orgs.find((item) => String(item.id) === orgId)
  const members = org?.members?.filter((member) => isActiveRole(member.role)) || []
  const selfMember = members.some((member) => member.id === state.uid)
  const selfUser = state.users.find((item) => item.id === state.uid)
  const toggle = (id) =>
    setGuests((previous) => {
      const next = new Set(previous)
      next.has(id) ? next.delete(id) : next.add(id)
      return next
    })
  async function submit(event) {
    event.preventDefault()
    if (!orgId) {
      notify('请先创建或加入一个组织', 'error')
      return
    }
    if (!title.trim()) {
      notify('给这次聚会起个名字吧', 'error')
      return
    }
    if (!selfMember && guests.size === 0) {
      notify('请至少选择一位参与人', 'error')
      return
    }
    setBusy(true)
    try {
      const id = await api('/api/event', {
        method: 'POST',
        body: { Org: Number(orgId), Title: title.trim(), Starts: starts, Guests: [...guests] },
      })
      onCreated(id)
    } catch (error) {
      notify(error.message, 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open={open} onClose={onClose} title="发起一场新聚会" eyebrow="A NEW GATHERING" size="medium">
      {orgs.length === 0 ? (
        <EmptyState
          icon={Users}
          title="先找到你的圈子"
          text="活动需要属于一个组织。创建组织或通过邀请加入后，就能邀请伙伴一起选址。"
        >
          <Button
            onClick={() => {
              onClose()
              window.location.hash = '#/organizations'
            }}
          >
            去组织与成员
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
                  setGuests(new Set())
                }}
              >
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
          <div className="field">
            <span className="field-label">
              谁会来参加？<small>{selfMember ? '你已自动加入，可再添加组织伙伴' : '平台管理员请选择活动成员'}</small>
            </span>
            <div className="member-select-grid">
              {selfMember && (
                <div className="member-option checked disabled">
                  <Avatar name={selfUser?.name} id={state.uid} avatar={selfUser?.avatar} />
                  <span>
                    <b>我（发起人）</b>
                    <small>必选</small>
                  </span>
                  <i>
                    <Check size={13} />
                  </i>
                </div>
              )}
              {members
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
              {members.length === (selfMember ? 1 : 0) && (
                <div className="hint-box">组织里暂时还没有其他成员。分享邀请链接，邀请朋友加入后就能一起选址。</div>
              )}
            </div>
          </div>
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

export function EventCard({ event, state, onOpen, featured = false }) {
  const org = state.orgs.find((item) => item.id === event.org)
  const owner = state.users.find((item) => item.id === event.owner)
  const members = org?.members?.filter((member) => isActiveRole(member.role)) || []
  const date = event.starts ? new Date(event.starts) : null
  return (
    <button className={`event-card ${featured ? 'event-card-featured' : ''}`} onClick={() => onOpen(event.id)}>
      <div className="event-date">
        <b>{date ? date.getDate() : '·'}</b>
        <span>{date ? `${date.getMonth() + 1} 月` : '待定'}</span>
      </div>
      <div className="event-card-main">
        <span className="event-org">
          <i /> {org?.name || '组织活动'}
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
        <AvatarStack users={members.slice(0, Math.max(event.count, 1))} max={3} />
        <span className="round-arrow">
          <ArrowRight size={17} />
        </span>
      </div>
    </button>
  )
}

export default function EventsPage({ state, navigate, onCreate }) {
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
          <span className="eyebrow">GATHERINGS</span>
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
