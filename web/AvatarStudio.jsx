import React, { useEffect, useState } from 'react'
import { Check, Sparkles, Trash2 } from 'lucide-react'
import { api, generateLocalAvatarSeeds } from './api.js'
import { avatarURL, sanitizeAvatarSVG } from './avatar.js'
import { Avatar, Button, Modal } from './ui.jsx'

const MAX_DRAFTS = 48
const AVATAR_STYLE_NAME = 'DiceBear Adventurer'
const AVATAR_STYLE_URL = 'https://www.dicebear.com/styles/adventurer/'
const AVATAR_STYLE_CREDIT = 'Lisa Wischofsky · CC BY 4.0'
const draftsKey = (uid) => `mezm_avatar_drafts_${uid}`
const selectedKey = (uid) => `mezm_avatar_selected_${uid}`

function newDraftId() {
  if (typeof crypto !== 'undefined' && crypto.randomUUID) return crypto.randomUUID()
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

function loadDrafts(uid) {
  try {
    const raw = JSON.parse(localStorage.getItem(draftsKey(uid)) || '[]')
    if (!Array.isArray(raw)) return []
    const seen = new Set()
    const ids = new Set()
    const drafts = []
    for (const item of raw) {
      const svg = sanitizeAvatarSVG(item?.svg || '')
      if (!svg || seen.has(svg)) continue
      seen.add(svg)
      let id = String(item?.id || '')
      if (!id || ids.has(id)) id = newDraftId()
      ids.add(id)
      drafts.push({ id, svg, created: Number(item?.created) || Date.now() })
    }
    return drafts.slice(-MAX_DRAFTS)
  } catch {
    return []
  }
}

export default function AvatarStudio({ open, onClose, me, localAI, selectedModel, remaining, refresh, notify }) {
  const [drafts, setDrafts] = useState(() => loadDrafts(me.id))
  const [selectedId, setSelectedId] = useState(() => {
    try {
      const saved = localStorage.getItem(selectedKey(me.id)) || ''
      return drafts.some((item) => item.id === saved) ? saved : drafts[0]?.id || ''
    } catch {
      return drafts[0]?.id || ''
    }
  })
  const [generating, setGenerating] = useState(false)
  const [saving, setSaving] = useState(false)
  const selected = drafts.find((item) => item.id === selectedId) || null
  const usingLocal = !!localAI.enabled
  const currentAvatar = me.avatar || ''

  useEffect(() => {
    try {
      if (drafts.length) localStorage.setItem(draftsKey(me.id), JSON.stringify(drafts))
      else localStorage.removeItem(draftsKey(me.id))
      if (selectedId && drafts.some((item) => item.id === selectedId)) {
        localStorage.setItem(selectedKey(me.id), selectedId)
      } else {
        localStorage.removeItem(selectedKey(me.id))
      }
    } catch {}
  }, [drafts, selectedId, me.id])

  async function generate() {
    if (generating || saving) return
    setGenerating(true)
    try {
      let seeds
      if (usingLocal) {
        seeds = await generateLocalAvatarSeeds(localAI, me.name)
      } else {
        const data = await api('/api/profile/avatar/generate', {
          method: 'POST',
          body: { Model: selectedModel || '' },
        })
        seeds = data.seeds || []
        await refresh(true)
      }
      const { renderAdventurerAvatars } = await import('./adventurer.js')
      const generated = renderAdventurerAvatars(seeds, newDraftId())
      const existing = new Set(drafts.map((item) => item.svg))
      const fresh = []
      for (const svg of generated) {
        if (!svg || existing.has(svg)) continue
        existing.add(svg)
        fresh.push({ id: newDraftId(), svg, created: Date.now() })
      }
      if (!fresh.length) {
        notify(generated.length ? '新方案和已有方案重复了，再生成一组试试' : 'AI 没有返回可用的头像方案，请重试', 'error')
        return
      }
      setDrafts([...drafts, ...fresh].slice(-MAX_DRAFTS))
      setSelectedId(fresh[0].id)
      notify(`已生成 ${fresh.length} 个新方案，全部保留在下方供你点选`)
    } catch (error) {
      notify(error.message, 'error')
    } finally {
      setGenerating(false)
    }
  }

  async function applySelected() {
    if (!selected || saving || generating || selected.svg === currentAvatar) return
    setSaving(true)
    try {
      await api('/api/profile/avatar', { method: 'POST', body: { Avatar: selected.svg } })
      await refresh()
      notify('头像已更新，所有页面都会显示新头像')
    } catch (error) {
      notify(error.message, 'error')
    } finally {
      setSaving(false)
    }
  }

  async function resetAvatar() {
    if (saving || generating || !currentAvatar) return
    setSaving(true)
    try {
      await api('/api/profile/avatar', { method: 'POST', body: { Avatar: '' } })
      await refresh()
      notify('已恢复预设头像，生成过的方案仍保留在下方')
    } catch (error) {
      notify(error.message, 'error')
    } finally {
      setSaving(false)
    }
  }

  function clearDrafts() {
    if (saving || generating) return
    setDrafts([])
    setSelectedId('')
    notify('已清空本机保存的头像方案')
  }

  return (
    <Modal open={open} onClose={onClose} title="AI 头像工坊" eyebrow="AVATAR STUDIO" size="large">
      <div className="avatar-studio">
        <p className="avatar-studio-lead">
          沿用系统预设的 {AVATAR_STYLE_NAME} 画风，根据昵称「{me.name}」生成 SVG 头像方案。方案先保存在本机浏览器里预览，只有点击「使用此头像」并确认后才会更新到账号。
        </p>
        <p className="avatar-studio-credit">
          画风：
          <a href={AVATAR_STYLE_URL} target="_blank" rel="noreferrer">
            {AVATAR_STYLE_NAME}
          </a>{' '}
          · {AVATAR_STYLE_CREDIT}
        </p>
        <div className="avatar-studio-top">
          <div className="avatar-studio-current">
            <Avatar name={me.name} id={me.id} avatar={currentAvatar} className="avatar-studio-current-avatar" />
            <div>
              <span className="eyebrow">CURRENT</span>
              <b>当前头像</b>
              <small>{currentAvatar ? '你正在使用的自定义 SVG 头像' : '当前为系统预设头像'}</small>
            </div>
          </div>
          <div className="avatar-studio-generate">
            <Button icon={Sparkles} loading={generating} disabled={saving} onClick={generate}>
              {drafts.length ? '重新生成 4 个方案' : '生成 4 个方案'}
            </Button>
            <small>
              {usingLocal
                ? `使用我的 API${localAI.model ? `（${localAI.model}）` : ''}直接生成，不消耗平台额度`
                : `使用平台 AI${selectedModel ? `（${selectedModel}）` : ''}，每次生成消耗 1 次今日额度 · 剩余 ${remaining} 次`}
            </small>
          </div>
        </div>

        <div className="avatar-studio-gallery-head">
          <div>
            <b>头像方案</b>
            <small>
              {drafts.length
                ? `共 ${drafts.length} 个方案，点击任意头像预览；重新生成不会清空已有方案`
                : '还没有生成方案，点击上方按钮开始'}
            </small>
          </div>
          {drafts.length > 0 && <span className="avatar-studio-count">{drafts.length} 个</span>}
        </div>

        {drafts.length === 0 && !generating ? (
          <div className="avatar-studio-empty">
            <span>
              <Sparkles size={24} />
            </span>
            <b>先来一组 AI 头像方案</b>
          <p>沿用预置的 {AVATAR_STYLE_NAME} 画风生成 4 个 SVG 头像，先在这里本地预览。</p>
          </div>
        ) : (
          <div className="avatar-studio-grid" role="radiogroup" aria-label="AI 头像方案">
            {drafts.map((item, index) => {
              const active = item.id === selectedId
              const applied = item.svg === currentAvatar
              return (
                <button
                  key={item.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  className={`avatar-option ${active ? 'active' : ''}`}
                  onClick={() => setSelectedId(item.id)}
                  title={`方案 ${index + 1}${applied ? '（当前使用）' : ''}`}
                >
                  <span className="avatar-option-img">
                    <img src={avatarURL(item.svg)} alt="" />
                  </span>
                  <span className="avatar-option-meta">
                    <small>方案 {index + 1}</small>
                    {active && (
                      <span className="avatar-option-check">
                        <Check size={12} />
                      </span>
                    )}
                    {applied && <em>使用中</em>}
                  </span>
                </button>
              )
            })}
            {generating &&
              Array.from({ length: 4 }).map((_, index) => (
                <div className="avatar-option avatar-option-loading" key={`avatar-loading-${index}`} aria-hidden="true">
                  <span className="avatar-option-img" />
                  <span className="avatar-option-meta">
                    <small>生成中…</small>
                  </span>
                </div>
              ))}
          </div>
        )}

        {selected && (
          <div className="avatar-studio-preview-note">
            <span>已选方案 {drafts.findIndex((item) => item.id === selectedId) + 1}</span>
            {selected.svg === currentAvatar ? (
              <em>
                <Check size={13} /> 当前正在使用
              </em>
            ) : (
              <em>尚未应用，点击下方按钮确认后才会更新</em>
            )}
          </div>
        )}

        <div className="avatar-studio-actions">
          <div className="avatar-studio-actions-left">
            {currentAvatar && (
              <button type="button" className="text-btn" onClick={resetAvatar} disabled={saving || generating}>
                恢复预设头像
              </button>
            )}
            {drafts.length > 0 && (
              <button type="button" className="text-btn danger" onClick={clearDrafts} disabled={saving || generating}>
                <Trash2 size={13} /> 清空方案
              </button>
            )}
          </div>
          <div className="avatar-studio-actions-main">
            <Button variant="ghost" onClick={onClose}>
              完成
            </Button>
            <Button
              icon={Check}
              loading={saving}
              disabled={!selected || generating || selected.svg === currentAvatar}
              onClick={applySelected}
            >
              {selected && selected.svg === currentAvatar ? '已使用此头像' : '使用此头像'}
            </Button>
          </div>
        </div>
      </div>
    </Modal>
  )
}
