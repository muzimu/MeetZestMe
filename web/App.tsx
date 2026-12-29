import type { AppState, Toast, CreateEvent, Navigate } from './types.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Bot,
  CalendarDays,
  ChevronRight,
  Home,
  Info,
  LogOut,
  Menu,
  Plus,
  ShieldCheck,
  Sparkles,
  UserPlus,
  UserRound,
  Users,
  X,
} from 'lucide-react'
import { api, ApiError, errorMessage, session } from './api.ts'
import Auth, { SetPasswordModal } from './Auth.tsx'
import HomePage from './Home.tsx'
import Organizations from './Organizations.tsx'
import EventsPage, { CreateEventModal } from './Events.tsx'
import Activity from './Activity.tsx'
import Profile, { Onboarding } from './Profile.tsx'
import Friends from './Friends.tsx'
import Admin from './Admin.tsx'
import About from './About.tsx'
import { GuestPortal, PublicActivity, PublicExplorePage } from './Public.tsx'
import { Avatar, Button, Logo, Spinner, Toasts } from './ui.tsx'

function parseRoute() {
  const raw = window.location.hash.replace(/^#\/?/, '')
  const [name = 'home', id = ''] = raw.split('/')
  const known = ['home', 'events', 'activity', 'public', 'explore', 'friends', 'organizations', 'profile', 'admin', 'about']
  return { name: known.includes(name) ? name : 'home', id: id ? Number(id) || id : '' }
}

class ScreenBoundary extends React.Component<React.PropsWithChildren, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  render() {
    if (this.state.failed)
      return (
        <div className="page-wrap">
          <div className="empty">
            <span className="empty-icon">
              <Sparkles size={24} />
            </span>
            <h3>这个页面暂时迷路了</h3>
            <p>刷新一下，让我们重新找到彼此。</p>
            <Button onClick={() => window.location.reload()}>刷新页面</Button>
          </div>
        </div>
      )
    return this.props.children
  }
}

function AppShell({
  state,
  route,
  navigate,
  onCreate,
  onLogout,
  children,
}: {
  state: AppState
  route: ReturnType<typeof parseRoute>
  navigate: Navigate
  onCreate: CreateEvent
  onLogout: () => void
  children: React.ReactNode
}) {
  const [mobileMenu, setMobileMenu] = useState(false)
  const me = state.users.find((user) => user.id === state.uid) || { id: state.uid, name: '', avatar: '' }
  const nav = [
    { key: 'home', label: '首页', icon: Home },
    { key: 'events', label: '我们的聚会', icon: CalendarDays },
    { key: 'friends', label: '好友', icon: UserPlus },
    { key: 'organizations', label: '组织与伙伴', icon: Users },
    { key: 'profile', label: '我的', icon: UserRound },
    ...(state.admin ? [{ key: 'admin', label: '平台管理', icon: ShieldCheck }] : []),
  ]
  return (
    <div className="app-shell">
      <aside className={`sidebar ${mobileMenu ? 'mobile-open' : ''}`}>
        <div className="sidebar-top">
          <Logo />
          <button className="sidebar-close" onClick={() => setMobileMenu(false)} aria-label="关闭菜单">
            <X size={19} />
          </button>
        </div>
        <div className="sidebar-workspace-label">我的空间</div>
        <nav className="sidebar-nav">
          {nav.map((item) => (
            <button
              key={item.key}
              className={route.name === item.key ? 'active' : ''}
              onClick={() => {
                navigate(item.key)
                setMobileMenu(false)
              }}
            >
              <item.icon size={19} />
              <span>{item.label}</span>
              {route.name === item.key && <i />}
            </button>
          ))}
          <button
            className={route.name === 'about' ? 'active' : ''}
            onClick={() => {
              navigate('about')
              setMobileMenu(false)
            }}
          >
            <Info size={19} />
            <span>关于</span>
            {route.name === 'about' && <i />}
          </button>
        </nav>
        <button
          className="sidebar-create"
          onClick={() => {
            onCreate()
            setMobileMenu(false)
          }}
        >
          <span>
            <Plus size={20} />
          </span>
          <div>
            <b>发起一场聚会</b>
          </div>
          <ChevronRight size={16} />
        </button>
        <div className="sidebar-bottom">
          <div className="sidebar-mini-ai">
            <span>
              <Sparkles size={15} />
            </span>
            <div>
              <b>今天想见谁？</b>
              <small>大家一起选，见面不绕路</small>
            </div>
          </div>
          <button
            className="sidebar-user"
            onClick={() => {
              navigate('profile')
              setMobileMenu(false)
            }}
          >
            <Avatar name={me.name} id={me.id} avatar={me.avatar} />
            <div>
              <b>{me.name}</b>
              <small>
                {state.admin
                  ? '平台管理员'
                  : state.orgs.some((org) => org.role === 'admin')
                    ? '组织管理员 / 成员'
                    : '碰个面成员'}
              </small>
            </div>
            <ChevronRight size={15} />
          </button>
          <button className="sidebar-logout" onClick={onLogout}>
            <LogOut size={16} /> 退出登录
          </button>
        </div>
      </aside>
      {mobileMenu && <button className="sidebar-scrim" onClick={() => setMobileMenu(false)} aria-label="关闭菜单" />}
      <div className="app-main">
        <header className="mobile-top">
          <button onClick={() => setMobileMenu(true)} aria-label="打开菜单">
            <Menu size={21} />
          </button>
          <Logo compact />
          <div className="mobile-top-right">
            <button
              className="mobile-ai-chip"
              onClick={() => (state.events[0] ? navigate('activity', state.events[0].id) : onCreate())}
            >
              <Sparkles size={14} /> AI 选址
            </button>
            <button onClick={() => navigate('profile')} aria-label="我的">
              <Avatar name={me.name} id={me.id} avatar={me.avatar} />
            </button>
          </div>
        </header>
        <ScreenBoundary key={`${route.name}-${route.id}`}>{children}</ScreenBoundary>
      </div>
      <nav className="mobile-nav" aria-label="主导航">
        {nav
          .filter((item) => ['home', 'events', 'friends', 'organizations'].includes(item.key) || (state.admin && item.key === 'admin'))
          .map((item) => (
            <button
              key={item.key}
              className={
                route.name === item.key || (item.key === 'events' && route.name === 'activity') ? 'active' : ''
              }
              onClick={() => navigate(item.key)}
            >
              <item.icon size={20} />
              <span>{item.key === 'events' ? '聚会' : item.label}</span>
            </button>
          ))}
        <button className={route.name === 'about' ? 'active' : ''} onClick={() => navigate('about')}>
          <Info size={20} />
          <span>关于</span>
        </button>
        <button className={route.name === 'profile' ? 'active' : ''} onClick={() => navigate('profile')}>
          <UserRound size={20} />
          <span>我的</span>
        </button>
        {state.admin && (
          <button className={route.name === 'admin' ? 'active' : ''} onClick={() => navigate('admin')}>
            <ShieldCheck size={20} />
            <span>管理</span>
          </button>
        )}
        {['home', 'events', 'friends', 'organizations'].includes(route.name) && (
          <button className="mobile-fab" onClick={() => onCreate()} aria-label="发起新聚会">
            <Plus size={23} />
          </button>
        )}
      </nav>
    </div>
  )
}

export default function App() {
  const [ready, setReady] = useState(false)
  const [state, setState] = useState<AppState | null>(null)
  const [route, setRoute] = useState(parseRoute)
  const [toasts, setToasts] = useState<Toast[]>([])
  const [createOpen, setCreateOpen] = useState(false)
  const [createPreset, setCreatePreset] = useState('')
  const [createFriendIds, setCreateFriendIds] = useState<number[]>([])
  const [onboardingClosed, setOnboardingClosed] = useState(false)
  const [passwordSetupDismissed, setPasswordSetupDismissed] = useState(false)
  const [invite, setInvite] = useState(() => new URLSearchParams(window.location.search).get('invite') || '')
  const [authOpen, setAuthOpen] = useState(
    () => Boolean(new URLSearchParams(window.location.search).get('invite')),
  )
  const inviteHandled = useRef(false)
  const toastId = useRef(0)
  function dismiss(id: number) {
    setToasts((items) => items.filter((item) => item.id !== id))
  }
  function notify(message: string, type = 'success') {
    const id = ++toastId.current
    setToasts((items) => [...items.slice(-3), { id, message: String(message), type }])
    setTimeout(() => dismiss(id), type === 'error' ? 5200 : 3400)
  }
  async function refresh(silent = false) {
    try {
      const data = await api<AppState>('/api/state')
      setState(data)
      return data
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        session.token = ''
        setState(null)
      } else if (!silent) notify(errorMessage(error), 'error')
      return null
    }
  }
  async function initialize() {
    if (!session.token) {
      setReady(true)
      return
    }
    await refresh(true)
    setReady(true)
  }
  useEffect(() => {
    initialize()
    const onHash = () => setRoute(parseRoute())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])
  useEffect(() => {
    setOnboardingClosed(false)
    setPasswordSetupDismissed(false)
  }, [state?.uid])
  useEffect(() => {
    if (!state || !invite || inviteHandled.current) return
    inviteHandled.current = true
    ;(async () => {
      try {
        await api('/api/org', { method: 'POST', body: { Action: 'join', Invite: invite } })
        await refresh(true)
        notify('已通过邀请加入组织')
        window.history.replaceState({}, '', window.location.pathname + window.location.hash)
        setInvite('')
      } catch (error) {
        notify(errorMessage(error), 'error')
      }
    })()
  }, [state?.uid, invite])
  function navigate(name: string, id: string | number = '') {
    const next = `#/${name}${id ? `/${id}` : ''}`
    if (window.location.hash === next) setRoute(parseRoute())
    else window.location.hash = next
    window.scrollTo({ top: 0, behavior: 'instant' })
  }
  async function onAuthenticated() {
    await refresh()
    setAuthOpen(false)
    setReady(true)
  }
  async function logout() {
    try {
      await api('/api/logout', { method: 'POST', body: {} })
    } catch {}
    session.token = ''
    session.localAI = { enabled: false, url: '', key: '', model: '' }
    session.model = ''
    setState(null)
    setAuthOpen(false)
    window.history.replaceState({}, '', window.location.pathname)
    setRoute(parseRoute())
    notify('已安全退出登录')
  }
  async function eventCreated(id: number) {
    setCreateOpen(false)
    await refresh(true)
    navigate('activity', id)
    notify('聚会创建成功，开始选个大家都方便的地方吧')
  }
  function openCreate(preset = '', friendIds: number[] = []) {
    setCreatePreset(preset)
    setCreateFriendIds(friendIds)
    setCreateOpen(true)
  }
  if (!ready)
    return (
      <div className="boot-screen">
        <Logo />
        <Spinner label="正在准备你的见面清单…" />
      </div>
    )
  if (!state)
    if (authOpen)
      return (
        <>
          <Auth
            onAuthenticated={onAuthenticated}
            onBack={() => {
              setAuthOpen(false)
              navigate('home')
            }}
          />
          <Toasts items={toasts} dismiss={dismiss} />
        </>
      )
    else
      return (
        <>
          <GuestPortal
            route={route}
            navigate={navigate}
            onLogin={() => setAuthOpen(true)}
            onCreate={() => setAuthOpen(true)}
          />
          <Toasts items={toasts} dismiss={dismiss} />
        </>
      )
  const me = state.users.find((user) => user.id === state.uid)
  let page
  switch (route.name) {
    case 'events':
      page = <EventsPage state={state} navigate={navigate} onCreate={openCreate} />
      break
    case 'friends':
      page = (
        <Friends
          state={state}
          refresh={refresh}
          notify={notify}
          onStartActivity={(friendIds) => openCreate('', friendIds)}
        />
      )
      break
    case 'organizations':
      page = <Organizations state={state} refresh={refresh} notify={notify} initialId={route.id} />
      break
    case 'activity':
      page = (
        <Activity
          key={state.uid + ":" + route.id}
          state={state}
          eventId={Number(route.id)}
          navigate={navigate}
          refresh={refresh}
          notify={notify}
        />
      )
      break
    case 'public':
      page = (
        <PublicActivity
          key={route.id}
          eventId={Number(route.id)}
          navigate={navigate}
          onLogin={() => setAuthOpen(true)}
          authenticated
        />
      )
      break
    case 'explore':
      page = (
        <PublicExplorePage
          events={state.public_events || []}
          onOpen={(id) => navigate('public', id)}
          navigate={navigate}
        />
      )
      break
    case 'profile':
      page = <Profile state={state} refresh={refresh} notify={notify} initialTab={route.id === 'ai' ? 'ai' : 'info'} />
      break
    case 'about':
      page = <About />
      break
    case 'admin':
      page = state.admin ? (
        <Admin state={state} refresh={refresh} notify={notify} />
      ) : (
        <HomePage state={state} navigate={navigate} onCreate={openCreate} />
      )
      break
    default:
      page = <HomePage state={state} navigate={navigate} onCreate={openCreate} />
  }
  const needsPasswordSetup = Boolean(state.needs_password_setup && !passwordSetupDismissed)
  const needsOnboarding =
    me &&
    !state.admin &&
    !needsPasswordSetup &&
    (me.places?.length || 0) === 0 &&
    !onboardingClosed &&
    !localStorage.getItem(`mezm_onboard_skip_${me.id}`)
  return (
    <>
      <AppShell state={state} route={route} navigate={navigate} onCreate={openCreate} onLogout={logout}>
        {page}
      </AppShell>
      <CreateEventModal
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        state={state}
        onCreated={eventCreated}
        notify={notify}
        preset={createPreset}
        friendPreset={createFriendIds}
      />
      <SetPasswordModal
        open={needsPasswordSetup}
        onComplete={() => {
          setPasswordSetupDismissed(true)
          notify('登录密码已设置')
          refresh(true)
        }}
        onDismiss={() => {
          setPasswordSetupDismissed(true)
          notify('之后可在「我的」中设置登录密码')
          refresh(true)
        }}
      />
      {needsOnboarding && (
        <Onboarding user={me} refresh={refresh} notify={notify} onClose={() => setOnboardingClosed(true)} />
      )}
      <Toasts items={toasts} dismiss={dismiss} />
    </>
  )
}
