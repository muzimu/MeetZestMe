import React, { useEffect, useState } from 'react'
import { ArrowRight, Eye, EyeOff, Gift, KeyRound, LoaderCircle, Mail, ShieldCheck, Sparkles } from 'lucide-react'
import { api, session } from './api.js'
import { Button, Field, Logo } from './ui.jsx'

export function AuthVisual() {
  return (
    <div className="auth-map" aria-hidden="true">
      <svg viewBox="0 0 620 560" fill="none" preserveAspectRatio="xMidYMid slice">
        <path
          d="M-30 100c120-24 160 40 255 15S360 14 470 62s120 120 190 96"
          stroke="#8eb6a0"
          strokeOpacity=".25"
          strokeWidth="22"
        />
        <path
          d="M-20 440c108-65 150-32 228-90s124-58 180-130 116-106 254-132"
          stroke="#f3c66c"
          strokeOpacity=".19"
          strokeWidth="30"
        />
        <path
          d="M60 590c30-120 38-200 118-275S266 91 258-20"
          stroke="#fff"
          strokeOpacity=".09"
          strokeWidth="3"
          strokeDasharray="4 10"
        />
        <path
          d="M120 500c65-110 176-165 218-162 71 5 102-82 184-104"
          stroke="#fa9a78"
          strokeWidth="4"
          strokeLinecap="round"
          strokeDasharray="10 12"
        />
        <path
          d="M145 506c78-53 125-111 191-148 58-33 109-46 181-108"
          stroke="#fff"
          strokeOpacity=".5"
          strokeWidth="1.5"
          strokeLinecap="round"
        />
        <circle cx="120" cy="500" r="9" fill="#f9b665" />
        <circle cx="120" cy="500" r="18" stroke="#f9b665" opacity=".35" />
        <circle cx="521" cy="247" r="9" fill="#fa9a78" />
        <circle cx="521" cy="247" r="18" stroke="#fa9a78" opacity=".35" />
        <path d="M335 294c-22-32-66-50-66-96a66 66 0 1 1 132 0c0 46-44 64-66 96Z" fill="#f36f4b" />
        <circle cx="335" cy="197" r="28" fill="#fff6df" />
        <path d="M334 180v34M317 197h34" stroke="#224236" strokeWidth="7" strokeLinecap="round" />
        <ellipse cx="335" cy="307" rx="34" ry="8" fill="#102a20" opacity=".28" />
        <g opacity=".8">
          <path
            d="M53 190c0-20 16-36 36-36s36 16 36 36-16 36-36 36-36-16-36-36Z"
            fill="none"
            stroke="#fff"
            opacity=".18"
          />
          <path d="M474 386h54M501 359v54" stroke="#fff" opacity=".16" strokeWidth="3" strokeLinecap="round" />
          <circle cx="102" cy="73" r="4" fill="#fff" opacity=".65" />
          <circle cx="554" cy="155" r="3" fill="#f8c36c" />
          <circle cx="198" cy="283" r="3" fill="#fff" opacity=".6" />
        </g>
      </svg>
      <div className="map-card map-card-one">
        <img src="/avatars/friend0.svg" alt="" />
        <span>
          <b>小满</b>
          <small>刚到集合点</small>
        </span>
        <i>步行 3 分钟</i>
      </div>
      <div className="map-card map-card-two">
        <img src="/avatars/friend1.svg" alt="" />
        <span>
          <b>阿哲</b>
          <small>还有一站</small>
        </span>
        <i>地铁 1 号线</i>
      </div>
      <div className="map-card map-card-three">
        <img src="/avatars/friend2.svg" alt="" />
        <span>
          <b>七七</b>
          <small>准备出发</small>
        </span>
        <i>骑行 12 分钟</i>
      </div>
    </div>
  )
}

export default function Auth({ onAuthenticated }) {
  const invite = new URLSearchParams(window.location.search).get('invite') || ''
  const [mode, setMode] = useState('password')
  const [form, setForm] = useState({ account: '', password: '', code: '', remember: true })
  const [showPassword, setShowPassword] = useState(false)
  const [busy, setBusy] = useState(false)
  const [sending, setSending] = useState(false)
  const [countdown, setCountdown] = useState(0)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!countdown) return
    const timer = setInterval(() => setCountdown((value) => Math.max(0, value - 1)), 1000)
    return () => clearInterval(timer)
  }, [countdown > 0])
  const set = (key) => (event) => {
    setForm((prev) => ({ ...prev, [key]: event.target.value }))
    setError('')
  }
  const changeMode = (next) => {
    setMode(next)
    setError('')
    setForm((prev) => ({ ...prev, password: '', code: '' }))
  }
  const emailLooksValid = /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.account.trim())
  async function sendCode() {
    if (!emailLooksValid) {
      setError('请先填写有效邮箱')
      return
    }
    setSending(true)
    setError('')
    try {
      await api('/api/code', { method: 'POST', body: { Email: form.account.trim() }, auth: false })
      setCountdown(60)
    } catch (err) {
      setError(err.message)
    } finally {
      setSending(false)
    }
  }
  async function submit(event) {
    event.preventDefault()
    setError('')
    if (!form.account.trim()) {
      setError(mode === 'password' ? '请输入邮箱或用户名' : '请输入邮箱')
      return
    }
    if (mode === 'password' && !form.password) {
      setError('请输入密码')
      return
    }
    if (mode !== 'password' && !form.code.trim()) {
      setError('请输入邮箱验证码')
      return
    }
    if (mode === 'register' && form.password && (form.password.length < 8 || form.password.length > 72)) {
      setError('密码需为 8–72 个字符')
      return
    }
    setBusy(true)
    try {
      const result = await api('/api/login', {
        method: 'POST',
        auth: false,
        body: {
          Account: form.account.trim(),
          Password: mode === 'password' || mode === 'register' ? form.password : '',
          Code: mode === 'password' ? '' : form.code.trim(),
          Invite: invite,
          Register: mode === 'register',
        },
      })
      session.token = result.token
      onAuthenticated(result)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <main className="auth-page">
      <section className="auth-form-side">
        <div className="auth-form-inner">
          <Logo />
          {invite && (
            <div className="invite-callout">
              <Gift size={20} />
              <div>
                <b>朋友邀请你加入组织</b>
                <span>登录或注册成功后，会自动成为组织成员。</span>
              </div>
            </div>
          )}
          <div className="auth-heading">
            <span className="eyebrow">
              <Sparkles size={13} /> 见面，从一个好地方开始
            </span>
            <h1>{mode === 'register' ? '认识一下吧，新朋友。' : '欢迎回来，老地方见。'}</h1>
            <p>
              {mode === 'register' ? '验证邮箱，设置密码，下次直接登录。' : '选个大家都方便的地方，把想念变成见面。'}
            </p>
          </div>
          <div className="auth-tabs" role="tablist">
            <button className={mode === 'password' ? 'active' : ''} onClick={() => changeMode('password')}>
              密码登录
            </button>
            <button className={mode === 'code' ? 'active' : ''} onClick={() => changeMode('code')}>
              验证码登录
            </button>
            <button className={mode === 'register' ? 'active' : ''} onClick={() => changeMode('register')}>
              注册账号
            </button>
          </div>
          <form className="auth-form" onSubmit={submit} noValidate>
            <Field label={mode === 'password' ? '邮箱 / 用户名' : '邮箱地址'}>
              <div className="input-with-icon">
                {mode === 'password' ? <KeyRound size={18} /> : <Mail size={18} />}
                <input
                  value={form.account}
                  onChange={set('account')}
                  placeholder={mode === 'password' ? '输入邮箱或管理员分配的用户名' : 'name@example.com'}
                  autoComplete="username"
                  inputMode={mode === 'password' ? 'text' : 'email'}
                  autoFocus
                />
              </div>
            </Field>
            {mode !== 'password' && (
              <Field label="邮箱验证码">
                <div className="code-row">
                  <div className="input-with-icon">
                    <ShieldCheck size={18} />
                    <input
                      value={form.code}
                      onChange={set('code')}
                      placeholder="6 位数字验证码"
                      inputMode="numeric"
                      maxLength={6}
                      autoComplete="one-time-code"
                    />
                  </div>
                  <Button variant="soft" loading={sending} disabled={countdown > 0} onClick={sendCode}>
                    {countdown ? `${countdown}s 后重发` : '发送验证码'}
                  </Button>
                </div>
              </Field>
            )}
            {(mode === 'password' || mode === 'register') && (
              <Field label="密码" hint={mode === 'register' ? '选填，设置后可密码登录' : ''}>
                <div className="input-with-icon">
                  <KeyRound size={18} />
                  <input
                    type={showPassword ? 'text' : 'password'}
                    value={form.password}
                    onChange={set('password')}
                    placeholder={mode === 'register' ? '至少 8 个字符，可不填' : '输入登录密码'}
                    autoComplete={mode === 'register' ? 'new-password' : 'current-password'}
                  />
                  <button
                    type="button"
                    className="eye-btn"
                    onClick={() => setShowPassword((value) => !value)}
                    aria-label={showPassword ? '隐藏密码' : '显示密码'}
                  >
                    {showPassword ? <EyeOff size={17} /> : <Eye size={17} />}
                  </button>
                </div>
              </Field>
            )}
            {error && (
              <div className="form-error" role="alert">
                {error}
              </div>
            )}
            <Button type="submit" size="lg" loading={busy} className="auth-submit">
              {mode === 'register' ? '注册并加入碰个面' : '进入碰个面'} {!busy && <ArrowRight size={18} />}
            </Button>
            {mode === 'register' && <p className="form-note">注册即表示同意我们只将邮箱用于登录验证与账号通知。</p>}
            {mode === 'password' && (
              <p className="form-switch">
                还没有账号？
                <button type="button" onClick={() => changeMode('register')}>
                  用邮箱注册
                </button>
              </p>
            )}
            {mode === 'code' && <p className="form-switch">未注册的邮箱验证后将自动创建账号</p>}
          </form>
          <footer className="auth-foot">
            <span>
              <i /> 高德地图提供地点与路线
            </span>
            <span>© 2026 MeetZestMe</span>
          </footer>
        </div>
      </section>
      <section className="auth-visual-side">
        <div className="auth-visual-top">
          <Logo light />
          <span className="auth-visual-tag">
            <i /> 为每一次相聚，找到恰好的距离
          </span>
        </div>
        <div className="auth-visual-copy">
          <h2>
            不管从哪里出发，
            <br />
            <em>都在好地方见。</em>
          </h2>
          <p>每个人选好出发点，我们综合大家的平均用时与时间方差，让见面更轻松、更公平。</p>
        </div>
        <AuthVisual />
        <div className="auth-quote">
          <span className="quote-mark">“</span>
          <p>最好的聚会，是没有人需要赶很远的路。</p>
          <small>— 碰个面的选址小原则</small>
        </div>
      </section>
    </main>
  )
}
