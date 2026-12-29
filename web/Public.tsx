import type { Navigate, PublicEvent } from './types.ts'
import React, { useEffect, useState } from 'react'
import {
  ArrowLeft,
  ArrowRight,
  CalendarDays,
  ChevronRight,
  Clock3,
  Copy,
  Globe2,
  LogIn,
  Mail,
  MapPin,
  Phone,
  Plus,
  ShieldCheck,
  Sparkles,
  UserRound,
} from 'lucide-react'
import { api, errorMessage } from './api.ts'
import About from './About.tsx'
import { formatDate } from './Events.tsx'
import { Button, EmptyState, Logo, Spinner } from './ui.tsx'

export function upcomingPublicEvents(events: PublicEvent[] = []) {
  const now = Date.now()
  return [...events]
    .filter((event) => !event.starts || new Date(event.starts).getTime() >= now - 7200000)
    .sort((left, right) => {
      const leftTime = left.starts ? new Date(left.starts).getTime() : Number.POSITIVE_INFINITY
      const rightTime = right.starts ? new Date(right.starts).getTime() : Number.POSITIVE_INFINITY
      return leftTime - rightTime || right.id - left.id
    })
}

export function PublicEventCard({ event, onOpen }: { event: PublicEvent; onOpen: (id: number) => void }) {
  const date = event.starts ? new Date(event.starts) : null
  const validDate = date && !Number.isNaN(date.getTime())
  return (
    <button className="public-event-card" onClick={() => onOpen(event.id)}>
      <span className="public-event-date">
        <b>{validDate ? date.getDate() : '·'}</b>
        <small>{validDate ? `${date.getMonth() + 1} 月` : '待定'}</small>
      </span>
      <span className="public-event-main">
        <span className="public-event-labels">
          <i>
            <Globe2 size={12} /> 公开活动
          </i>
          <small>{event.organization_name || '好友活动'}</small>
        </span>
        <strong>{event.title}</strong>
        <span className="public-event-summary">{event.details}</span>
        <span className="public-event-meta">
          <span>
            <Clock3 size={13} /> {formatDate(event.starts)}
          </span>
          <span>
            <MapPin size={13} /> {event.location}
          </span>
        </span>
      </span>
      <span className="public-event-arrow">
        <ArrowRight size={17} />
      </span>
    </button>
  )
}

export function PublicEventsSection({
  events = [],
  onOpen,
  onBrowse,
  limit = 3,
}: {
  events?: PublicEvent[]
  onOpen: (id: number) => void
  onBrowse: () => void
  limit?: number
}) {
  const upcoming = upcomingPublicEvents(events)
  const visible = upcoming.slice(0, limit)
  return (
    <section className="public-home-section">
      <div className="section-heading">
        <div>
          <span className="public-section-kicker">
            <Globe2 size={14} /> 面向所有人
          </span>
          <h2>公开活动</h2>
        </div>
        <button className="text-link" onClick={onBrowse}>
          查看全部 <ChevronRight size={15} />
        </button>
      </div>
      {visible.length ? (
        <div className="public-event-grid">
          {visible.map((event) => (
            <PublicEventCard key={event.id} event={event} onOpen={onOpen} />
          ))}
        </div>
      ) : (
        <div className="public-events-empty">
          <span>
            <Sparkles size={18} />
          </span>
          <div>
            <b>暂时没有公开活动</b>
            <p>发起活动时选择“公开到首页”，陌生人也能看到详情并联系组织者。</p>
          </div>
        </div>
      )}
    </section>
  )
}

export function PublicExplorePage({
  events = [],
  loading = false,
  error = '',
  onRetry,
  onOpen,
  navigate,
}: {
  events?: PublicEvent[]
  loading?: boolean
  error?: string
  onRetry?: () => void
  onOpen: (id: number) => void
  navigate: Navigate
}) {
  const upcoming = upcomingPublicEvents(events)
  return (
    <div className="page-wrap public-page">
      <header className="page-title-row public-title-row">
        <div>
          <span className="public-section-kicker">
            <Globe2 size={14} /> 无需加入组织
          </span>
          <h1>发现公开活动</h1>
          <p>活动详情与组织者联系方式由发起人主动公开；参与者位置和选址方案不会展示。</p>
        </div>
        <Button variant="soft" icon={ArrowLeft} onClick={() => navigate('home')}>
          返回首页
        </Button>
      </header>
      {loading ? (
        <Spinner label="正在寻找公开活动…" />
      ) : error ? (
        <EmptyState
          icon={Globe2}
          title="暂时无法加载公开活动"
          text={error}
          action={<Button onClick={onRetry}>重新加载</Button>}
        >
        </EmptyState>
      ) : upcoming.length ? (
        <div className="public-event-grid public-event-grid-wide">
          {upcoming.map((event) => (
            <PublicEventCard key={event.id} event={event} onOpen={onOpen} />
          ))}
        </div>
      ) : (
        <EmptyState
          icon={CalendarDays}
          title="还没有公开活动"
          text="公开活动会出现在这里。登录后创建或加入组织，即可发起并选择是否公开。"
          action={
            <Button icon={Plus} onClick={() => navigate('home')}>
              回到首页
            </Button>
          }
        />
      )}
    </div>
  )
}

function contactLink(contact: string) {
  const value = String(contact || '').trim()
  const email = value.match(/[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i)
  if (email) return { href: `mailto:${email[0]}`, label: '发送邮件', icon: Mail }
  const phone = value.replace(/[^\d+]/g, '')
  if (/^\+?\d{7,15}$/.test(phone)) return { href: `tel:${phone}`, label: '拨打电话', icon: Phone }
  return null
}

async function copyText(value: string) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(value)
    return
  }
  const area = document.createElement('textarea')
  area.value = value
  area.style.position = 'fixed'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.select()
  const copied = document.execCommand('copy')
  area.remove()
  if (!copied) throw new Error('copy failed')
}

export function PublicActivity({
  eventId,
  navigate,
  onLogin,
  authenticated = false,
}: {
  eventId: number
  navigate: Navigate
  onLogin: () => void
  authenticated?: boolean
}) {
  const [event, setEvent] = useState<PublicEvent | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)

  async function load() {
    setLoading(true)
    setError('')
    try {
      setEvent(await api<PublicEvent>(`/api/public/events/${eventId}`, { auth: false }))
    } catch (issue) {
      setError(errorMessage(issue))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
  }, [eventId])

  async function copyContact() {
    if (!event?.contact) return
    try {
      await copyText(event.contact)
      setCopied(true)
      setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopied(false)
    }
  }

  if (loading)
    return (
      <div className="page-wrap">
        <Spinner label="正在打开公开活动…" />
      </div>
    )
  if (!event)
    return (
      <div className="page-wrap">
        <EmptyState
          icon={Globe2}
          title="没有找到这场公开活动"
          text={error || '它可能已改为未公开，或不再对外展示。'}
          action={
            <Button icon={ArrowLeft} onClick={() => navigate('home')}>
              返回首页
            </Button>
          }
        />
      </div>
    )

  const link = contactLink(event.contact)
  const ContactIcon = link?.icon || UserRound
  return (
    <div className="page-wrap public-detail-page">
      <button className="back-link" onClick={() => navigate('home')}>
        <ArrowLeft size={15} /> 返回首页
      </button>
      <article className="public-detail-card">
        <header className="public-detail-head">
          <span className="public-event-labels">
            <i>
              <Globe2 size={12} /> 公开活动
            </i>
            <small>{event.organization_name || '好友活动'}</small>
          </span>
          <h1>{event.title}</h1>
          <p>
            由 <b>{event.organizer_name || '活动组织者'}</b> 发起，欢迎先了解活动详情，再联系组织者确认参加。
          </p>
          <div className="public-detail-facts">
            <span>
              <CalendarDays size={17} />
              <i>
                <small>活动时间</small>
                <b>{formatDate(event.starts, true)}</b>
              </i>
            </span>
            <span>
              <MapPin size={17} />
              <i>
                <small>活动地点</small>
                <b>{event.location}</b>
              </i>
            </span>
          </div>
        </header>
        <div className="public-detail-layout">
          <section className="public-detail-copy">
            <span className="public-section-kicker">
              <Sparkles size={14} /> 活动详情
            </span>
            <h2>这场活动会发生什么？</h2>
            <p>{event.details}</p>
            <div className="public-privacy-note">
              <ShieldCheck size={18} />
              <div>
                <b>公开的只是活动信息</b>
                <p>参与人的出发位置、个人路线、AI 选址方案与内部讨论不会显示在公开页面。</p>
              </div>
            </div>
          </section>
          <aside className="public-contact-card">
            <span className="public-contact-icon">
              <ContactIcon size={21} />
            </span>
            <small>组织者联系方式</small>
            <h2>{event.organizer_name || '活动组织者'}</h2>
            <div className="public-contact-value">{event.contact}</div>
            <div className="public-contact-actions">
              {link && (
                <a className="btn btn-primary" href={link.href}>
                  <ContactIcon size={17} /> {link.label}
                </a>
              )}
              <Button variant={link ? 'soft' : 'primary'} icon={Copy} onClick={copyContact}>
                {copied ? '已复制' : '复制联系方式'}
              </Button>
            </div>
            <p>联系时请说明想参加的活动。是否接受报名及具体安排，以组织者确认为准。</p>
            {!authenticated && onLogin && (
              <button className="public-login-link" onClick={onLogin}>
                <LogIn size={14} /> 登录 / 注册后发起自己的活动
              </button>
            )}
          </aside>
        </div>
      </article>
    </div>
  )
}

type GuestActions = { navigate: Navigate; onLogin: () => void; onCreate: () => void }

function GuestShell({ children, navigate, onLogin, onCreate }: GuestActions & { children: React.ReactNode }) {
  return (
    <div className="public-shell">
      <header className="public-nav">
        <button className="public-brand" onClick={() => navigate('home')} aria-label="返回碰个面首页">
          <Logo />
        </button>
        <nav>
          <button onClick={() => navigate('home')}>发现活动</button>
          <button onClick={() => navigate('about')}>关于</button>
          <button className="public-nav-create" onClick={onCreate}>
            <Plus size={17} /> 发起活动
          </button>
          <Button icon={LogIn} onClick={onLogin}>
            登录 / 注册
          </Button>
        </nav>
      </header>
      {children}
      <footer className="public-footer">
        <Logo compact />
        <p>公开活动可自由浏览；个人位置与活动内部方案始终只在参与者范围内可见。</p>
      </footer>
    </div>
  )
}

function PublicLanding({
  events,
  loading,
  error,
  onRetry,
  navigate,
  onLogin,
  onCreate,
}: GuestActions & { events: PublicEvent[]; loading: boolean; error: string; onRetry: () => void }) {
  const upcoming = upcomingPublicEvents(events)
  return (
    <main className="public-landing">
      <section className="public-hero page-wrap">
        <div className="public-hero-copy">
          <span className="public-hero-kicker">
            <Sparkles size={14} /> 不用先注册，也不用先加入组织
          </span>
          <h1>
            先看看，
            <br />
            <em>下一场和谁见面。</em>
          </h1>
          <p>公开活动会展示时间、地点、活动详情和组织者联系方式。看到感兴趣的安排，直接联系组织者申请参加。</p>
          <div className="public-hero-actions">
            <Button size="lg" icon={Globe2} onClick={() => document.getElementById('public-feed')?.scrollIntoView()}>
              浏览公开活动
            </Button>
            <Button size="lg" variant="soft" icon={Plus} onClick={onCreate}>
              我也要发起
            </Button>
          </div>
        </div>
        <div className="public-hero-board" aria-hidden="true">
          <span className="public-board-pin">
            <MapPin size={25} />
          </span>
          <div className="public-board-card one">
            <Globe2 size={17} />
            <span>
              <b>公开活动</b>
              <small>陌生人也能看到</small>
            </span>
          </div>
          <div className="public-board-card two">
            <UserRound size={17} />
            <span>
              <b>联系组织者</b>
              <small>确认后再参加</small>
            </span>
          </div>
          <div className="public-board-card three">
            <ShieldCheck size={17} />
            <span>
              <b>位置仍保密</b>
              <small>只公开活动信息</small>
            </span>
          </div>
        </div>
      </section>
      <section className="page-wrap public-feed" id="public-feed">
        <div className="section-heading public-feed-heading">
          <div>
            <span className="public-section-kicker">
              <Globe2 size={14} /> 所有人可见
            </span>
            <h2>正在公开的活动</h2>
          </div>
          {!loading && !error && <span className="public-count">{upcoming.length} 场</span>}
        </div>
        {loading ? (
          <Spinner label="正在寻找公开活动…" />
        ) : error ? (
          <EmptyState
            icon={Globe2}
            title="公开活动暂时没有加载出来"
            text={error}
            action={<Button onClick={onRetry}>重新加载</Button>}
          />
        ) : upcoming.length ? (
          <div className="public-event-grid public-event-grid-wide">
            {upcoming.map((event) => (
              <PublicEventCard key={event.id} event={event} onOpen={(id) => navigate('public', id)} />
            ))}
          </div>
        ) : (
          <EmptyState
            icon={CalendarDays}
            title="暂时还没有公开活动"
            text="登录后创建或加入组织，就可以发起活动，并选择公开到首页让更多人看到。"
            action={
              <Button icon={LogIn} onClick={onLogin}>
                登录后发起活动
              </Button>
            }
          />
        )}
      </section>
      <section className="page-wrap public-how">
        <div className="section-heading">
          <div>
            <span className="public-section-kicker">从看到，到见面</span>
            <h2>公开活动怎么参加？</h2>
          </div>
        </div>
        <div className="public-how-grid">
          <article>
            <span>01</span>
            <Globe2 size={21} />
            <h3>浏览公开详情</h3>
            <p>无需登录即可查看活动时间、地点、介绍和组织者公开的联系方式。</p>
          </article>
          <article>
            <span>02</span>
            <UserRound size={21} />
            <h3>联系组织者</h3>
            <p>复制联系方式或直接拨号、发邮件，说明想参加的活动并确认名额与安排。</p>
          </article>
          <article>
            <span>03</span>
            <ShieldCheck size={21} />
            <h3>加入后再讨论细节</h3>
            <p>报名是否通过由组织者决定，你的出发位置与路线不会被公开。</p>
          </article>
        </div>
      </section>
    </main>
  )
}

export function GuestPortal({
  route,
  navigate,
  onLogin,
  onCreate,
}: GuestActions & { route: { name: string; id: string | number } }) {
  const [events, setEvents] = useState<PublicEvent[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const detailRoute = route.name === 'public' && route.id

  async function load() {
    setLoading(true)
    setError('')
    try {
      setEvents(await api<PublicEvent[]>('/api/public/events', { auth: false }))
    } catch (issue) {
      setError(errorMessage(issue))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!detailRoute) load()
  }, [detailRoute])

  let page
  if (detailRoute) {
    page = <PublicActivity eventId={Number(route.id)} navigate={navigate} onLogin={onLogin} />
  } else if (route.name === 'explore') {
    page = (
      <PublicExplorePage
        events={events}
        loading={loading}
        error={error}
        onRetry={load}
        onOpen={(id) => navigate('public', id)}
        navigate={navigate}
      />
    )
  } else if (route.name === 'about') {
    page = <About />
  } else {
    page = (
      <PublicLanding
        events={events}
        loading={loading}
        error={error}
        onRetry={load}
        navigate={navigate}
        onLogin={onLogin}
        onCreate={onCreate}
      />
    )
  }
  return (
    <GuestShell navigate={navigate} onLogin={onLogin} onCreate={onCreate}>
      {page}
    </GuestShell>
  )
}
