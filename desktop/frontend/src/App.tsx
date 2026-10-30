import { useEffect, useState } from 'react'
import { app } from './backend'
import { errorText, shortID } from './format'
import { InternetSyncPage } from './pages/InternetSyncPage'
import { ServerUpdatePage } from './pages/ServerUpdatePage'
import { SourceStatePage } from './pages/SourceStatePage'
import type { AgentOverview, Bootstrap, StateCapsule } from './types'
import { loadWatched, saveWatched } from './inventoryWatch'

type Tab = 'sources' | 'sync' | 'server'

function InventoryNotice({ connected }: { connected: boolean }) {
  const [note, setNote] = useState('')
  useEffect(() => {
    if (!connected) return
    let stopped = false
    async function tick() {
      const jobs = loadWatched()
      const pending = jobs.filter(job => job.status !== 'COMPLETED' && job.status !== 'FAILED' && job.status !== 'CANCELLED')
      if (!pending.length) return
      for (const job of pending) {
        try {
          const fresh = await app().GetMaintenance(job.id)
          job.status = fresh.status
          if (fresh.status !== 'COMPLETED' && fresh.status !== 'FAILED' && fresh.status !== 'CANCELLED') continue
          const text = fresh.status === 'COMPLETED'
            ? `${job.name} 清点完成，${fresh.scannedObjects} 个文件`
            : `${job.name} 清点${fresh.status === 'FAILED' ? '失败' : '已取消'}${fresh.errorText ? '：' + fresh.errorText : ''}`
          if (!stopped) setNote(text)
          if (typeof Notification !== 'undefined' && Notification.permission === 'granted') new Notification('清点', { body: text })
        } catch { /* 任务查询失败时下一轮再试 */ }
      }
      saveWatched(jobs)
    }
    void tick()
    const timer = window.setInterval(() => { void tick() }, 4000)
    return () => { stopped = true; window.clearInterval(timer) }
  }, [connected])
  if (!note) return null
  return <div className="notice">{note}</div>
}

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

  if (fatal) return <main className="fatal-screen"><div className="fatal-card"><h1>隔网镜像</h1><p>桌面工作区初始化失败。</p><pre>{fatal}</pre></div></main>

  return <div className="shell">
    <aside className="sidebar">
      <div className="brand"><div className="brand-mark">AM</div><div><strong>隔网镜像</strong><small>离线软件源同步</small></div></div>
      <nav>
        <button className={tab === 'sources' ? 'active' : ''} onClick={() => setTab('sources')}><span>01</span><div>源状态<small>内网连接 / 状态胶囊</small></div></button>
        <button className={tab === 'sync' ? 'active' : ''} onClick={() => setTab('sync')}><span>02</span><div>互联网同步<small>分析 / 下载</small></div></button>
        <button className={tab === 'server' ? 'active' : ''} onClick={() => setTab('server')}><span>03</span><div>服务器更新<small>上传 / 发布</small></div></button>
      </nav>
      <div className="sidebar-status">
        <div><span className={`dot ${overview?.connected ? 'ok' : ''}`} />{overview?.connected ? '内网代理已连接' : '内网代理未连接'}</div>
        <small>工作目录</small><code>{bootstrap?.workspaceRoot ? shortID(bootstrap.workspaceRoot) : '初始化中…'}</code>
        <small>{capsules.length} 个状态胶囊</small>
      </div>
    </aside>
    <main className="content">
      <InventoryNotice connected={!!overview?.connected} />
      {tab === 'sources' && <SourceStatePage overview={overview} onOverview={setOverview} onCapsuleChanged={reloadCapsules} />}
      {tab === 'sync' && <InternetSyncPage capsules={capsules} onCapsules={setCapsules} />}
      {tab === 'server' && <ServerUpdatePage overview={overview} />}
    </main>
  </div>
}
