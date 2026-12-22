import type { User, AISettings, AppState, Navigate, CreateEvent } from './types.ts'
import React from 'react'
import {
  ArrowRight,
  ArrowUpRight,
  Bike,
  Building2,
  CalendarDays,
  ChevronRight,
  Clapperboard,
  Clock3,
  Coffee,
  Compass,
  Dumbbell,
  MapPin,
  MicVocal,
  Plus,
  Route,
  Sparkles,
  Soup,
  TrainFront,
  Users,
  Utensils,
  UtensilsCrossed,
  Waves,
} from 'lucide-react'
import { EventVisibilityBadge, formatDate } from './Events.tsx'
import { PublicEventsSection } from './Public.tsx'
import { Avatar, AvatarStack, Button, EmptyState, isActiveRole } from './ui.tsx'

const presets = [
  { keyword: 'KTV', title: 'KTV', subtitle: '麦霸集合', className: 'preset-coral', icon: MicVocal },
  { keyword: '羽毛球', title: '羽毛球', subtitle: '挥拍出汗', className: 'preset-green', icon: Dumbbell },
  { keyword: '汤泉', title: '汤泉', subtitle: '放空一下', className: 'preset-blue', icon: Waves },
  { keyword: '自助餐', title: '自助餐', subtitle: '大快朵颐', className: 'preset-yellow', icon: Utensils },
  { keyword: '江西菜', title: '江西菜', subtitle: '无辣不欢', className: 'preset-red', icon: UtensilsCrossed },
  { keyword: '电影院', title: '电影院', subtitle: '看场好片', className: 'preset-purple', icon: Clapperboard },
]

function HeroMap() {
  return (
    <div className="hero-map" aria-hidden="true">
      <svg viewBox="0 0 540 350" fill="none">
        <path
          d="M-20 300C90 230 118 315 209 251S330 176 404 216s110-16 163-76"
          stroke="#98bba5"
          strokeOpacity=".2"
          strokeWidth="22"
        />
        <path
          d="M87 380c-8-94 68-131 106-206S178 54 236-21"
          stroke="#fff"
          strokeOpacity=".09"
          strokeWidth="3"
          strokeDasharray="3 9"
        />
        <path d="M430-30c-24 92-3 127-48 209s-96 99-95 198" stroke="#eac26f" strokeOpacity=".2" strokeWidth="3" />
        <g stroke="#fff" strokeOpacity=".25" strokeWidth="1.5">
          <path d="M19 96h102v54H19zM338 300h85v40h-85zM455 25h68v65h-68z" />
          <path d="M50 204h80v49H50z" />
        </g>
        <g fill="#fff" opacity=".14">
          <circle cx="400" cy="100" r="4" />
          <circle cx="104" cy="100" r="3" />
          <circle cx="306" cy="283" r="5" />
          <circle cx="180" cy="82" r="3" />
        </g>
        <path
          className="route-line route-one"
          d="M70 248C140 243 169 151 280 178"
          stroke="#fdb38f"
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeDasharray="3 9"
        />
        <path
          className="route-line route-two"
          d="M438 272C406 223 373 222 280 178"
          stroke="#edda92"
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeDasharray="3 9"
        />
        <path
          className="route-line route-three"
          d="M436 73C380 78 372 134 280 178"
          stroke="#a1d6c4"
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeDasharray="3 9"
        />
        <circle cx="70" cy="248" r="8" fill="#fdb38f" />
        <circle cx="70" cy="248" r="15" stroke="#fdb38f" opacity=".28" />
        <circle cx="438" cy="272" r="8" fill="#edda92" />
        <circle cx="438" cy="272" r="15" stroke="#edda92" opacity=".28" />
        <circle cx="436" cy="73" r="8" fill="#a1d6c4" />
        <circle cx="436" cy="73" r="15" stroke="#a1d6c4" opacity=".28" />
        <circle cx="280" cy="178" r="44" fill="#fff" opacity=".07" />
        <circle cx="280" cy="178" r="30" stroke="#fff" strokeOpacity=".16" />
      </svg>
      <div className="hero-avatar ha-one">
        <img src="/avatars/friend0.svg" alt="" />
        <span>小满</span>
      </div>
      <div className="hero-avatar ha-two">
        <img src="/avatars/friend1.svg" alt="" />
        <span>阿哲</span>
      </div>
      <div className="hero-avatar ha-three">
        <img src="/avatars/friend2.svg" alt="" />
        <span>七七</span>
      </div>
      <div className="hero-pin">
        <span>
          <MapPin size={27} fill="#f77350" strokeWidth="2.2" />
        </span>
        <div>
          <b>碰个面</b>
          <small>大家的中间点</small>
        </div>
      </div>
      <div className="hero-travel ht-one">
        <TrainFront size={13} /> 23 分钟
      </div>
      <div className="hero-travel ht-two">
        <Bike size={13} /> 18 分钟
      </div>
      <div className="hero-travel ht-three">
        <TrainFront size={13} /> 20 分钟
      </div>
    </div>
  )
}

function QuotaCard({ user, ai }: { user?: User; ai: AISettings }) {
  const used = Object.values(user?.usage || {}).reduce((sum, value) => sum + value, 0)
  const remaining = Math.max(0, (user?.quota ?? 3) - used)
  const ratio = user?.quota ? Math.min(1, used / user.quota) : 1
  const circumference = 2 * Math.PI * 42
  return (
    <section className="side-card quota-card">
      <div className="side-card-head">
        <div>
          <h3>今日 AI 灵感</h3>
        </div>
        <Sparkles size={18} />
      </div>
      <div className="quota-main">
        <div className="quota-ring">
          <svg viewBox="0 0 100 100">
            <circle cx="50" cy="50" r="42" fill="none" stroke="#eee9de" strokeWidth="8" />
            <circle
              cx="50"
              cy="50"
              r="42"
              fill="none"
              stroke="#ef704c"
              strokeWidth="8"
              strokeLinecap="round"
              strokeDasharray={circumference}
              strokeDashoffset={circumference * (1 - ratio)}
              transform="rotate(-90 50 50)"
            />
          </svg>
          <div>
            <b>{remaining}</b>
            <small>剩余次数</small>
          </div>
        </div>
        <div className="quota-copy">
          <p>
            每天都有新的 <b>{user?.quota ?? 3}</b> 次免费机会
          </p>
          <span>北京时间零点重置，各模型分别累计并共享每日总额度。</span>
          <div className="quota-models">
            {ai?.Models?.slice(0, 3).map((model) => (
              <i key={model}>{model.replace(/^deepseek\//, '')}</i>
            ))}
          </div>
        </div>
      </div>
      <button
        className="text-link"
        onClick={() => {
          window.location.hash = '#/profile'
        }}
      >
        管理模型与本地 API <ArrowRight size={14} />
      </button>
    </section>
  )
}

export default function Home({
  state,
  navigate,
  onCreate,
}: {
  state: AppState
  navigate: Navigate
  onCreate: CreateEvent
}) {
  const me = state.users.find((user) => user.id === state.uid)
  const hour = new Date().getHours()
  const greeting = hour < 6 ? '夜深了' : hour < 11 ? '上午好' : hour < 14 ? '中午好' : hour < 18 ? '下午好' : '晚上好'
  const upcoming = [...state.events]
    .filter((event) => !event.starts || new Date(event.starts).getTime() > Date.now() - 7200000)
    .sort((a, b) => String(a.starts).localeCompare(String(b.starts)))
  const next = upcoming[0]
  const recent = [...state.events].sort((a, b) => b.id - a.id).slice(0, 3)
  const publicEvents = state.public_events || []
  const dateLine = new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', weekday: 'long' }).format(
    new Date(),
  )
  return (
    <div className="home-page page-wrap">
      <header className="home-greeting">
        <div>
          <span className="eyebrow">{dateLine}</span>
          <h1>
            {greeting}，{me?.name ?? '朋友'}
            <span className="hello-dot">。</span>
          </h1>
          <p>
            {next
              ? `下一场「${next.title}」正在等大家，选个恰好的见面地点吧。`
              : '今天也有想见的人吗？选个恰好的地方，把“改天”变成“就今天”。'}
          </p>
        </div>
        <Button icon={Plus} onClick={() => onCreate()} className="home-new-btn">
          发起新聚会
        </Button>
      </header>
      <div className="home-layout">
        <div className="home-primary">
          <section className="hero-card">
            <div className="hero-copy">
              <span className="hero-kicker">
                <i /> 为每一次相聚，找到恰好的距离
              </span>
              <h2>
                这一次，
                <br />
                <em>我们哪里见？</em>
              </h2>
              <p>
                每个人从自己的位置出发。
                <br />
                AI 算好所有人的时间，找一个大家都方便的地方。
              </p>
              <div className="hero-actions">
                <Button size="lg" icon={Sparkles} onClick={() => onCreate()}>
                  让大家帮我选
                </Button>
                {next ? (
                  <button className="hero-link" onClick={() => navigate('activity', next.id)}>
                    继续上次的聚会 <ArrowUpRight size={16} />
                  </button>
                ) : (
                  <button className="hero-link" onClick={() => navigate('events')}>
                    看看我们的聚会 <ArrowUpRight size={16} />
                  </button>
                )}
              </div>
              <div className="hero-proof">
                <AvatarStack
                  users={[
                    { id: 1, name: '满' },
                    { id: 2, name: '哲' },
                    { id: 3, name: '七' },
                  ]}
                />
                <span>
                  <b>平均用时 · 时间方差</b>
                  <small>让每一次选择都透明、公平</small>
                </span>
              </div>
            </div>
            <HeroMap />
            <span className="hero-decoration dot-grid" aria-hidden="true" />
          </section>
          <section className="preset-section">
            <div className="section-heading">
              <div>
                <h2>今天想做点什么？</h2>
              </div>
            </div>
            <div className="preset-row">
              {presets.map((item, index) => (
                <button
                  className={`preset-card ${item.className}`}
                  key={item.keyword}
                  onClick={() => onCreate(item.keyword)}
                >
                  <span className="preset-icon">
                    <item.icon size={23} strokeWidth={1.8} />
                  </span>
                  <span>
                    <b>{item.title}</b>
                    <small>{item.subtitle}</small>
                  </span>
                  <span className="preset-arrow">
                    <ArrowRight size={15} />
                  </span>
                </button>
              ))}
            </div>
          </section>
          <PublicEventsSection
            events={publicEvents}
            onOpen={(id) => navigate('public', id)}
            onBrowse={() => navigate('explore')}
          />
          <section className="recent-section">
            <div className="section-heading">
              <div>
                <h2>最近要碰的面</h2>
              </div>
              <button className="text-link" onClick={() => navigate('events')}>
                全部聚会 <ChevronRight size={15} />
              </button>
            </div>
            {recent.length ? (
              <div className="home-event-list">
                {recent.map((event) => {
                  const org = state.orgs.find((item) => item.id === event.org)
                  return (
                    <button key={event.id} className="home-event-row" onClick={() => navigate('activity', event.id)}>
                      <span className="event-mini-icon">
                        <CalendarDays size={20} />
                      </span>
                      <span className="event-mini-main">
                        <small>
                          {org?.name || (event.org === 0 ? '好友活动' : '组织活动')} · {formatDate(event.starts)}
                        </small>
                        <span className="home-event-title-line">
                          <b>{event.title}</b>
                          <EventVisibilityBadge visibility={event.visibility} />
                        </span>
                      </span>
                      <AvatarStack users={event.participants || []} max={3} />
                      <span className="event-count">{event.count} 人</span>
                      <ChevronRight size={17} className="row-chevron" />
                    </button>
                  )
                })}
              </div>
            ) : (
              <EmptyState
                icon={CalendarDays}
                title="还没有安排聚会"
                text="今晚想见谁？现在就发起一场，把大家的时间凑到一起。"
              >
                <Button variant="soft" icon={Plus} onClick={() => onCreate()}>
                  发起第一场
                </Button>
              </EmptyState>
            )}
          </section>
        </div>
        <aside className="home-side">
          <QuotaCard user={me} ai={state.ai} />
          <section className="side-card next-card">
            <div className="side-card-head">
              <div>
                <h3>下一场见面</h3>
              </div>
              <CalendarDays size={18} />
            </div>
            {next ? (
              <button className="next-event" onClick={() => navigate('activity', next.id)}>
                <div className="next-date">
                  <b>{next.starts ? new Date(next.starts).getDate() : '…'}</b>
                  <span>{next.starts ? `${new Date(next.starts).getMonth() + 1} 月` : '待定'}</span>
                </div>
                <div>
                  <b>{next.title}</b>
                  <span>
                    <Clock3 size={13} />
                    {formatDate(next.starts)}
                  </span>
                  <span>
                    <Users size={13} />
                    {next.count} 位朋友
                  </span>
                </div>
                <ArrowUpRight size={17} />
              </button>
            ) : (
              <div className="next-empty">
                <Compass size={25} />
                <p>日历还空着，留一点时间给想见的人。</p>
              </div>
            )}
          </section>
          <section className="side-card circle-card">
            <div className="side-card-head">
              <div>
                <h3>我的圈子</h3>
              </div>
              <Building2 size={18} />
            </div>
            {state.orgs
              .filter((org) => isActiveRole(org.role))
              .slice(0, 3)
              .map((org) => (
                <button className="circle-row" key={org.id} onClick={() => navigate('organizations', org.id)}>
                  <span className="circle-icon">
                    <Users size={17} />
                  </span>
                  <span>
                    <b>{org.name}</b>
                    <small>
                      {org.members.filter((member) => isActiveRole(member.role)).length} 位成员 ·{' '}
                      {org.role === 'admin' ? '组织管理员' : '成员'}
                    </small>
                  </span>
                  <ChevronRight size={15} />
                </button>
              ))}
            {state.orgs.filter((org) => isActiveRole(org.role)).length === 0 && (
              <div className="hint-box">还没有加入组织。创建一个，或向组织管理员要一条邀请链接。</div>
            )}
            <button className="side-add" onClick={() => navigate('organizations')}>
              <Plus size={15} /> 创建或加入组织
            </button>
          </section>
        </aside>
      </div>
    </div>
  )
}
