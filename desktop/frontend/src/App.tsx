import { useEffect, useState } from 'react'
import { app } from './backend'
import { errorText, shortID } from './format'
import { InternetSyncPage } from './pages/InternetSyncPage'
import { ServerUpdatePage } from './pages/ServerUpdatePage'
import { SourceStatePage } from './pages/SourceStatePage'
import type { AgentOverview, Bootstrap, StateCapsule } from './types'

type Tab = 'sources' | 'sync' | 'server'

export default function App() {
  const [tab, setTab] = useState<Tab>('sources')
  const [bootstrap, setBootstrap] = useState<Bootstrap | null>(null)
  const [capsules, setCapsules] = useState<StateCapsule[]>([])
  const [overview, setOverview] = useState<AgentOverview | null>(null)
  const [fatal, setFatal] = useState('')

  useEffect(() => {
    app().Bootstrap().then(value => { setBootstrap(value); setCapsules(value.capsules ?? []) }).catch(e => setFatal(errorText(e)))
  }, [])

  async function reloadCapsules() {
    const value = await app().ListCapsules()
    setCapsules(value ?? [])
  }

  if (fatal) return <main className="fatal-screen"><div className="fatal-card"><h1>隔网镜像</h1><p>这台电脑上的程序没有准备好。</p><pre>{fatal}</pre></div></main>

  return <div className="shell">
    <aside className="sidebar">
      <div className="brand"><div className="brand-mark">AM</div><div><strong>隔网镜像</strong><small>把软件源放到内网</small></div></div>
      <nav>
        <button className={tab === 'sources' ? 'active' : ''} onClick={() => setTab('sources')}><span>01</span><div>连接软件源<small>填写地址和密码</small></div></button>
        <button className={tab === 'sync' ? 'active' : ''} onClick={() => setTab('sync')}><span>02</span><div>从网上下载<small>算好要下的文件，下到硬盘</small></div></button>
        <button className={tab === 'server' ? 'active' : ''} onClick={() => setTab('server')}><span>03</span><div>传回服务器<small>把硬盘里的文件传回去</small></div></button>
      </nav>
      <div className="sidebar-status">
        <div><span className={`dot ${overview?.connected ? 'ok' : ''}`} />{overview?.connected ? '已经连上服务器' : '还没连接服务器'}</div>
        <small>这台电脑的工作文件夹</small><code>{bootstrap?.workspaceRoot ? shortID(bootstrap.workspaceRoot) : '正在准备…'}</code>
        <small>{capsules.length} 份源清单</small>
      </div>
    </aside>
    <main className="content">
      {tab === 'sources' && <SourceStatePage overview={overview} onOverview={setOverview} onCapsuleChanged={reloadCapsules} />}
      {tab === 'sync' && <InternetSyncPage capsules={capsules} onCapsules={setCapsules} />}
      {tab === 'server' && <ServerUpdatePage overview={overview} />}
    </main>
  </div>
}
