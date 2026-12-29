export const REPO_URL = 'https://github.com/muzimu/MeetZestMe'

export default function About() {
  return (
    <div className="page-wrap about-page">
      <header className="page-title-row">
        <div>
          <h1>关于</h1>
          <p>碰个面MeetZestMe 是一个开源项目，欢迎查看源码、反馈问题与参与贡献。</p>
        </div>
      </header>
      <section className="settings-card about-card">
        <div className="settings-head">
          <div>
            <span className="eyebrow">开源项目</span>
            <h2>MeetZestMe</h2>
            <p>大家一起选，见面不绕路。项目源码托管在 GitHub。有任何使用问题或建议，欢迎提交 Issue 或 Pull Request。</p>
          </div>
        </div>
        <a className="about-link" href={REPO_URL} target="_blank" rel="noreferrer">
          {REPO_URL.replace(/^https:\/\//, '')}
        </a>
      </section>
    </div>
  )
}
