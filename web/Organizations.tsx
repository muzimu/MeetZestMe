import type { PageProps, Organization, Member, InviteCandidate, DialogProps, Notify } from './types.ts'
import React, { useEffect, useState } from 'react'
import { Check, ChevronRight, Clock3, Copy, Link2, Pencil, Plus, Search, ShieldCheck, Trash2, UserPlus, Users } from 'lucide-react'
import { api, errorMessage } from './api.ts'
import {
  Avatar,
  AvatarStack,
  Button,
  Confirm,
  EmptyState,
  Field,
  Modal,
  isActiveRole,
  transportLabel,
  visibilityLabel,
} from './ui.tsx'

function InviteMemberModal({
  open,
  onClose,
  org,
  notify,
  onChanged,
  onLink,
  linkBusy,
}: DialogProps & { org: Organization; notify: Notify; onChanged: () => void; onLink: () => void; linkBusy: boolean }) {
  const [username, setUsername] = useState('')
  const [results, setResults] = useState<InviteCandidate[]>([])
  const [searched, setSearched] = useState(false)
  const [searching, setSearching] = useState(false)
  const [invitingId, setInvitingId] = useState<number | null>(null)
  const [message, setMessage] = useState('')

  useEffect(() => {
    if (open) {
      setUsername('')
      setResults([])
      setSearched(false)
      setMessage('')
      setInvitingId(null)
    }
  }, [open, org?.id])

  async function lookup(event: React.FormEvent) {
    event.preventDefault()
    const value = username.trim()
    if (!value) return
    setSearching(true)
    setResults([])
    setSearched(false)
    setMessage('')
    try {
      const data = await api<{ users: InviteCandidate[] }>('/api/org', {
        method: 'POST',
        body: { Action: 'find_user', Org: org.id, Username: value },
      })
      setResults(data.users || [])
      setSearched(true)
    } catch (error) {
      setMessage(errorMessage(error))
    } finally {
      setSearching(false)
    }
  }

  async function invite(user: InviteCandidate) {
    if (!user || user.status || invitingId) return
    setInvitingId(user.id)
    try {
      const result = await api<{ joined: boolean }>('/api/org', {
        method: 'POST',
        body: { Action: 'invite_user', Org: org.id, User: user.id },
      })
      await onChanged()
      notify(
        result.joined
          ? `已将「${user.name}」直接加入组织`
          : `已向「${user.name}」发出邀请，等待对方手动确认`,
      )
      onClose()
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setInvitingId(null)
    }
  }

  return (
    <Modal open={open} onClose={onClose} title="邀请新成员" size="medium">
      <div className="invite-member-modal">
        <div className="invite-direct-head">
          <h3>模糊搜索用户</h3>
          <p>输入用户名中的任意关键字，选择要邀请的用户加入「{org?.name}」。</p>
        </div>
        <form className="invite-user-search" onSubmit={lookup}>
          <div className="input-with-icon">
            <Search size={16} />
            <input
              value={username}
              onChange={(event) => {
                setUsername(event.target.value)
                setResults([])
                setSearched(false)
                setMessage('')
              }}
              placeholder="输入用户名关键字"
              maxLength={64}
              autoFocus
            />
          </div>
          <Button type="submit" variant="soft" loading={searching} disabled={!username.trim()}>
            搜索用户
          </Button>
        </form>
        {results.length > 0 && (
          <div className="invite-user-results">
            <div className="invite-results-head">
              <span>找到 {results.length} 位匹配用户</span>
              <small>最多显示 12 位</small>
            </div>
            {results.map((user) => (
              <article className="invite-user-result" key={user.id}>
                <Avatar name={user.name} id={user.id} avatar={user.avatar} />
                <div>
                  <b>{user.name}</b>
                  <small>@{user.username}</small>
                </div>
                {user.status ? (
                  <span className="invite-status-tag">
                    {user.status === 'member' ? '已在组织中' : user.status === 'pending' ? '申请待审核' : '邀请待确认'}
                  </span>
                ) : (
                  <Button
                    icon={UserPlus}
                    loading={invitingId === user.id}
                    disabled={!!invitingId}
                    onClick={() => invite(user)}
                  >
                    发出邀请
                  </Button>
                )}
              </article>
            ))}
          </div>
        )}
        {searched && results.length === 0 && (
          <p className="invite-empty-message">没有找到匹配的用户，请检查用户名关键字。</p>
        )}
        {message && <p className="invite-search-message">{message}</p>}
        <div className="invite-link-divider">
          <span>或者分享邀请链接</span>
        </div>
        <div className="invite-link-callout">
          <div>
            <b>把链接发给朋友</b>
            <p>链接 7 天内有效，可多人使用。用户主动通过链接加入时会直接成为成员。</p>
          </div>
          <Button icon={Link2} loading={linkBusy} onClick={onLink}>
            生成邀请链接
          </Button>
        </div>
      </div>
      <div className="modal-actions">
        <Button variant="ghost" onClick={onClose}>
          关闭
        </Button>
      </div>
    </Modal>
  )
}

export default function Organizations({
  state,
  refresh,
  notify,
  initialId,
}: PageProps & { initialId: number | string }) {
  const orgs = state.orgs
  const [selectedId, setSelectedId] = useState<number | undefined>(initialId ? Number(initialId) : orgs[0]?.id)
  const [createOpen, setCreateOpen] = useState(false)
  const [joinOpen, setJoinOpen] = useState(false)
  const [name, setName] = useState('')
  const [target, setTarget] = useState('')
  const [busy, setBusy] = useState(false)
  const [invite, setInvite] = useState<{ url: string; org: string; expires: number } | null>(null)
  const [inviteOpen, setInviteOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<Member | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Organization | null>(null)
  const [renameOpen, setRenameOpen] = useState(false)
  const [renameName, setRenameName] = useState('')
  useEffect(() => {
    if (initialId) setSelectedId(Number(initialId))
  }, [initialId])
  useEffect(() => {
    if (!orgs.some((org) => org.id === selectedId)) setSelectedId(orgs[0]?.id)
  }, [orgs.length])
  const org = orgs.find((item) => item.id === selectedId) || orgs[0]
  const canManage = org && (state.admin || org.role === 'admin')
  const isOwner = org && (state.admin || org.owner === state.uid)
  function canRemove(member: Member) {
    if (!canManage || member.id === state.uid || !isActiveRole(member.role)) return false
    if (state.admin || org.owner === state.uid) return true
    return member.role === 'member'
  }
  async function create(event: React.FormEvent) {
    event.preventDefault()
    if (!name.trim()) return
    setBusy(true)
    try {
      const result = await api<{ org: number }>('/api/org', {
        method: 'POST',
        body: { Action: 'create', Name: name.trim() },
      })
      await refresh()
      setSelectedId(result.org)
      setCreateOpen(false)
      setName('')
      notify('组织创建成功，你已成为组织管理员')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  async function apply(event: React.FormEvent) {
    event.preventDefault()
    if (!target.trim()) return
    setBusy(true)
    try {
      const result = await api<{ org: number }>('/api/org', {
        method: 'POST',
        body: { Action: 'apply', Name: target.trim(), Org: /^\d+$/.test(target.trim()) ? Number(target.trim()) : 0 },
      })
      await refresh()
      setSelectedId(result.org)
      setJoinOpen(false)
      setTarget('')
      notify('申请已发送，等待组织管理员通过')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  async function makeInvite() {
    if (!org) return
    setBusy(true)
    try {
      const result = await api<{ invite: string; expires: number }>('/api/org', {
        method: 'POST',
        body: { Action: 'invite', Org: org.id },
      })
      const url = `${window.location.origin}/?invite=${result.invite}`
      setInviteOpen(false)
      setInvite({ url, org: org.name, expires: result.expires })
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  async function rename(event: React.FormEvent) {
    event.preventDefault()
    if (!org || !renameName.trim()) return
    setBusy(true)
    try {
      await api('/api/org', {
        method: 'POST',
        body: { Action: 'rename', Org: org.id, Name: renameName.trim() },
      })
      await refresh()
      setRenameOpen(false)
      notify('组织名已更新')
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  async function action(
    kind: 'approve' | 'reject' | 'cancel_invite' | 'accept_invite' | 'decline_invite' | 'promote' | 'demote' | 'remove' | 'delete',
    user: { id?: number } = {},
  ) {
    if (kind === 'delete' && (!isOwner || deleteTarget?.id !== org.id)) return
    setBusy(true)
    try {
      await api('/api/org', { method: 'POST', body: { Action: kind, Org: org.id, User: user.id || 0 } })
      if (kind === 'delete') {
        setDeleteTarget(null)
        setInvite(null)
      }
      await refresh()
      notify(
        {
          approve: '已通过加入申请',
          reject: '已婉拒这次申请',
          cancel_invite: '邀请已撤回',
          accept_invite: '已接受邀请，欢迎加入组织',
          decline_invite: '已婉拒组织邀请',
          promote: '已设为组织管理员',
          demote: '已调整为普通成员',
          remove: '已移除组织成员',
          delete: '已删除组织',
        }[kind],
      )
      if (kind === 'demote' || kind === 'reject' || kind === 'cancel_invite') setInvite(null)
      if (kind === 'remove') setRemoveTarget(null)
    } catch (error) {
      notify(errorMessage(error), 'error')
    } finally {
      setBusy(false)
    }
  }
  async function copy() {
    if (!invite) return
    try {
      await navigator.clipboard.writeText(invite.url)
      notify('邀请链接已复制')
    } catch {
      notify('请手动长按或选中链接复制', 'error')
    }
  }
  const pending = org?.members.filter((member) => member.role === 'pending') || []
  const invited = org?.members.filter((member) => member.role === 'invited') || []
  const active = org?.members.filter((member) => isActiveRole(member.role)) || []
  const publicPlaces = state.public_places || []
  return (
    <div className="page-wrap org-page">
      <header className="page-title-row">
        <div>
          <h1>组织与伙伴</h1>
          <p>和熟悉的人，在同一个圈子里商量下一场见面。</p>
        </div>
        <div className="title-actions">
          <Button variant="soft" icon={UserPlus} onClick={() => setJoinOpen(true)}>
            加入组织
          </Button>
          <Button icon={Plus} onClick={() => setCreateOpen(true)}>
            创建组织
          </Button>
        </div>
      </header>
      {orgs.length === 0 ? (
        <EmptyState
          icon={Users}
          title="还没有你的圈子"
          text="创建一个组织，把朋友们邀请进来；或者输入组织管理员分享的组织名称／编号，申请加入他们。"
        >
          <div className="empty-actions">
            <Button icon={Plus} onClick={() => setCreateOpen(true)}>
              创建第一个组织
            </Button>
            <Button variant="soft" onClick={() => setJoinOpen(true)}>
              申请加入组织
            </Button>
          </div>
        </EmptyState>
      ) : (
        <div className="org-layout">
          <aside className="org-list">
            <div className="org-list-label">
              我的组织 <span>{orgs.length}</span>
            </div>
            {orgs.map((item) => (
              <button
                key={item.id}
                className={`org-list-item ${item.id === org?.id ? 'active' : ''}`}
                onClick={() => setSelectedId(item.id)}
              >
                <span className="org-monogram">{item.name.slice(0, 1)}</span>
                <span>
                  <b>{item.name}</b>
                  <small>
                    {item.role === 'pending'
                      ? '等待管理员审核'
                      : item.role === 'invited'
                        ? '邀请待你确认'
                        : `${item.members.filter((member) => isActiveRole(member.role)).length} 位成员`}
                  </small>
                </span>
                {item.role === 'pending' || item.role === 'invited' ? (
                  <Clock3 size={15} />
                ) : (
                  <ChevronRight size={16} />
                )}
              </button>
            ))}
            <div className="org-list-tip">
              <ShieldCheck size={17} />
              <p>组织管理员可以邀请、审核并移除成员。平台管理员可管理所有组织。</p>
            </div>
          </aside>
          {org &&
            (org.role === 'pending' ? (
              <section className="org-detail pending-panel">
                <div className="pending-icon">
                  <Clock3 size={30} />
                </div>
                <h2>{org.name}</h2>
                <p>你的加入申请已送到组织管理员那里。通过后，就能看到组织成员并参加活动。</p>
                <Button
                  variant="ghost"
                  onClick={() => setSelectedId(orgs.find((item) => isActiveRole(item.role))?.id)}
                  disabled={!orgs.some((item) => isActiveRole(item.role))}
                >
                  查看其他组织
                </Button>
              </section>
            ) : org.role === 'invited' ? (
              <section className="org-detail pending-panel invite-panel">
                <div className="pending-icon invite">
                  <UserPlus size={30} />
                </div>
                <h2>{org.name}</h2>
                <p>组织管理员邀请你加入「{org.name}」。你的隐私设置要求手动确认，接受后才会成为正式成员并查看组织内容。</p>
                <div className="invite-decision-actions">
                  <Button icon={Check} loading={busy} onClick={() => action('accept_invite')}>
                    接受邀请
                  </Button>
                  <Button variant="ghost" loading={busy} onClick={() => action('decline_invite')}>
                    婉拒
                  </Button>
                </div>
              </section>
            ) : (
              <section className="org-detail">
                <div className="org-cover">
                  <div>
                    <h2>{org.name}</h2>
                    <div className="org-cover-meta">
                      <AvatarStack users={active} max={5} />
                      <span>{active.length} 位伙伴正在这里</span>
                    </div>
                  </div>
                  {canManage && (
                    <div className="org-cover-actions">
                      <Button
                        variant="light"
                        icon={Pencil}
                        onClick={() => {
                          setRenameName(org.name)
                          setRenameOpen(true)
                        }}
                      >
                        修改组织名
                      </Button>
                      <Button variant="light" icon={UserPlus} onClick={() => setInviteOpen(true)}>
                        邀请新成员
                      </Button>
                    </div>
                  )}
                </div>
                <div className="org-content">
                  {canManage && (
                    <div className="pending-box">
                      <div className="pending-head">
                        <div>
                          <h3>
                            加入申请 <i>{pending.length}</i>
                          </h3>
                        </div>
                        <small>通过后即可查看已向组织公开的默认位置、参加组织活动</small>
                      </div>
                      {pending.length ? (
                        <div className="request-list">
                          {pending.map((member) => (
                            <div className="request-row" key={member.id}>
                              <Avatar name={member.name} id={member.id} avatar={member.avatar} />
                              <div>
                                <b>{member.name}</b>
                                <small>@{member.username} · 希望加入「{org.name}」</small>
                              </div>
                              <div className="request-actions">
                                <Button size="sm" icon={Check} onClick={() => action('approve', member)}>
                                  通过
                                </Button>
                                <Button size="sm" variant="ghost" onClick={() => action('reject', member)}>
                                  婉拒
                                </Button>
                              </div>
                            </div>
                          ))}
                        </div>
                      ) : (
                        <p className="no-request">暂时没有新的加入申请。</p>
                      )}
                    </div>
                  )}
                  {canManage && invited.length > 0 && (
                    <div className="pending-box outgoing-invites">
                      <div className="pending-head">
                        <div>
                          <h3>
                            已发出邀请 <i>{invited.length}</i>
                          </h3>
                        </div>
                        <small>开启「需要手动通过」的用户接受后才会加入</small>
                      </div>
                      <div className="request-list">
                        {invited.map((member) => (
                          <div className="request-row" key={member.id}>
                            <Avatar name={member.name} id={member.id} avatar={member.avatar} />
                            <div>
                              <b>{member.name}</b>
                              <small>@{member.username} · 等待对方确认</small>
                            </div>
                            <div className="request-actions">
                              <Button
                                size="sm"
                                variant="ghost"
                                loading={busy}
                                onClick={() => action('cancel_invite', member)}
                              >
                                撤回邀请
                              </Button>
                            </div>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                  <div className="members-head">
                    <div>
                      <h3>组织成员</h3>
                    </div>
                    <span className="privacy-note">
                      <ShieldCheck size={14} /> 默认位置按成员隐私范围显示
                    </span>
                  </div>
                  <div className="member-grid">
                    {active.map((member) => (
                      <article className="member-card" key={member.id}>
                        <div className="member-top">
                          <Avatar name={member.name} id={member.id} avatar={member.avatar} size="avatar-lg" />
                          <div>
                            <b>
                              {member.name}
                              {member.id === state.uid && <em>我</em>}
                            </b>
                            <span className={member.role === 'admin' ? 'role-badge admin' : 'role-badge'}>
                              {member.role === 'admin' ? (member.id === org.owner ? '创建者' : '组织管理员') : '成员'}
                            </span>
                          </div>
                        </div>
                        <div className="member-place">
                          {member.place ? (
                            <>
                              <span>
                                <MapPinIcon />
                              </span>
                              <div>
                                <small>默认出发地 · {visibilityLabel(member.place_visibility)}</small>
                                <b>{member.place.Label || member.place.Name}</b>
                              </div>
                            </>
                          ) : (
                            <span className={`no-place ${member.has_place ? 'private' : ''}`}>
                              {member.has_place && member.place_visibility === 'activity'
                                ? '默认位置仅活动内可见'
                                : '尚未设置默认位置'}
                            </span>
                          )}
                        </div>
                        {(isOwner && member.id !== org.owner) || canRemove(member) ? (
                          <div className="member-actions">
                            {isOwner && member.id !== org.owner && (
                              <button
                                className="member-manage"
                                onClick={() => action(member.role === 'admin' ? 'demote' : 'promote', member)}
                              >
                                {member.role === 'admin' ? '取消组织管理员' : '设为组织管理员'}
                              </button>
                            )}
                            {canRemove(member) && (
                              <button
                                className="member-manage danger"
                                onClick={() => setRemoveTarget(member)}
                              >
                                移除成员
                              </button>
                            )}
                          </div>
                        ) : null}
                      </article>
                    ))}
                  </div>
                  {isOwner && (
                    <button className="text-btn danger delete-action" disabled={busy} onClick={() => setDeleteTarget(org)}>
                      <Trash2 size={15} /> 删除组织
                    </button>
                  )}
                  {!canManage && (
                    <div className="org-permission-note">
                      <ShieldCheck size={18} />
                      <div>
                        <b>你是普通成员</b>
                        <p>组织管理员负责邀请与审核新成员。你可以查看成员向组织公开的默认位置，并参加组织活动。</p>
                      </div>
                    </div>
                  )}
                </div>
              </section>
            ))}
        </div>
      )}
      {publicPlaces.length > 0 && (
        <section className="public-places-panel">
          <div className="section-heading">
            <div>
              <h2>公开出发地</h2>
            </div>
            <span className="section-note">{publicPlaces.length} 位用户选择公开默认位置</span>
          </div>
          <div className="public-place-grid">
            {publicPlaces.map((item) => (
              <article className="public-place-card" key={item.id}>
                <Avatar name={item.name} id={item.id} avatar={item.avatar} />
                <div>
                  <b>
                    {item.name}
                    {item.id === state.uid && <em>我</em>}
                  </b>
                  <span>
                    <MapPinIcon />
                    {item.place.Label || item.place.Name}
                  </span>
                  <small>{item.place.Address || item.place.Name}</small>
                </div>
                <i>{transportLabel(item.place.Mode)}</i>
              </article>
            ))}
          </div>
        </section>
      )}
      {org && canManage && (
        <InviteMemberModal
          open={inviteOpen}
          onClose={() => setInviteOpen(false)}
          org={org}
          notify={notify}
          onChanged={refresh}
          onLink={makeInvite}
          linkBusy={busy}
        />
      )}
      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title="创建你的组织">
        <form className="form-stack" onSubmit={create}>
          <div className="modal-illustration">
            <span>
              <Users size={27} />
            </span>
            <p>一个组织，就是一群会经常见面的人。创建后你可以邀请伙伴、审核加入申请。</p>
          </div>
          <Field label="组织名称">
            <input
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={40}
              placeholder="例如：周末去哪儿、产品设计部"
              autoFocus
            />
          </Field>
          <div className="modal-actions">
            <Button variant="ghost" onClick={() => setCreateOpen(false)}>
              取消
            </Button>
            <Button type="submit" loading={busy} icon={Plus}>
              创建组织
            </Button>
          </div>
        </form>
      </Modal>
      <Modal open={joinOpen} onClose={() => setJoinOpen(false)} title="加入一个组织">
        <form className="form-stack" onSubmit={apply}>
          <div className="modal-illustration">
            <span>
              <UserPlus size={27} />
            </span>
            <p>输入组织管理员告诉你的组织名称或数字编号，我们会把申请交给管理员审核。</p>
          </div>
          <Field label="组织名称或编号">
            <input
              value={target}
              onChange={(event) => setTarget(event.target.value)}
              placeholder="例如：周末去哪儿 或 12"
              autoFocus
            />
          </Field>
          <div className="modal-actions">
            <Button variant="ghost" onClick={() => setJoinOpen(false)}>
              取消
            </Button>
            <Button type="submit" loading={busy}>
              发送加入申请
            </Button>
          </div>
        </form>
      </Modal>
      <Modal open={renameOpen} onClose={() => !busy && setRenameOpen(false)} title="修改组织名">
        <form className="form-stack" onSubmit={rename}>
          <div className="modal-illustration">
            <span>
              <Pencil size={25} />
            </span>
            <p>组织管理员可以修改组织名。新名称最多 40 个字，且不能与其他组织重名。</p>
          </div>
          <Field label="组织名称">
            <input
              value={renameName}
              onChange={(event) => setRenameName(event.target.value)}
              maxLength={40}
              placeholder="输入新的组织名"
              autoFocus
            />
          </Field>
          <div className="modal-actions">
            <Button variant="ghost" onClick={() => setRenameOpen(false)} disabled={busy}>
              取消
            </Button>
            <Button type="submit" loading={busy} disabled={!renameName.trim()} icon={Check}>
              保存新名称
            </Button>
          </div>
        </form>
      </Modal>
      <Confirm
        open={!!deleteTarget && deleteTarget.id === org?.id && !!isOwner}
        title="删除组织？"
        text={`删除「${deleteTarget?.name || ''}」后，成员关系、加入申请和邀请将永久清除。已有活动及其公开状态会保留，无法再通过该组织添加参与人。`}
        confirmText="删除组织"
        danger
        busy={busy}
        onConfirm={() => action('delete')}
        onClose={() => !busy && setDeleteTarget(null)}
      />
      <Confirm
        open={!!removeTarget}
        title="移除组织成员"
        text={`移除后，「${removeTarget?.name || ''}」将不再是「${org?.name || ''}」的成员，无法加入该组织的新活动，已有活动参与记录不受影响；之后可以重新申请或被邀请加入。`}
        confirmText="移除成员"
        danger
        busy={busy}
        onConfirm={() => removeTarget && action('remove', removeTarget)}
        onClose={() => !busy && setRemoveTarget(null)}
      />
      <Modal open={!!invite} onClose={() => setInvite(null)} title="邀请链接已生成">
        <div className="invite-modal">
          <div className="invite-art">
            <Link2 size={26} />
            <div>
              <b>{invite?.org}</b>
              <small>群友正在等你加入</small>
            </div>
          </div>
          <p>把这条链接发给朋友。新朋友注册后会自动加入组织；已有账号的朋友登录后也会直接加入。</p>
          <div className="invite-link-box">
            <input readOnly value={invite?.url || ''} onFocus={(event) => event.target.select()} />
            <Button icon={Copy} onClick={copy}>
              复制
            </Button>
          </div>
          <div className="invite-tips">
            <Clock3 size={14} /> 链接 7 天内有效 · 重新生成会让旧链接失效
          </div>
          <div className="modal-actions">
            <Button variant="ghost" onClick={() => setInvite(null)}>
              关闭
            </Button>
            <Button variant="soft" icon={Link2} onClick={makeInvite}>
              重新生成
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  )
}

function MapPinIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
      <path d="M20 10c0 6-8 12-8 12S4 16 4 10a8 8 0 1 1 16 0Z" />
      <circle cx="12" cy="10" r="3" />
    </svg>
  )
}
