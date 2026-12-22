import type { PageProps, Friend, DialogProps, FriendCandidate, Account } from './types.ts'
import React, { useEffect, useState } from 'react'
import {
  CalendarPlus,
  Check,
  Clock3,
  EyeOff,
  MapPin,
  Search,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react'
import { api, errorMessage } from './api.ts'
import { Avatar, Button, Confirm, EmptyState, Modal, ModeIcon, placeTitle, transportLabel } from './ui.tsx'

function FriendPlace({ friend, compact = false }: { friend: Friend; compact?: boolean }) {
  if (!friend.place) {
    const hidden = friend.has_place && friend.friend_place_visible === false
    return (
      <div className={`friend-place empty ${hidden ? 'hidden' : ''} ${compact ? 'compact' : ''}`}>
        <span>
          {hidden ? <EyeOff size={16} /> : <MapPin size={16} />}
        </span>
        <div>
          <b>{hidden ? '默认出发地已对好友隐藏' : '尚未设置默认出发地'}</b>
          <small>{hidden ? '对方重新开启好友可见后才会显示' : '可以等对方补充后再看看'}</small>
        </div>
      </div>
    )
  }
  return (
    <div className={`friend-place ${compact ? 'compact' : ''}`}>
      <span>
        <MapPin size={16} />
      </span>
      <div>
        <b>{placeTitle(friend.place)}</b>
        <small>{friend.place.Address || friend.place.Name}</small>
      </div>
      <em>
        <ModeIcon mode={friend.place.Mode} size={14} />
        {transportLabel(friend.place.Mode)}
      </em>
    </div>
  )
}

function FriendPickerModal({
  open,
  friends,
  onClose,
  onConfirm,
}: DialogProps & { friends: Friend[]; onConfirm: (ids: number[]) => void }) {
  const [selected, setSelected] = useState(new Set<number>())
  useEffect(() => {
    if (open) setSelected(new Set())
  }, [open])
  function toggle(id: number) {
    setSelected((previous) => {
      const next = new Set(previous)
      next.has(id) ? next.delete(id) : next.add(id)
      return next
    })
  }
  return (
    <Modal open={open} onClose={onClose} title="选择一起活动的好友" size="medium">
      <div className="friend-picker-copy">
        <Users size={18} />
        <p>选 1 位会创建不归属组织的双人活动；选 2 位及以上会自动创建一个新组织。</p>
      </div>
      <div className="member-select-grid friend-picker-grid">
        {friends.map((friend) => {
          const active = selected.has(friend.id)
          return (
            <button
              type="button"
              key={friend.id}
              className={`member-option ${active ? 'checked' : ''}`}
              onClick={() => toggle(friend.id)}
              aria-pressed={active}
            >
              <Avatar name={friend.name} id={friend.id} avatar={friend.avatar} />
              <span>
                <b>{friend.name}</b>
                <small>
                  {friend.place
                    ? `${placeTitle(friend.place)} · ${transportLabel(friend.place.Mode)}`
                    : friend.has_place && friend.friend_place_visible === false
                      ? '默认出发地已隐藏'
                      : '尚未设置默认出发地'}
                </small>
              </span>
              <i>{active && <Check size={13} />}</i>
            </button>
          )
        })}
      </div>
      <div className="modal-actions friend-picker-actions">
        <span>已选择 {selected.size} 位好友</span>
        <div>
          <Button variant="ghost" onClick={onClose}>
            取消
          </Button>
          <Button
            icon={CalendarPlus}
            disabled={selected.size === 0}
            onClick={() => {
              const ids = [...selected]
              onClose()
              onConfirm(ids)
            }}
          >
            下一步，设置活动
          </Button>
        </div>
      </div>
    </Modal>
  )
}

export default function Friends({
  state,
  refresh,
  notify,
  onStartActivity,
}: PageProps & { onStartActivity: (ids: number[]) => void }) {
  const friends = state.friends || []
  const requests = state.friend_requests || { incoming: [], outgoing: [] }
  const incoming = requests.incoming || []
  const outgoing = requests.outgoing || []
  const [query, setQuery] = useState('')
  const [candidate, setCandidate] = useState<FriendCandidate | null>(null)
  const [searchMessage, setSearchMessage] = useState('')
  const [searching, setSearching] = useState(false)
  const [busyKey, setBusyKey] = useState('')
  const [pickerOpen, setPickerOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<Friend | null>(null)

  async function search(event: React.FormEvent) {
    event.preventDefault()
    const username = query.trim()
    if (!username || searching) return
    setSearching(true)
    setCandidate(null)
    setSearchMessage('')
    try {
      const data = await api<{ user: FriendCandidate }>('/api/friend', {
        method: 'POST',
        body: { Action: 'search', Username: username },
      })
      setCandidate(data.user)
    } catch (error) {
      setSearchMessage(errorMessage(error))
    } finally {
      setSearching(false)
    }
  }

  async function act(action: string, user: Account, key: string, successMessage?: string) {
    setBusyKey(key)
    try {
      const result = await api<{ status: string }>('/api/friend', {
        method: 'POST',
        body: { Action: action, User: user.id },
      })
      await refresh(true)
      if (action === 'request') {
        setCandidate((previous) =>
          previous?.id === user.id
            ? { ...previous, relation: result.status === 'accepted' ? 'friend' : 'outgoing' }
            : previous,
        )
        notify(
          result.status === 'accepted'
            ? `你和「${user.name}」已成为好友`
            : `已向「${user.name}」发送好友申请`,
        )
      } else {
        setCandidate((previous) => {
          if (previous?.id !== user.id) return previous
          const relation = {
            accept: 'friend',
            reject: 'none',
            cancel: 'none',
            remove: 'none',
          }[action]
          return relation ? { ...previous, relation } : previous
        })
        notify(successMessage || '好友状态已更新')
      }
      return result
    } catch (error) {
      notify(errorMessage(error), 'error')
      return null
    } finally {
      setBusyKey('')
    }
  }

  function candidateAction() {
    if (!candidate) return null
    const key = `candidate-${candidate.id}`
    if (candidate.relation === 'self') return <span className="friend-search-status">这是你自己</span>
    if (candidate.relation === 'friend') return <span className="friend-search-status done">已是好友</span>
    if (candidate.relation === 'outgoing') return <span className="friend-search-status">等待对方确认</span>
    if (candidate.relation === 'incoming')
      return (
        <div className="friend-search-inline-actions">
          <Button
            size="sm"
            icon={Check}
            loading={busyKey === key}
            disabled={!!busyKey && busyKey !== key}
            onClick={() => act('accept', candidate, key, `已通过「${candidate.name}」的好友申请`)}
          >
            通过
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={!!busyKey}
            onClick={() => act('reject', candidate, key, '已婉拒好友申请')}
          >
            婉拒
          </Button>
        </div>
      )
    return (
      <Button
        size="sm"
        icon={UserPlus}
        loading={busyKey === key}
        disabled={!!busyKey}
        onClick={() => act('request', candidate, key)}
      >
        添加好友
      </Button>
    )
  }

  return (
    <div className="page-wrap friends-page">
      <header className="page-title-row friends-title-row">
        <div>
          <h1>好友</h1>
          <p>常联系的人放在一起，约见面时一选就能出发。</p>
        </div>
        <Button icon={Users} disabled={friends.length === 0} onClick={() => setPickerOpen(true)}>
          多选好友发起活动
        </Button>
      </header>

      <div className="friends-layout">
        <main className="friends-main">
          {(incoming.length > 0 || outgoing.length > 0) && (
            <section className="friends-panel friend-requests-panel">
              <div className="friends-panel-head">
                <div>
                  <h2>好友申请</h2>
                  <p>通过后，双方就能看到彼此的默认出发地和交通方式。</p>
                </div>
                <span>{incoming.length + outgoing.length} 条待处理</span>
              </div>
              {incoming.length > 0 && (
                <div className="friend-request-group">
                  <h3>
                    收到的申请 <i>{incoming.length}</i>
                  </h3>
                  {incoming.map((user) => {
                    const key = `incoming-${user.id}`
                    return (
                      <article className="friend-request-row" key={user.id}>
                        <Avatar name={user.name} id={user.id} avatar={user.avatar} />
                        <div>
                          <b>{user.name}</b>
                          <small>@{user.username} · 想添加你为好友</small>
                        </div>
                        <div className="friend-request-actions">
                          <Button
                            size="sm"
                            icon={Check}
                            loading={busyKey === key}
                            disabled={!!busyKey && busyKey !== key}
                            onClick={() => act('accept', user, key, `已通过「${user.name}」的好友申请`)}
                          >
                            通过
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={!!busyKey}
                            onClick={() => act('reject', user, key, '已婉拒好友申请')}
                          >
                            婉拒
                          </Button>
                        </div>
                      </article>
                    )
                  })}
                </div>
              )}
              {outgoing.length > 0 && (
                <div className="friend-request-group outgoing">
                  <h3>
                    我发出的申请 <i>{outgoing.length}</i>
                  </h3>
                  {outgoing.map((user) => {
                    const key = `outgoing-${user.id}`
                    return (
                      <article className="friend-request-row" key={user.id}>
                        <Avatar name={user.name} id={user.id} avatar={user.avatar} />
                        <div>
                          <b>{user.name}</b>
                          <small>@{user.username} · 等待对方确认</small>
                        </div>
                        <Button
                          size="sm"
                          variant="ghost"
                          loading={busyKey === key}
                          disabled={!!busyKey && busyKey !== key}
                          onClick={() => act('cancel', user, key, '已撤回好友申请')}
                        >
                          撤回
                        </Button>
                      </article>
                    )
                  })}
                </div>
              )}
            </section>
          )}

          <section className="friends-panel">
            <div className="friends-panel-head">
              <div>
                <h2>我的好友</h2>
                <p>好友允许展示时，默认出发地与交通方式会显示在这里。</p>
              </div>
              <span>{friends.length} 位好友</span>
            </div>
            {friends.length > 0 ? (
              <div className="friend-card-grid">
                {friends.map((friend) => (
                  <article className="friend-card" key={friend.id}>
                    <div className="friend-card-head">
                      <Avatar name={friend.name} id={friend.id} avatar={friend.avatar} size="avatar-lg" />
                      <div>
                        <b>{friend.name}</b>
                        <small>@{friend.username}</small>
                      </div>
                    </div>
                    <FriendPlace friend={friend} />
                    <div className="friend-card-actions">
                      <Button size="sm" icon={CalendarPlus} onClick={() => onStartActivity([friend.id])}>
                        发起双人活动
                      </Button>
                      <button
                        type="button"
                        className="friend-remove-button"
                        onClick={() => setRemoveTarget(friend)}
                      >
                        <Trash2 size={14} /> 删除好友
                      </button>
                    </div>
                  </article>
                ))}
              </div>
            ) : (
              <EmptyState
                icon={UserPlus}
                title="还没有好友"
                text="在右侧输入对方的完整用户名，精准找到后就能发送好友申请。"
              />
            )}
          </section>
        </main>

        <aside className="friends-side">
          <section className="friends-panel friend-search-card">
            <div className="friend-search-heading">
              <span>
                <UserPlus size={19} />
              </span>
              <div>
                <h2>精准添加好友</h2>
                <p>请输入完整用户名，不支持模糊匹配。</p>
              </div>
            </div>
            <form className="friend-search-form" onSubmit={search}>
              <div className="input-with-icon">
                <Search size={16} />
                <input
                  value={query}
                  onChange={(event) => {
                    setQuery(event.target.value)
                    setCandidate(null)
                    setSearchMessage('')
                  }}
                  placeholder="输入完整用户名"
                  maxLength={64}
                  autoComplete="off"
                />
              </div>
              <Button type="submit" loading={searching} disabled={!query.trim()}>
                查找
              </Button>
            </form>
            {searchMessage && <p className="friend-search-message">{searchMessage}</p>}
            {candidate && (
              <article className="friend-search-result">
                <Avatar name={candidate.name} id={candidate.id} avatar={candidate.avatar} size="avatar-lg" />
                <div>
                  <b>{candidate.name}</b>
                  <small>@{candidate.username}</small>
                </div>
                {candidateAction()}
              </article>
            )}
            <div className="friend-privacy-note">
              <Clock3 size={15} />
              <p>
                对方可在「我的」里选择需要确认或直接通过。成为好友后，若对方允许，你会在好友页看到其默认出发地与交通方式。
              </p>
            </div>
          </section>
          <section className="friend-tip-card">
            <Users size={21} />
            <div>
              <b>想约一群人？</b>
              <p>点右上角「多选好友发起活动」。选择多位好友时，会自动生成一个以大家用户名命名的组织。</p>
            </div>
          </section>
        </aside>
      </div>

      <FriendPickerModal
        open={pickerOpen}
        friends={friends}
        onClose={() => setPickerOpen(false)}
        onConfirm={onStartActivity}
      />
      <Confirm
        open={!!removeTarget}
        title="删除好友？"
        text={removeTarget ? `删除「${removeTarget.name}」后，你们将不能再查看彼此的默认出发地，也不会再出现在「我的好友」中。` : ''}
        confirmText="删除好友"
        danger
        busy={busyKey.startsWith('remove-')}
        onClose={() => busyKey || setRemoveTarget(null)}
        onConfirm={async () => {
          if (!removeTarget) return
          const result = await act('remove', removeTarget, `remove-${removeTarget.id}`, `已删除好友「${removeTarget.name}」`)
          if (result) setRemoveTarget(null)
        }}
      />
    </div>
  )
}
