import type { PageProps, Place, Notify, User, Refresh } from './types.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Bot,
  Building2,
  CalendarDays,
  Check,
  CircleAlert,
  Code2,
  Eye,
  EyeOff,
  Globe2,
  KeyRound,
  LockKeyhole,
  LoaderCircle,
  Mail,
  MapPin,
  Plus,
  Save,
  ShieldCheck,
  Shuffle,
  Sparkles,
  Trash2,
  UserPlus,
  UserRound,
} from 'lucide-react'
import { api, errorMessage, session, testLocalAIConnection } from './api.ts'
import AvatarStudio from './AvatarStudio.tsx'
import { Avatar, Button, Field, IntercityFields, Modal, PlaceFields, Select, isActiveRole } from './ui.tsx'

const emptyPlace = () => ({
  ID: '',
  Name: '',
  Address: '',
  Location: '',
  City: '',
  Label: '',
  Mode: 'transit',
  Strategy: 7,
  Rating: 0,
  Cost: 0,
})
const aq = (p: Place): Place => ({ ...p, Mode: p.Mode || 'transit', Strategy: p.Strategy ?? 7 })
const visibilityOptions = [
  {
    value: 'activity',
    title: '仅活动内可见',
    description: '组织成员列表隐藏默认位置。活动发起人和参与者可见本次位置，组织活动的平台管理员也可查看。',
    icon: CalendarDays,
    tone: 'platform',
  },
  {
    value: 'org',
    title: '组织内可见',
    description: '与你同属一个组织的正式成员可以在成员列表里看到你的默认位置。',
    icon: Building2,
    tone: 'org',
  },
  {
    value: 'public',
    title: '公开',
    description: '所有已登录用户都可以在「组织与伙伴」的公开出发地列表中看到你的默认位置。',
    icon: Globe2,
    tone: 'public',
  },
]
const friendPlaceVisibilityOptions = [
  {
    value: true,
    title: '对好友可见',
    description: '好友页会展示你的默认出发地址与交通方式。',
    icon: Eye,
    tone: 'platform',
  },
  {
    value: false,
    title: '对好友隐藏',
    description: '好友页不会展示你的默认出发地址与交通方式。',
    icon: EyeOff,
    tone: 'org',
  },
]
const inviteModeOptions = [
  {
    value: 'direct',
    title: '无需确认，直接加入',
    description: '组织管理员通过用户名邀请你时，会直接成为该组织成员。',
    icon: UserPlus,
    tone: 'platform',
  },
  {
    value: 'approval',
    title: '需要我手动通过',
    description: '邀请会先出现在「组织与伙伴」的待确认列表，接受后才会加入组织。',
    icon: ShieldCheck,
    tone: 'org',
  },
]
const friendRequestModeOptions = [
  {
    value: 'approval',
    title: '需要我确认',
    description: '对方添加你后，申请会先出现在「好友」页，由你通过后才会成为好友。',
    icon: ShieldCheck,
    tone: 'org',
  },
  {
    value: 'direct',
    title: '直接成为好友',
    description: '对方通过完整用户名添加你时，无需确认，双方会立即出现在彼此的好友列表。',
    icon: UserPlus,
    tone: 'platform',
  },
]

export function PlacesEditor({
  places,
  setPlaces,
  max = 5,
}: {
  places: Place[]
  setPlaces: React.Dispatch<React.SetStateAction<Place[]>>
  max?: number
}) {
  function update(index: number, next: Place) {
    setPlaces((previous) => previous.map((place, i) => (i === index ? aq(next) : place)))
  }
  function remove(index: number) {
    setPlaces((previous) => previous.filter((_, i) => i !== index))
  }
  function makeDefault(index: number) {
    setPlaces((previous) => {
      const next = [...previous]
      const [selected] = next.splice(index, 1)
      next.unshift(selected)
      return next
    })
  }
  return (
    <div className="places-editor">
      {places.map((place, index) => (
        <PlaceFields
          key={index}
          place={aq(place)}
          index={index}
          onChange={(next) => update(index, next)}
          onRemove={() => remove(index)}
          isDefault={index === 0}
          onDefault={() => makeDefault(index)}
        />
      ))}
      {places.length === 0 && (
        <div className="places-empty">
          <span>
            <MapPin size={22} />
          </span>
          <p>
            还没有常用地点
            <br />
            <small>添加后，发起活动时会自动使用第一个默认位置。</small>
          </p>
        </div>
      )}
      {places.length < max && places.every((place) => place.Location) && (
        <button type="button" className="add-place-btn" onClick={() => setPlaces((previous) => [...previous, emptyPlace()])}>
          <Plus size={17} /> 添加常用地点{' '}
          <small>
            {places.length}/{max}
          </small>
        </button>
      )}
    </div>
  )
}

export function Onboarding({
  user,
  refresh,
  notify,
  onClose,
}: {
  user: User
  refresh: Refresh
  notify: Notify
  onClose: () => void
}) {
  const [places, setPlaces] = useState<Place[]>([emptyPlace()])
  const [intercity, setIntercity] = useState(user.intercity)
  const [busy, setBusy] = useState(false)
  async function save() {
    if (!places[0]?.Location) {
      notify('请从搜索结果里选择你的常用地点', 'error')
      return
    }
    setBusy(true)
    try {
      const payload = places.filter((place) => place.Location).map(aq)
      await api('/api/profile', {
        method: 'POST',
        body: { ID: user.id, Name: user.name || user.username, Places: payload, Intercity: intercity },
      })
      await refresh()
      notify('出发位置已保存，现在可以一起选址了')
      onClose()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      open
      onClose={() => {
        localStorage.setItem(`mezm_onboard_skip_${user.id}`, '1')
        onClose()
      }}
      title="先告诉我们，你通常从哪里出发？"
      size="medium"
    >
      <div className="onboarding-intro">
        <div className="onboarding-route">
          <i>你</i>
          <span />
          <span />
          <b>
            <MapPin size={18} />
          </b>
        </div>
        <p>只需添加一个常用地点。以后发起或参加活动，会自动按这里和对应的交通方式计算大家的会合时间。</p>
      </div>
      <PlacesEditor places={places} setPlaces={setPlaces} />
      <IntercityFields value={intercity} onChange={setIntercity} />
      <div className="onboarding-tip">
        <Check size={15} /> 默认公交地铁优先；位置默认仅活动内可见，之后可在「我的」中调整。
      </div>
      <div className="modal-actions">
        <Button
          variant="ghost"
          onClick={() => {
            localStorage.setItem(`mezm_onboard_skip_${user.id}`, '1')
            onClose()
          }}
        >
          先逛逛，稍后设置
        </Button>
        <Button loading={busy} icon={Save} onClick={save}>
          保存，开始碰个面
        </Button>
      </div>
    </Modal>
  )
}

type ProfileTab = 'info' | 'ai' | 'security'

export default function Profile({ state, refresh, notify, initialTab }: PageProps & { initialTab: ProfileTab }) {
  const me: User = state.users.find((user) => user.id === state.uid) || {
    id: state.uid,
    name: '',
    username: '',
    avatar: '',
    caps: {},
    email: '',
    places: [],
    intercity: {},
    place_visibility: 'activity',
    org_invite_mode: 'direct',
    friend_request_mode: 'approval',
    friend_place_visible: true,
    default_guest_edit_places: true,
    default_guest_remove_guests: false,
    quota: 3,
    usage: {},
  }
  const [tab, setTab] = useState(initialTab)
  const [avatarOpen, setAvatarOpen] = useState(false)
  const [name, setName] = useState(me.name || '')
  const [places, setPlaces] = useState((me.places || []).map(aq))
  const [intercity, setIntercity] = useState(me.intercity)
  const [placeVisibility, setPlaceVisibility] = useState(me.place_visibility || 'activity')
  const [orgInviteMode, setOrgInviteMode] = useState(me.org_invite_mode || 'direct')
  const [friendRequestMode, setFriendRequestMode] = useState(me.friend_request_mode || 'approval')
  const [friendPlaceVisible, setFriendPlaceVisible] = useState(me.friend_place_visible !== false)
  const [defaultGuestEdit, setDefaultGuestEdit] = useState(me.default_guest_edit_places !== false)
  const [defaultGuestRemove, setDefaultGuestRemove] = useState(!!me.default_guest_remove_guests)
  const [saving, setSaving] = useState(false)
  const [placesSave, setPlacesSave] = useState('idle')
  const travelRef = useRef({ Places: places, Intercity: intercity })
  const savedTravelRef = useRef(travelRef.current)
  const autoSaveRef = useRef<{ timer?: ReturnType<typeof setTimeout>; running: boolean }>({ running: false })
  const [localAI, setLocalAI] = useState(session.localAI)
  const [connection, setConnection] = useState<{ status: 'testing' | 'success' | 'error'; message: string }>()
  const connectionRequest = useRef<AbortController | null>(null)
  const [showKey, setShowKey] = useState(false)
  const [selectedModel, setSelectedModel] = useState(
    session.model || state.ai?.Model || state.ai?.Models?.[0] || 'deepseek-flash',
  )
  const [password, setPassword] = useState({ next: '', confirm: '', code: '' })
  const [sendingCode, setSendingCode] = useState(false)
  const [countdown, setCountdown] = useState(0)
  const [changingPassword, setChangingPassword] = useState(false)
  const models = state.ai?.Models?.length ? state.ai.Models : ['deepseek-flash']
  const used = Object.values(me.usage || {}).reduce((sum, value) => sum + value, 0)
  const remaining = Math.max(0, (me.quota ?? 3) - used)
  const roles = []
  if (state.admin) roles.push('平台管理员')
  if (
    state.orgs.some(
      (org) =>
        org.role === 'admin' &&
        org.members.some((member) => member.id === state.uid && isActiveRole(member.role)),
    )
  )
    roles.push('组织管理员')
  const totalPlace = (me.places || [])[0]
  useEffect(() => {
    setConnection(undefined)
    return () => connectionRequest.current?.abort()
  }, [localAI, tab])
  useEffect(() => {
    if (!models.includes(selectedModel)) {
      setSelectedModel(models[0])
      session.model = models[0]
    }
  }, [models.join('|')])
  useEffect(() => {
    setPlaceVisibility(me.place_visibility || 'activity')
  }, [me.id, me.place_visibility])
  useEffect(() => {
    setOrgInviteMode(me.org_invite_mode || 'direct')
  }, [me.id, me.org_invite_mode])
  useEffect(() => {
    setFriendRequestMode(me.friend_request_mode || 'approval')
  }, [me.id, me.friend_request_mode])
  useEffect(() => {
    setFriendPlaceVisible(me.friend_place_visible !== false)
  }, [me.id, me.friend_place_visible])
  useEffect(() => {
    setDefaultGuestEdit(me.default_guest_edit_places !== false)
    setDefaultGuestRemove(!!me.default_guest_remove_guests)
  }, [me.id, me.default_guest_edit_places, me.default_guest_remove_guests])
  useEffect(() => {
    if (!countdown) return
    const timer = setInterval(() => setCountdown((value) => Math.max(0, value - 1)), 1000)
    return () => clearInterval(timer)
  }, [countdown > 0])
  useEffect(() => {
    travelRef.current = { Places: places, Intercity: intercity }
    const auto = autoSaveRef.current
    clearTimeout(auto.timer)
    if (JSON.stringify(travelPayload()) === JSON.stringify(savedTravelRef.current)) {
      setPlacesSave('idle')
      return
    }
    setPlacesSave('saving')
    auto.timer = setTimeout(flushPlaces, 500)
    return () => clearTimeout(auto.timer)
  }, [places, intercity])
  function travelPayload() {
    const { Places, Intercity } = travelRef.current
    // 新地点还在输入时，跨城偏好仍可单独保存。
    return { Places: Places.some((place) => !place.Location) ? savedTravelRef.current.Places : Places.map(aq), Intercity }
  }
  async function flushPlaces() {
    const auto = autoSaveRef.current
    if (auto.running) return
    auto.running = true
    try {
      while (true) {
        const current = travelPayload()
        if (JSON.stringify(current) === JSON.stringify(savedTravelRef.current)) {
          setPlacesSave('saved')
          break
        }
        setPlacesSave('saving')
        await api('/api/profile', {
          method: 'POST',
          body: { ID: me.id, Name: me.name || me.username, ...current },
        })
        savedTravelRef.current = current
        await refresh(true)
      }
    } catch (error) {
      setPlacesSave('error')
      notify(errorMessage(error), 'error')
    } finally {
      auto.running = false
    }
  }
  async function saveProfile() {
    if (!name.trim()) {
      notify('昵称不能为空', 'error')
      return
    }
    const validPlaces = places.filter((place) => place.Location).map(aq)
    if (validPlaces.length !== places.length) {
      notify('有地点还没从搜索结果中选择，请先补全或删除', 'error')
      return
    }
    setSaving(true)
    try {
      await api('/api/profile', {
        method: 'POST',
        body: {
          ID: me.id,
          Name: name.trim(),
          Places: validPlaces,
          Intercity: intercity,
          PlaceVisibility: placeVisibility,
          OrgInviteMode: orgInviteMode,
          FriendRequestMode: friendRequestMode,
          FriendPlaceVisible: friendPlaceVisible,
          DefaultGuestEditPlaces: defaultGuestEdit,
          DefaultGuestRemoveGuests: defaultGuestRemove,
        },
      })
      clearTimeout(autoSaveRef.current.timer)
      savedTravelRef.current = { Places: validPlaces, Intercity: intercity }
      setPlacesSave('idle')
      await refresh()
      notify('个人信息、常用地点与隐私设置已保存')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
    }
  }
  function validatedLocalAI() {
    if (!localAI.url.trim() || !localAI.key.trim() || !localAI.model.trim()) {
      notify('请完整填写你的 API 地址、Key 和模型名称', 'error')
      return
    }
    if (!/^https?:\/\//.test(localAI.url.trim())) {
      notify('API 地址需要以 http:// 或 https:// 开头', 'error')
      return
    }
    return {
      url: localAI.url.trim(),
      key: localAI.key.trim(),
      model: localAI.model.trim(),
      enabled: true,
    }
  }
  async function testConnection() {
    const config = validatedLocalAI()
    if (!config) return
    const controller = new AbortController()
    connectionRequest.current = controller
    setConnection({ status: 'testing', message: '正在等待模型回复…' })
    try {
      await testLocalAIConnection(config, controller.signal)
      if (!controller.signal.aborted) setConnection({ status: 'success', message: '连接成功，模型已回复' })
    } catch (error) {
      if (!controller.signal.aborted) setConnection({ status: 'error', message: errorMessage(error) })
    }
  }
  function saveLocalAI() {
    const config = validatedLocalAI()
    if (!config) return
    session.localAI = config
    setLocalAI(session.localAI)
    notify('已启用本地 API。Key 只保存在这台浏览器中，不会上传服务器')
  }
  function usePlatform() {
    session.localAI = { ...localAI, enabled: false }
    setLocalAI(session.localAI)
    notify('已切换为平台 AI，对话会按次使用每日额度')
  }
  function chooseModel(value: string) {
    setSelectedModel(value)
    session.model = value
    if (localAI.enabled) {
      session.localAI = { ...session.localAI, enabled: false }
      setLocalAI(session.localAI)
    }
  }
  async function sendCode() {
    if (!me.email) return
    setSendingCode(true)
    try {
      await api('/api/code', { method: 'POST', body: { Email: me.email } })
      setCountdown(60)
      notify('验证码已发送到你的邮箱')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSendingCode(false)
    }
  }
  async function changePassword(event: React.FormEvent) {
    event.preventDefault()
    if (password.next.length < 8 || password.next.length > 72) {
      notify('新密码需为 8–72 个字符', 'error')
      return
    }
    if (password.next !== password.confirm) {
      notify('两次输入的新密码不一致', 'error')
      return
    }
    if (me.email && !password.code.trim()) {
      notify('请输入邮箱验证码', 'error')
      return
    }
    setChangingPassword(true)
    try {
      await api('/api/password', { method: 'POST', body: { Password: password.next, Code: password.code.trim() } })
      setPassword({ next: '', confirm: '', code: '' })
      notify('密码已更新，其他设备上的登录已退出')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setChangingPassword(false)
    }
  }
  return (
    <div className="page-wrap profile-page">
      <header className="page-title-row">
        <div>
          <h1>我的</h1>
          <p>告诉朋友你是谁，也告诉我们你通常从哪里出发。</p>
        </div>
      </header>
      <div className="profile-layout">
        <aside className="profile-card">
          <div className="profile-cover">
            <span />
            <span />
            <i />
          </div>
          <div className="profile-avatar-wrap">
            <Avatar name={me.name} id={me.id} avatar={me.avatar} className="profile-avatar" />
          </div>
          <h2>{me.name}</h2>
          <span className="profile-username">@{me.username}</span>
          <div className="profile-role-row">
            {roles.length ? (
              roles.map((role) => (
                <span key={role}>
                  {role === '平台管理员' ? <ShieldCheck size={13} /> : <UserRound size={13} />} {role}
                </span>
              ))
            ) : (
              <span>普通用户</span>
            )}
          </div>
          <button type="button" className="profile-avatar-change" onClick={() => setAvatarOpen(true)}>
            <Shuffle size={13} /> 更换头像
          </button>
          <div className="profile-facts">
            <div>
              <span>
                <Mail size={15} /> 登录邮箱
              </span>
              <b>{me.email || '未绑定邮箱'}</b>
            </div>
            <div>
              <span>
                <MapPin size={15} /> 默认出发地
              </span>
              <b>{totalPlace?.Label || totalPlace?.Name || '尚未设置'}</b>
              <small>
                {totalPlace
                  ? `${totalPlace.Mode === 'driving' ? '驾车' : totalPlace.Mode === 'walking' ? '步行' : totalPlace.Mode === 'bicycling' ? '骑行' : '公交地铁优先'}`
                  : '添加常用地点后自动生效'}
              </small>
            </div>
          </div>
          <div className="profile-quota-mini">
            <div>
              <span>
                <Sparkles size={15} /> 平台 AI 今日额度
              </span>
              <b>
                {remaining}
                <small> / {me.quota ?? 3} 次剩余</small>
              </b>
            </div>
            <div className="quota-mini-bar">
              <i style={{ width: `${me.quota ? Math.min(100, (used / me.quota) * 100) : 100}%` }} />
            </div>
            <small>各模型分别累计，所有模型共享总额度</small>
          </div>
        </aside>
        <div className="profile-main">
          <div className="profile-tabs">
            <button className={tab === 'info' ? 'active' : ''} onClick={() => setTab('info')}>
              <UserRound size={17} /> 个人信息与位置
            </button>
            <button className={tab === 'ai' ? 'active' : ''} onClick={() => setTab('ai')}>
              <Sparkles size={17} /> AI 模型与额度
            </button>
            <button className={tab === 'security' ? 'active' : ''} onClick={() => setTab('security')}>
              <LockKeyhole size={17} /> 账号安全
            </button>
          </div>
          {tab === 'info' && (
            <div className="profile-sections">
              <section className="settings-card">
                <div className="settings-head">
                  <div>
                    <h2>怎么称呼你</h2>
                    <p>昵称会显示在组织和活动成员列表里。</p>
                  </div>
                  <span className="settings-icon">
                    <UserRound size={20} />
                  </span>
                </div>
                <div className="profile-basic-grid">
                  <Field label="昵称">
                    <input
                      value={name}
                      maxLength={32}
                      onChange={(event) => setName(event.target.value)}
                      placeholder="想让朋友怎么叫你？"
                    />
                  </Field>
                  <Field label="邮箱">
                    <div className="input-with-icon disabled">
                      <Mail size={17} />
                      <input value={me.email || '管理员已创建，未绑定邮箱'} disabled />
                    </div>
                  </Field>
                </div>
                <div className="settings-save-row">
                  <small>账号标识：{me.username}</small>
                  <Button icon={Save} loading={saving} onClick={saveProfile}>
                    保存个人信息与位置
                  </Button>
                </div>
              </section>
              <section className="settings-card">
                <div className="settings-head">
                  <div>
                    <h2>常用出发地与跨城偏好</h2>
                    <p>最多保存 5 个出发地，活动默认使用第一个。所有出发地共用一套跨城偏好，可在活动中单独调整。修改后自动保存。</p>
                  </div>
                  <div className="settings-head-aside">
                    {placesSave !== 'idle' && (
                      <span className={`places-save-state ${placesSave}`} role="status" aria-live="polite">
                        {placesSave === 'saving' && <LoaderCircle size={13} className="spin" />}
                        {placesSave === 'saved' && <Check size={13} />}
                        {placesSave === 'error' && <CircleAlert size={13} />}
                        {placesSave === 'saving' ? '正在保存…' : placesSave === 'saved' ? '已自动保存' : '自动保存失败'}
                      </span>
                    )}
                    <span className="settings-icon coral">
                      <MapPin size={20} />
                    </span>
                  </div>
                </div>
                <PlacesEditor places={places} setPlaces={setPlaces} />
                <IntercityFields value={intercity} onChange={setIntercity} />
                <div className="places-footer-note">
                  <ShieldCheck size={15} />
                  <span>
                    仅<strong>默认出发地</strong>按下方隐私设置共享，其他地点仅自己可见。活动中临时更换地点不会修改个人资料。
                  </span>
                </div>
              </section>
              <section className="settings-card privacy-settings-card">
                <div className="settings-head">
                  <div>
                    <h2>个人隐私设置</h2>
                    <p>设置默认位置的可见范围、好友展示，以及组织邀请和好友申请的处理方式。</p>
                  </div>
                  <span className="settings-icon green">
                    <Eye size={20} />
                  </span>
                </div>
                <div className="visibility-options" role="radiogroup" aria-label="默认位置可见范围">
                  {visibilityOptions.map((option) => {
                    const Icon = option.icon
                    const active = placeVisibility === option.value
                    return (
                      <button
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={active ? 'active' : ''}
                        key={option.value}
                        onClick={() => setPlaceVisibility(option.value)}
                      >
                        <span className="mode-radio">{active && <Check size={13} />}</span>
                        <span className={`mode-icon ${option.tone}`}>
                          <Icon size={19} />
                        </span>
                        <span>
                          <b>{option.title}</b>
                          <small>{option.description}</small>
                        </span>
                      </button>
                    )
                  })}
                </div>
                <div className="places-footer-note">
                  <LockKeyhole size={15} />
                  <span>
                    当前选择：<strong>{visibilityOptions.find((item) => item.value === placeVisibility)?.title}</strong>
                    。这里决定默认位置在组织和公开场景中的可见范围；是否在好友页展示由下方「默认位置对好友可见」单独控制。组织管理员不会越过你的范围查看默认位置，平台管理员仍可管理用户资料。
                  </span>
                </div>
                <div className="privacy-divider" />
                <div className="privacy-subhead">
                  <div>
                    <h3>默认位置对好友可见</h3>
                    <p>控制「好友」页是否展示你的默认出发地址与交通方式，默认开启。</p>
                  </div>
                </div>
                <div
                  className="visibility-options invite-mode-options"
                  role="radiogroup"
                  aria-label="默认位置对好友可见"
                >
                  {friendPlaceVisibilityOptions.map((option) => {
                    const Icon = option.icon
                    const active = friendPlaceVisible === option.value
                    return (
                      <button
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={active ? 'active' : ''}
                        key={String(option.value)}
                        onClick={() => setFriendPlaceVisible(option.value)}
                      >
                        <span className="mode-radio">{active && <Check size={13} />}</span>
                        <span className={`mode-icon ${option.tone}`}>
                          <Icon size={19} />
                        </span>
                        <span>
                          <b>{option.title}</b>
                          <small>{option.description}</small>
                        </span>
                      </button>
                    )
                  })}
                </div>
                <div className="places-footer-note">
                  <LockKeyhole size={15} />
                  <span>
                    当前选择：
                    <strong>
                      {friendPlaceVisibilityOptions.find((item) => item.value === friendPlaceVisible)?.title}
                    </strong>
                    。
                    {friendPlaceVisible
                      ? '好友会在好友页看到你的默认地址与交通方式。'
                      : '好友页不会展示你的默认地址与交通方式。'}
                    {!friendPlaceVisible &&
                      placeVisibility === 'public' &&
                      ' 但上方范围仍设为“公开”，好友依然可以在公开出发地列表中看到。'}
                    本次出发位置会与活动发起人和参与者共享。
                  </span>
                </div>
                <div className="privacy-divider" />
                <div className="privacy-subhead">
                  <div>
                    <h3>我发起的活动：成员位置权限</h3>
                    <p>你发起活动时，参与人能否修改其他人的本次位置默认开启，能否移除其他参与人默认关闭。单个活动里可以再单独调整。</p>
                  </div>
                </div>
                <button
                  type="button"
                  className={`toggle-option ${defaultGuestEdit ? 'on' : ''}`}
                  role="switch"
                  aria-checked={defaultGuestEdit}
                  onClick={() => setDefaultGuestEdit((allowed) => !allowed)}
                >
                  <i><span /></i>
                  <span>
                    <b>允许参与人修改其他人的本次位置</b>
                    <small>
                      {defaultGuestEdit
                        ? '新发起的活动默认开启'
                        : '新发起的活动默认关闭，仅本人、你和平台管理员可改'}
                    </small>
                  </span>
                </button>
                <button
                  type="button"
                  className={`toggle-option ${defaultGuestRemove ? 'on' : ''}`}
                  role="switch"
                  aria-checked={defaultGuestRemove}
                  onClick={() => setDefaultGuestRemove((allowed) => !allowed)}
                >
                  <i><span /></i>
                  <span>
                    <b>允许参与人移除其他参与人</b>
                    <small>
                      {defaultGuestRemove
                        ? '新发起的活动默认开启'
                        : '新发起的活动默认关闭，仅你和平台管理员可移除'}
                    </small>
                  </span>
                </button>
                <div className="privacy-divider" />
                <div className="privacy-subhead">
                  <div>
                    <h3>组织邀请模式</h3>
                    <p>决定组织管理员按用户名邀请你时，是直接加入还是先由你确认。</p>
                  </div>
                </div>
                <div
                  className="visibility-options invite-mode-options"
                  role="radiogroup"
                  aria-label="组织邀请模式"
                >
                  {inviteModeOptions.map((option) => {
                    const Icon = option.icon
                    const active = orgInviteMode === option.value
                    return (
                      <button
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={active ? 'active' : ''}
                        key={option.value}
                        onClick={() => setOrgInviteMode(option.value)}
                      >
                        <span className="mode-radio">{active && <Check size={13} />}</span>
                        <span className={`mode-icon ${option.tone}`}>
                          <Icon size={19} />
                        </span>
                        <span>
                          <b>{option.title}</b>
                          <small>{option.description}</small>
                        </span>
                      </button>
                    )
                  })}
                </div>
                <div className="places-footer-note">
                  <LockKeyhole size={15} />
                  <span>
                    当前选择：
                    <strong>{inviteModeOptions.find((item) => item.value === orgInviteMode)?.title}</strong>
                    。你主动使用组织邀请链接属于本人加入操作，会直接成为成员。
                  </span>
                </div>
                <div className="privacy-divider" />
                <div className="privacy-subhead">
                  <div>
                    <h3>好友申请策略</h3>
                    <p>决定其他用户按完整用户名添加你时，是先由你确认，还是直接成为好友。</p>
                  </div>
                </div>
                <div
                  className="visibility-options invite-mode-options"
                  role="radiogroup"
                  aria-label="好友申请策略"
                >
                  {friendRequestModeOptions.map((option) => {
                    const Icon = option.icon
                    const active = friendRequestMode === option.value
                    return (
                      <button
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={active ? 'active' : ''}
                        key={option.value}
                        onClick={() => setFriendRequestMode(option.value)}
                      >
                        <span className="mode-radio">{active && <Check size={13} />}</span>
                        <span className={`mode-icon ${option.tone}`}>
                          <Icon size={19} />
                        </span>
                        <span>
                          <b>{option.title}</b>
                          <small>{option.description}</small>
                        </span>
                      </button>
                    )
                  })}
                </div>
                <div className="places-footer-note">
                  <LockKeyhole size={15} />
                  <span>
                    当前选择：
                    <strong>
                      {friendRequestModeOptions.find((item) => item.value === friendRequestMode)?.title}
                    </strong>
                    。成为好友后，对方能否在好友页看到你的默认位置与交通方式，由上方「默认位置对好友可见」决定。
                  </span>
                </div>
                <div className="settings-save-row">
                  <small>位置范围、好友可见性、组织邀请模式与好友申请策略会随个人信息一起保存</small>
                  <Button icon={Save} loading={saving} onClick={saveProfile}>
                    保存个人设置
                  </Button>
                </div>
              </section>
            </div>
          )}
          {tab === 'ai' && (
            <div className="profile-sections">
              <section className="settings-card ai-settings-card">
                <div className="settings-head">
                  <div>
                    <h2>选择你的 AI 方式</h2>
                    <p>平台额度每天北京时间零点重置。个人 Key 请求由浏览器直接发出，不经过碰个面服务器。</p>
                  </div>
                  <span className="settings-icon violet">
                    <Bot size={20} />
                  </span>
                </div>
                <div className="ai-mode-cards">
                  <button className={!localAI.enabled ? 'active' : ''} onClick={usePlatform}>
                    <span className="mode-radio">{!localAI.enabled && <Check size={13} />}</span>
                    <span className="mode-icon platform">
                      <Sparkles size={20} />
                    </span>
                    <span>
                      <b>使用平台 AI</b>
                      <small>走服务器代理，每次对话消耗 1 次额度</small>
                      <em>
                        今日剩余 {remaining} 次 · 共 {me.quota ?? 3} 次
                      </em>
                    </span>
                  </button>
                  <button
                    className={localAI.enabled ? 'active' : ''}
                    onClick={() => setLocalAI((previous) => ({ ...previous, enabled: true }))}
                  >
                    <span className="mode-radio">{localAI.enabled && <Check size={13} />}</span>
                    <span className="mode-icon local">
                      <KeyRound size={20} />
                    </span>
                    <span>
                      <b>使用我的 API Key</b>
                      <small>直连你的模型，不消耗平台额度</small>
                      <em>API 地址与 Key 只保存在本机浏览器</em>
                    </span>
                  </button>
                </div>
                {!localAI.enabled && (
                  <div className="platform-model-box">
                    <div>
                      <b>平台可用模型</b>
                      <small>选择会在活动中默认使用的模型</small>
                    </div>
                    <Select value={selectedModel} onChange={(event) => chooseModel(event.target.value)}>
                      {models.map((model) => (
                        <option key={model} value={model}>
                          {model}
                        </option>
                      ))}
                    </Select>
                    <div className="model-quota-list">
                      {models.map((model) => {
                        const normalized = model === 'deepseek/deepseek-flash' ? 'deepseek-flash' : model
                        const cap = me.caps?.[normalized]
                        return (
                          <div key={model}>
                            <span>
                              <Bot size={14} />
                              {model}
                            </span>
                            <small>{cap !== undefined ? `该模型每日最多 ${cap} 次` : '无单独限制，共享总额度'}</small>
                            <i>{me.usage?.[normalized] || 0} 次已用</i>
                          </div>
                        )
                      })}
                    </div>
                  </div>
                )}
                {localAI.enabled && (
                  <div className="local-ai-form">
                    <div className="local-privacy">
                      <LockKeyhole size={17} />
                      <p>
                        <b>隐私说明</b>　API 地址和 Key 只保存在本机浏览器。每次回答完成后，提问、回答和模型名会自动同步到活动方案，供活动成员查看。
                        浏览器会直接访问你的模型服务，请确认其支持跨域调用（CORS）。
                      </p>
                    </div>
                    <Field label="API 地址" hint="兼容 OpenAI Chat Completions">
                      <div className="input-with-icon">
                        <Code2 size={17} />
                        <input
                          value={localAI.url}
                          onChange={(event) => setLocalAI((prev) => ({ ...prev, url: event.target.value }))}
                          placeholder="https://api.deepseek.com/v1"
                          autoComplete="off"
                          spellCheck="false"
                        />
                      </div>
                    </Field>
                    <div className="form-grid-two">
                      <Field label="API Key" hint="仅保存在本机">
                        <div className="input-with-icon">
                          <KeyRound size={17} />
                          <input
                            type={showKey ? 'text' : 'password'}
                            value={localAI.key}
                            onChange={(event) => setLocalAI((prev) => ({ ...prev, key: event.target.value }))}
                            placeholder="sk-…"
                            autoComplete="off"
                            spellCheck="false"
                          />
                          <button
                            type="button"
                            className="eye-btn"
                            onClick={() => setShowKey((value) => !value)}
                            aria-label="显示或隐藏 Key"
                          >
                            {showKey ? <EyeOff size={17} /> : <Eye size={17} />}
                          </button>
                        </div>
                      </Field>
                      <Field label="模型名称">
                        <input
                          value={localAI.model}
                          onChange={(event) => setLocalAI((prev) => ({ ...prev, model: event.target.value }))}
                          placeholder="例如 deepseek-chat"
                          autoComplete="off"
                          spellCheck="false"
                        />
                      </Field>
                    </div>
                    <div className="local-actions">
                      <Button variant="soft" icon={Bot} loading={connection?.status === 'testing'} onClick={testConnection}>
                        测试连接
                      </Button>
                      <Button variant="dark" icon={Save} onClick={saveLocalAI}>
                        保存并启用本地 API
                      </Button>
                      <Button variant="ghost" onClick={usePlatform}>
                        改用平台额度
                      </Button>
                      <button
                        type="button"
                        className="text-btn danger"
                        onClick={() => {
                          const cleared = { enabled: false, url: '', key: '', model: '' }
                          session.localAI = cleared
                          setLocalAI(cleared)
                          notify('已清除本机保存的 API Key')
                        }}
                      >
                        清除本机密钥
                      </button>
                    </div>
                    <div role="status" className={connection?.status === 'error' ? 'form-error' : 'connection-note'}>
                      {connection?.message ?? '测试会向模型发送一条简短消息，可能产生少量 API 费用。'}
                    </div>
                  </div>
                )}
                <div className="ai-privacy-points">
                  <div>
                    <ShieldCheck size={17} />
                    <span>
                      <b>平台模式</b>
                      <small>高德与模型密钥均由服务器保管，浏览器不接触服务器 Key。</small>
                    </span>
                  </div>
                  <div>
                    <LockKeyhole size={17} />
                    <span>
                      <b>本地模式</b>
                      <small>模型请求直连；调用地点工具时只带你的登录令牌，不携带个人 API Key。</small>
                    </span>
                  </div>
                  <div>
                    <Bot size={17} />
                    <span>
                      <b>HTTP MCP 工具</b>
                      <small>个人模型可通过本平台受鉴权的 MCP 接口读取候选与路线。</small>
                    </span>
                  </div>
                </div>
              </section>
            </div>
          )}
          {tab === 'security' && (
            <div className="profile-sections">
              <section className="settings-card security-card">
                <div className="settings-head">
                  <div>
                    <h2>修改登录密码</h2>
                    <p>
                      {me.email
                        ? '验证绑定邮箱后即可修改密码。'
                        : '你的账号由平台管理员创建、没有绑定邮箱，可以直接设置新密码。'}
                    </p>
                  </div>
                  <span className="settings-icon green">
                    <LockKeyhole size={20} />
                  </span>
                </div>
                <form className="security-form" onSubmit={changePassword}>
                  {me.email && (
                    <Field label="邮箱验证码">
                      <div className="code-row">
                        <div className="input-with-icon">
                          <Mail size={17} />
                          <input
                            value={password.code}
                            onChange={(event) => setPassword((prev) => ({ ...prev, code: event.target.value }))}
                            maxLength={6}
                            inputMode="numeric"
                            placeholder={`发送到 ${me.email}`}
                          />
                        </div>
                        <Button variant="soft" loading={sendingCode} disabled={countdown > 0} onClick={sendCode}>
                          {countdown ? `${countdown}s 后重发` : '发送验证码'}
                        </Button>
                      </div>
                    </Field>
                  )}
                  <div className="form-grid-two">
                    <Field label="新密码">
                      <div className="input-with-icon">
                        <KeyRound size={17} />
                        <input
                          type="password"
                          value={password.next}
                          onChange={(event) => setPassword((prev) => ({ ...prev, next: event.target.value }))}
                          placeholder="8–72 个字符"
                          autoComplete="new-password"
                        />
                      </div>
                    </Field>
                    <Field label="再次输入新密码">
                      <div className="input-with-icon">
                        <KeyRound size={17} />
                        <input
                          type="password"
                          value={password.confirm}
                          onChange={(event) => setPassword((prev) => ({ ...prev, confirm: event.target.value }))}
                          placeholder="再输入一次"
                          autoComplete="new-password"
                        />
                      </div>
                    </Field>
                  </div>
                  <div className="settings-save-row">
                    <small>
                      <CircleAlert size={14} /> 修改后其他设备会退出登录，当前设备保持登录。
                    </small>
                    <Button type="submit" loading={changingPassword} icon={Save}>
                      确认修改密码
                    </Button>
                  </div>
                </form>
              </section>
            </div>
          )}
        </div>
      </div>
      {avatarOpen && (
        <AvatarStudio
          open
          onClose={() => setAvatarOpen(false)}
          me={me}
          refresh={refresh}
          notify={notify}
        />
      )}
    </div>
  )
}
