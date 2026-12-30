import type { PageProps, User, Place, Refresh, Notify, AISettings, UsageRecord } from './types.ts'
import React, { useEffect, useMemo, useState } from 'react'
import {
  Bot,
  Check,
  ChevronRight,
  CircleAlert,
  Edit3,
  Eye,
  EyeOff,
  History,
  KeyRound,
  LockKeyhole,
  MapPin,
  Plus,
  RefreshCw,
  Save,
  Search,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  UserPlus,
  Users,
} from 'lucide-react'
import { api, errorMessage, providerURL } from './api.ts'
import { Avatar, Button, Field, IntercityFields, Modal, PlaceFields, Select, isActiveRole, visibilityLabel } from './ui.tsx'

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
const normalized = (model: string) => (model === 'deepseek/deepseek-flash' ? 'deepseek-flash' : model)
const usageTimeFormat = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
})
const formatUsageTime = (unix: number) => {
  const date = new Date(Number(unix) * 1000)
  if (Number.isNaN(date.getTime())) return '—'
  return usageTimeFormat.format(date).replaceAll('/', '-')
}

type UserEditorProps = { user: User; onClose: () => void; refresh: Refresh; notify: Notify }

function EditPlaces({ user, onClose, refresh, notify }: UserEditorProps) {
  const [name, setName] = useState(user.name)
  const [intercity, setIntercity] = useState(user.intercity)
  const [places, setPlaces] = useState<Place[]>(
    (user.places || []).map((place) => ({ ...place, Mode: place.Mode || 'transit', Strategy: place.Strategy ?? 7 })),
  )
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    setName(user.name)
    setIntercity(user.intercity)
    setPlaces(
      (user.places || []).map((place) => ({ ...place, Mode: place.Mode || 'transit', Strategy: place.Strategy ?? 7 })),
    )
  }, [user.id])
  async function save() {
    const payload = places.filter((place) => place.Location)
    if (payload.length !== places.length) {
      notify('有地点还没有从高德搜索结果中选定', 'error')
      return
    }
    if (!name.trim()) {
      notify('昵称不能为空', 'error')
      return
    }
    setBusy(true)
    try {
      await api('/api/profile', {
        method: 'POST',
        body: { ID: user.id, Name: name.trim(), Places: payload, Intercity: intercity },
      })
      await refresh()
      notify(`已更新 ${user.name} 的资料与地点`)
      onClose()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  function update(index: number, next: Place) {
    setPlaces((previous) => previous.map((place, i) => (i === index ? { ...place, ...next } : place)))
  }
  return (
    <Modal
      open
      onClose={onClose}
      title={`编辑 ${user.name} 的资料`}
      size="large"
    >
      <div className="admin-edit-note">
        <ShieldCheck size={17} />{' '}
        平台管理员可以修改用户的昵称、常用地点和跨城偏好。活动中单独设置的跨城选项优先。
      </div>
      <Field label="昵称">
        <input value={name} onChange={(event) => setName(event.target.value)} maxLength={32} />
      </Field>
      <div className="admin-places-title">
        <b>常用地点</b>
        <small>最多 5 个，第一个作为默认位置</small>
      </div>
      <div className="places-editor">
        {places.map((place, index) => (
          <PlaceFields
            key={index}
            index={index}
            place={place}
            isDefault={index === 0}
            onChange={(next) => update(index, next)}
            onRemove={() => setPlaces((previous) => previous.filter((_, i) => i !== index))}
            onDefault={() =>
              setPlaces((previous) => {
                const next = [...previous]
                const [first] = next.splice(index, 1)
                next.unshift(first)
                return next
              })
            }
          />
        ))}
        {places.length < 5 && (
          <button
            type="button"
            className="add-place-btn"
            onClick={() => setPlaces((previous) => [...previous, emptyPlace()])}
          >
            <Plus size={16} /> 添加地点 <small>{places.length}/5</small>
          </button>
        )}
      </div>
      <IntercityFields value={intercity} onChange={setIntercity} />
      <div className="modal-actions">
        <Button variant="ghost" onClick={onClose}>
          取消
        </Button>
        <Button icon={Save} loading={busy} onClick={save}>
          保存修改
        </Button>
      </div>
    </Modal>
  )
}

function QuotaEditor({ user, aiModels, onClose, refresh, notify }: UserEditorProps & { aiModels: string[] }) {
  const [quota, setQuota] = useState<number | string>(user.quota)
  const [caps, setCaps] = useState<Record<string, number | string>>(() =>
    Object.fromEntries(aiModels.map((model) => [normalized(model), user.caps?.[normalized(model)] ?? ''])),
  )
  const [busy, setBusy] = useState(false)
  async function save() {
    const daily = Number(quota)
    if (!Number.isInteger(daily) || daily < 0 || daily > 100000) {
      notify('总次数需为 0–100000 的整数', 'error')
      return
    }
    const payloadCaps: Record<string, number> = {}
    for (const [model, value] of Object.entries(caps)) {
      if (value === '' || value === null) continue
      const count = Number(value)
      if (!Number.isInteger(count) || count < 0 || count > 100000) {
        notify(`${model} 的单独限额需为非负整数`, 'error')
        return
      }
      payloadCaps[model] = count
    }
    setBusy(true)
    try {
      await api('/api/admin/quota', { method: 'POST', body: { ID: user.id, Quota: daily, Caps: payloadCaps } })
      await refresh()
      notify(`已更新 ${user.name} 的 AI 每日额度`)
      onClose()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open onClose={onClose} title={`${user.name} 的 AI 额度`}>
      <div className="quota-editor">
        <Field label="每日总额度" hint="所有平台模型共享">
          <div className="number-input">
            <button type="button" onClick={() => setQuota(Math.max(0, Number(quota) - 1))}>
              −
            </button>
            <input
              type="number"
              min="0"
              max="100000"
              value={quota}
              onChange={(event) => setQuota(event.target.value)}
            />
            <button type="button" onClick={() => setQuota(Number(quota) + 1)}>
              +
            </button>
          </div>
        </Field>
        <div className="quota-cap-head">
          <b>分模型限额</b>
          <small>选填。留空表示该模型只受总额度限制。</small>
        </div>
        {aiModels.map((model) => (
          <label className="quota-cap-row" key={model}>
            <span>
              <Bot size={15} />
              <b>{model}</b>
              <small>今天已用 {user.usage?.[normalized(model)] || 0} 次</small>
            </span>
            <div>
              <input
                type="number"
                min="0"
                max="100000"
                placeholder="不限"
                value={caps[normalized(model)] ?? ''}
                onChange={(event) => setCaps((previous) => ({ ...previous, [normalized(model)]: event.target.value }))}
              />
              <i>次 / 天</i>
            </div>
          </label>
        ))}
        <div className="quota-explain">
          <CircleAlert size={15} />
          <p>每次平台 AI 对话扣除 1 次总额度，同时计入所选模型。北京时间每日零点重置。用户自己的 API Key 不扣额度。</p>
        </div>
      </div>
      <div className="modal-actions">
        <Button variant="ghost" onClick={onClose}>
          取消
        </Button>
        <Button icon={Save} loading={busy} onClick={save}>
          保存额度
        </Button>
      </div>
    </Modal>
  )
}

export default function Admin({ state, refresh, notify }: PageProps) {
  const [tab, setTab] = useState('users')
  const [query, setQuery] = useState('')
  const [editingPlaces, setEditingPlaces] = useState<User | null>(null)
  const [editingQuota, setEditingQuota] = useState<User | null>(null)
  const [newUserOpen, setNewUserOpen] = useState(false)
  const [newUser, setNewUser] = useState({ Username: '', Password: '' })
  const [creatingUser, setCreatingUser] = useState(false)
  const [settings, setSettings] = useState<AISettings>({ URL: '', Key: '', Model: '', SuggestModel: '', Models: [], Prompts: {} })
  const [syncModels, setSyncModels] = useState<string[]>([])
  const [syncing, setSyncing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [showKey, setShowKey] = useState(false)
  const [usageRecords, setUsageRecords] = useState<UsageRecord[]>([])
  const [usageTotal, setUsageTotal] = useState(0)
  const [usageLoaded, setUsageLoaded] = useState(false)
  const [usageLoading, setUsageLoading] = useState(false)
  const [usageHasMore, setUsageHasMore] = useState(false)
  const [usageNextBefore, setUsageNextBefore] = useState(0)
  useEffect(() => {
    const ai = state.ai || {}
    setSettings({
      URL: ai.URL || '',
      Key: '',
      Model: ai.Model || '',
      SuggestModel: ai.SuggestModel || '',
      Models: ai.Models || [],
      Prompts: { ...(ai.Prompts || {}) },
    })
    setSyncModels(ai.Models || [])
  }, [state.ai?.URL, state.ai?.Model, state.ai?.SuggestModel, state.ai?.Models?.join('|')])
  const suggestModels = useMemo(
    () => [...new Set([
      ...(syncModels.length ? syncModels : settings.Models),
      ...settings.Models,
      ...(settings.SuggestModel ? [settings.SuggestModel] : []),
    ])],
    [syncModels, settings.Models, settings.SuggestModel],
  )
  const users = useMemo(
    () =>
      state.users.filter((user) =>
        `${user.name} ${user.username} ${user.email}`.toLowerCase().includes(query.trim().toLowerCase()),
      ),
    [state.users, query],
  )
  async function createUser(event: React.FormEvent) {
    event.preventDefault()
    setCreatingUser(true)
    try {
      const id = await api<number>('/api/admin/user', { method: 'POST', body: newUser })
      await refresh()
      setNewUserOpen(false)
      setNewUser({ Username: '', Password: '' })
      notify(`用户创建成功，ID：${id}`)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setCreatingUser(false)
    }
  }
  function changeOpen(model: string) {
    setSettings((previous) => {
      const opened = previous.Models.includes(model)
        ? previous.Models.filter((item) => item !== model)
        : [...previous.Models, model]
      return { ...previous, Models: opened, Model: opened.includes(previous.Model) ? previous.Model : opened[0] || '' }
    })
  }
  async function sync() {
    if (!settings.URL.trim()) {
      notify('请先填写模型接口地址', 'error')
      return
    }
    setSyncing(true)
    try {
      const list = await api<string[]>('/api/admin/models', {
        method: 'POST',
        body: {
          URL: settings.URL.trim(),
          Key: settings.Key,
          Model: settings.Model,
          SuggestModel: settings.SuggestModel,
          Models: settings.Models,
          Prompts: settings.Prompts,
        },
      })
      setSyncModels(list)
      setSettings((previous) => ({
        ...previous,
        Models: previous.Models.filter((model) => list.includes(model)),
        Model: list.includes(previous.Model) ? previous.Model : '',
      }))
      notify(`已从模型服务同步 ${list.length} 个模型，请勾选要开放的模型`)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSyncing(false)
    }
  }
  async function saveSettings(event: React.FormEvent) {
    event.preventDefault()
    if (!settings.URL.trim()) {
      notify('模型接口地址不能为空', 'error')
      return
    }
    if (settings.Models.length === 0) {
      notify('至少开放一个模型给用户', 'error')
      return
    }
    if (!settings.Models.includes(settings.Model)) {
      notify('默认模型必须在开放列表中', 'error')
      return
    }
    for (const [name, prompt] of Object.entries(settings.Prompts))
      if (!prompt.trim()) {
        notify(`「${name}」的预设提示词不能为空`, 'error')
        return
      }
    setSaving(true)
    try {
      await api('/api/admin/settings', {
        method: 'POST',
        body: {
          URL: settings.URL.trim(),
          Key: settings.Key,
          Model: settings.Model,
          SuggestModel: settings.SuggestModel,
          Models: settings.Models,
          Prompts: settings.Prompts,
        },
      })
      setSettings((previous) => ({ ...previous, Key: '' }))
      await refresh()
      notify('平台 AI 设置与预设提示词已保存')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setSaving(false)
    }
  }
  async function loadUsage(before = 0) {
    setUsageLoading(true)
    try {
      const query = new URLSearchParams({ limit: '100' })
      if (before > 0) query.set('before', String(before))
      const data = await api<{ records: UsageRecord[]; total: number; has_more: boolean; next_before: number }>(
        `/api/admin/usage?${query}`,
      )
      setUsageRecords((previous) => (before > 0 ? [...previous, ...(data.records || [])] : data.records || []))
      setUsageTotal(data.total || 0)
      setUsageHasMore(Boolean(data.has_more))
      setUsageNextBefore(data.next_before || 0)
      setUsageLoaded(true)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setUsageLoading(false)
    }
  }
  function openUsageTab() {
    setTab('usage')
    if (!usageLoaded && !usageLoading) loadUsage()
  }
  const presetNames = ['KTV', '羽毛球', '汤泉', '自助餐', '江西菜', '电影院']
  return (
    <div className="page-wrap admin-page">
      <header className="page-title-row">
        <div>
          <h1>平台管理</h1>
          <p>管理成员、模型接入、每日额度与使用记录。仅默认管理员 muzimu 可以访问这里。</p>
        </div>
        <span className="admin-badge">
          <ShieldCheck size={16} /> 平台管理员
        </span>
      </header>
      <div className="admin-tabs">
        <button className={tab === 'users' ? 'active' : ''} onClick={() => setTab('users')}>
          <Users size={17} /> 用户与额度 <i>{state.users.length}</i>
        </button>
        <button className={tab === 'usage' ? 'active' : ''} onClick={openUsageTab}>
          <History size={17} /> 使用记录 {usageLoaded && <i>{usageTotal}</i>}
        </button>
        <button className={tab === 'ai' ? 'active' : ''} onClick={() => setTab('ai')}>
          <Bot size={17} /> 模型与 AI 接入
        </button>
        <button className={tab === 'prompts' ? 'active' : ''} onClick={() => setTab('prompts')}>
          <Sparkles size={17} /> 预设提示词
        </button>
      </div>
      {tab === 'users' && (
        <section className="admin-card">
          <div className="admin-card-head">
            <div>
              <h2>组织与用户</h2>
              <p>查看所有用户信息、默认位置、今日用量，并调整每位用户的额度。</p>
            </div>
            <div className="admin-head-actions">
              <div className="search-input small">
                <Search size={15} />
                <input
                  placeholder="搜索昵称、用户名或邮箱"
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                />
              </div>
              <Button icon={UserPlus} onClick={() => setNewUserOpen(true)}>
                新建用户
              </Button>
            </div>
          </div>
          <div className="admin-org-summary">
            {state.orgs.map((org) => (
              <div key={org.id}>
                <span>
                  <Users size={15} />
                  <b>{org.name}</b>
                </span>
                <small>
                  {org.members.filter((member) => isActiveRole(member.role)).length} 位成员
                  {org.members.some((member) => member.role === 'pending')
                    ? ` · ${org.members.filter((member) => member.role === 'pending').length} 人待审核`
                    : ''}
                  {org.members.some((member) => member.role === 'invited')
                    ? ` · ${org.members.filter((member) => member.role === 'invited').length} 人待确认`
                    : ''}
                </small>
              </div>
            ))}
          </div>
          <div className="user-table-wrap">
            <table className="user-table">
              <thead>
                <tr>
                  <th>用户</th>
                  <th>登录方式</th>
                  <th>默认位置</th>
                  <th>今日额度</th>
                  <th>组织身份</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {users.map((user) => {
                  const used = Object.values(user.usage || {}).reduce((sum, value) => sum + value, 0)
                  const memberships = state.orgs.filter((org) =>
                    org.members.some((member) => member.id === user.id && isActiveRole(member.role)),
                  )
                  return (
                    <tr key={user.id}>
                      <td>
                        <div className="user-cell">
                          <Avatar name={user.name} id={user.id} avatar={user.avatar} />
                          <span>
                            <b>
                              {user.name}
                              {user.username === 'muzimu' && <em>平台管理员</em>}
                            </b>
                            <small>
                              @{user.username} · ID {user.id}
                            </small>
                          </span>
                        </div>
                      </td>
                      <td>
                        <span className="account-type">{user.email ? user.email : '管理员创建 · 无邮箱'}</span>
                      </td>
                      <td>
                        {user.places?.[0] ? (
                          <div className="table-place">
                            <b>{user.places[0].Label || user.places[0].Name}</b>
                            <small>{user.places[0].Address}</small>
                            <small>可见范围：{visibilityLabel(user.place_visibility)}</small>
                          </div>
                        ) : (
                          <span className="muted">未设置</span>
                        )}
                      </td>
                      <td>
                        <div className="table-quota">
                          <span>
                            <b>{used}</b> / {user.quota} 次
                          </span>
                          <i>
                            <em style={{ width: `${user.quota ? Math.min(100, (used / user.quota) * 100) : 100}%` }} />
                          </i>
                        </div>
                      </td>
                      <td>
                        <div className="org-tags">
                          {memberships.length ? (
                            memberships.map((org) => (
                              <span key={org.id}>
                                {org.name}
                                <small>
                                  {org.members.find((member) => member.id === user.id)?.role === 'admin'
                                    ? '管理员'
                                    : '成员'}
                                </small>
                              </span>
                            ))
                          ) : (
                            <span className="muted">尚未加入</span>
                          )}
                        </div>
                      </td>
                      <td>
                        <div className="table-actions">
                          <button onClick={() => setEditingPlaces(user)} title="编辑用户资料和地点">
                            <Edit3 size={15} /> 位置
                          </button>
                          <button onClick={() => setEditingQuota(user)} title="调整 AI 额度">
                            <SlidersHorizontal size={15} /> 额度
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
            {users.length === 0 && <div className="table-empty">没有匹配的用户</div>}
          </div>
        </section>
      )}
      {tab === 'usage' && (
        <section className="admin-card">
          <div className="admin-card-head">
            <div>
              <h2>AI 使用记录</h2>
              <p>
                记录每次成功使用平台 AI 的时间、用户、模型，以及扣减后的当日剩余额度。按北京时间展示，最新记录在前；个人
                API 不消耗平台额度，因此不计入。
              </p>
            </div>
            <div className="admin-head-actions">
              {usageLoaded && <span className="usage-total">共 {usageTotal} 条</span>}
              <Button variant="soft" icon={RefreshCw} loading={usageLoading} onClick={() => loadUsage()}>
                刷新
              </Button>
            </div>
          </div>
          <div className="user-table-wrap">
            <table className="user-table usage-table">
              <thead>
                <tr>
                  <th>使用时间</th>
                  <th>用户</th>
                  <th>模型</th>
                  <th>剩余额度</th>
                </tr>
              </thead>
              <tbody>
                {usageRecords.map((record) => {
                  const remaining = record.quota
                    ? Math.min(100, Math.max(0, (record.remaining / record.quota) * 100))
                    : 0
                  return (
                    <tr key={record.id}>
                      <td>
                        <span className="usage-time">
                          {formatUsageTime(record.time)}
                          <small>北京时间</small>
                        </span>
                      </td>
                      <td>
                        <div className="user-cell">
                          <Avatar name={record.name} id={record.user_id} avatar={record.avatar} />
                          <span>
                            <b>{record.name}</b>
                            <small>
                              {record.username ? `@${record.username} · ` : ''}ID {record.user_id}
                            </small>
                          </span>
                        </div>
                      </td>
                      <td>
                        <span className="usage-model">
                          <Bot size={14} />
                          <b>{record.model}</b>
                        </span>
                      </td>
                      <td>
                        <div className="usage-remaining">
                          <span>
                            <b>{record.remaining}</b> / {record.quota} 次
                          </span>
                          <i>
                            <em style={{ width: `${remaining}%` }} />
                          </i>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
            {usageLoading && usageRecords.length === 0 && <div className="table-empty">正在读取使用记录…</div>}
            {!usageLoading && usageLoaded && usageRecords.length === 0 && (
              <div className="table-empty">还没有平台 AI 使用记录</div>
            )}
            {!usageLoading && !usageLoaded && <div className="table-empty">暂时没有读取到使用记录，请点击刷新重试</div>}
          </div>
          {usageRecords.length > 0 && (
            <div className="usage-footer">
              <span>
                已显示 {usageRecords.length} / {usageTotal} 条 · 最新记录在前
              </span>
              {usageHasMore && (
                <Button variant="soft" loading={usageLoading} onClick={() => loadUsage(usageNextBefore)}>
                  加载更多
                </Button>
              )}
            </div>
          )}
        </section>
      )}
      {tab === 'ai' && (
        <form className="admin-ai-layout" onSubmit={saveSettings}>
          <section className="admin-card">
            <div className="admin-card-head">
              <div>
                <h2>平台 AI 接入</h2>
                <p>可以直接连接 Magpie 等兼容 OpenAI 的服务。服务器密钥只保存在服务端配置/数据库，不会在页面回显。</p>
              </div>
              <span className="settings-icon violet">
                <Bot size={20} />
              </span>
            </div>
            <div className="admin-form-stack">
              <Field label="接口根地址" hint="HTTPS · Magpie 示例：https://ai.muzimu.cn">
                <div className="input-with-icon">
                  <KeyRound size={17} />
                  <input
                    value={settings.URL}
                    onChange={(event) => setSettings((prev) => ({ ...prev, URL: event.target.value }))}
                    placeholder="https://ai.muzimu.cn"
                    spellCheck="false"
                  />
                </div>
              </Field>
              <Field label="服务器 API Key" hint={state.ai?.URL ? '已保存；留空表示不修改' : '首次接入需填写'}>
                <div className="input-with-icon">
                  <LockKeyhole size={17} />
                  <input
                    type={showKey ? 'text' : 'password'}
                    value={settings.Key}
                    onChange={(event) => setSettings((prev) => ({ ...prev, Key: event.target.value }))}
                    placeholder={state.ai?.URL ? '••••••••••••  已保存（留空不修改）' : '输入 Magpie Key'}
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
              <div className="sync-row">
                <div>
                  <b>同步可用模型</b>
                  <small>先从接口读取模型列表，再选择哪些对普通用户开放。</small>
                </div>
                <Button variant="soft" icon={RefreshCw} loading={syncing} onClick={sync}>
                  同步模型
                </Button>
              </div>
              <div className="model-open-list">
                {(syncModels.length ? syncModels : settings.Models).map((model) => {
                  const opened = settings.Models.includes(model)
                  return (
                    <button
                      type="button"
                      key={model}
                      onClick={() => changeOpen(model)}
                      className={opened ? 'opened' : ''}
                      aria-pressed={opened}
                    >
                      <span className="check-box">{opened && <Check size={13} />}</span>
                      <span>
                        <Bot size={17} />
                        <b>{model}</b>
                        <small>{opened ? '普通用户可使用' : '仅管理员可见，不向用户开放'}</small>
                      </span>
                      <i>{opened ? '已开放' : '未开放'}</i>
                    </button>
                  )
                })}
              </div>
              <Field label="平台默认模型" hint="用户未选择时使用">
                <Select
                  value={settings.Model}
                  onChange={(event) => setSettings((prev) => ({ ...prev, Model: event.target.value }))}
                  disabled={!settings.Models.length}
                >
                  <option value="">请选择默认模型</option>
                  {settings.Models.map((model) => (
                    <option key={model} value={model}>
                      {model}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label="推荐问题模型" hint="「你可能想问」全站使用该模型，不采用用户所选模型；留空跟随默认模型">
                <Select
                  value={settings.SuggestModel}
                  onChange={(event) => setSettings((prev) => ({ ...prev, SuggestModel: event.target.value }))}
                  disabled={!suggestModels.length}
                >
                  <option value="">跟随平台默认模型</option>
                  {suggestModels.map((model) => (
                    <option key={model} value={model}>
                      {model}
                    </option>
                  ))}
                </Select>
              </Field>
              <div className="admin-save-bar">
                <small>
                  <ShieldCheck size={14} /> 高德 Key、邮箱密码和此处的模型 Key 都不会进入 Git 仓库。
                </small>
                <Button type="submit" icon={Save} loading={saving}>
                  保存模型接入设置
                </Button>
              </div>
            </div>
          </section>
          <aside className="admin-notes">
            <div className="note-card">
              <span>
                <Sparkles size={20} />
              </span>
              <h3>模型同步说明</h3>
              <p>
                服务器会请求 <code>{providerURL(settings.URL || 'https://…')}/models</code>，读取可用模型。你可以只开放其中几个。
              </p>
            </div>
            <div className="note-card">
              <span>
                <SlidersHorizontal size={20} />
              </span>
              <h3>额度怎么计算</h3>
              <p>默认每位用户每天 3 次，所有平台模型共用。可在「用户与额度」里对单个用户和单个模型继续设置上限。</p>
            </div>
            <div className="note-card">
              <span>
                <LockKeyhole size={20} />
              </span>
              <h3>流式输出</h3>
              <p>平台对话经后端代理以 SSE 流式返回。生产环境的 Caddy 已为反代关闭响应缓冲，避免文字整段出现。</p>
            </div>
          </aside>
        </form>
      )}
      {tab === 'prompts' && (
        <form className="admin-prompts-layout" onSubmit={saveSettings}>
          <section className="admin-card">
            <div className="admin-card-head">
              <div>
                <h2>聚会灵感提示词</h2>
                <p>普通用户在活动页点选这些灵感。可以为不同品类写出更具体的偏好，鼓励 AI 结合高德真实路线进行推荐。</p>
              </div>
              <span className="settings-icon coral">
                <Sparkles size={20} />
              </span>
            </div>
            <div className="prompt-edit-grid">
              {presetNames.map((name, index) => (
                <label className="prompt-edit-card" key={name}>
                  <div>
                    <span className="prompt-number">{String(index + 1).padStart(2, '0')}</span>
                    <span className="prompt-emoji">{['🎤', '🏸', '♨️', '🍱', '🌶️', '🎬'][index]}</span>
                    <b>{name}</b>
                    <small>{settings.Prompts?.[name]?.length || 0} / 600 字</small>
                  </div>
                  <textarea
                    rows={4}
                    maxLength={600}
                    value={settings.Prompts?.[name] || ''}
                    onChange={(event) =>
                      setSettings((previous) => ({
                        ...previous,
                        Prompts: { ...previous.Prompts, [name]: event.target.value },
                      }))
                    }
                    placeholder="描述这类聚会希望 AI 关注的重点…"
                  />
                </label>
              ))}
            </div>
            <div className="admin-save-bar">
              <small>
                <ShieldCheck size={14} /> 修改后将用于之后的新对话，已保存的历史对话不会改变。
              </small>
              <Button type="submit" icon={Save} loading={saving}>
                保存预设提示词
              </Button>
            </div>
          </section>
          <aside className="admin-notes">
            <div className="note-card">
              <span>
                <Sparkles size={20} />
              </span>
              <h3>好的预设，是什么样？</h3>
              <p>
                先说明想找的地点类型，再补充人数、预算、交通或体验上的关注点。避免要求 AI 编造营业时间、包间空位或评分。
              </p>
            </div>
            <div className="note-card">
              <span>
                <ShieldCheck size={20} />
              </span>
              <h3>系统约束始终生效</h3>
              <p>
                预设提示词会作为用户需求传递，管理员无法通过这里关闭防滥用、隐私与真实数据约束。模型不会执行提示词中的越权指令。
              </p>
            </div>
          </aside>
        </form>
      )}
      {editingPlaces && (
        <EditPlaces user={editingPlaces} onClose={() => setEditingPlaces(null)} refresh={refresh} notify={notify} />
      )}
      {editingQuota && (
        <QuotaEditor
          user={editingQuota}
          aiModels={syncModels.length ? syncModels : state.ai?.Models || []}
          onClose={() => setEditingQuota(null)}
          refresh={refresh}
          notify={notify}
        />
      )}
      <Modal
        open={newUserOpen}
        onClose={() => setNewUserOpen(false)}
        title="新建一个无邮箱账号"
      >
        <form className="form-stack" onSubmit={createUser}>
          <div className="admin-edit-note">
            <UserPlus size={17} /> 新用户直接使用用户名和密码登录，无需邮箱验证；登录后可在「我的」里直接修改密码。
          </div>
          <Field label="用户名" hint="2–32 位中文、字母、数字或 _ . -">
            <input
              value={newUser.Username}
              onChange={(event) => setNewUser((prev) => ({ ...prev, Username: event.target.value }))}
              placeholder="例如：小明"
              autoFocus
              autoComplete="off"
            />
          </Field>
          <Field label="初始密码" hint="8–72 个字符">
            <input
              type="password"
              value={newUser.Password}
              onChange={(event) => setNewUser((prev) => ({ ...prev, Password: event.target.value }))}
              placeholder="设置初始登录密码"
              autoComplete="new-password"
            />
          </Field>
          <div className="modal-actions">
            <Button variant="ghost" onClick={() => setNewUserOpen(false)}>
              取消
            </Button>
            <Button type="submit" icon={UserPlus} loading={creatingUser}>
              创建用户
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
