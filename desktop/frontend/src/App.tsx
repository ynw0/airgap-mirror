import { useEffect, useState } from 'react'
import { app } from './backend'
import { errorText, formatBytes, shortID } from './format'
import { InternetSyncPage } from './pages/InternetSyncPage'
import { ServerUpdatePage } from './pages/ServerUpdatePage'
import { SourceStatePage } from './pages/SourceStatePage'
import type { AgentOverview, Bootstrap, StateCapsule } from './types'
import { loadWatched, saveWatched } from './inventoryWatch'

type Tab = 'sources' | 'sync' | 'server'

function InventoryNotice({ connected }: { connected: boolean }) {
  const [note, setNote] = useState('')
  const [kind, setKind] = useState<'run' | 'done' | 'error'>('run')
  useEffect(() => {
    if (!connected) return
    let stopped = false
    async function tick() {
      const jobs = loadWatched()
      const pending = jobs.filter(job => job.status !== 'COMPLETED' && job.status !== 'FAILED' && job.status !== 'CANCELLED')
      if (!pending.length) return
      const running: string[] = []
      let finished = ''
      let failed = false
      for (const job of pending) {
        try {
          const fresh = await app().GetMaintenance(job.id)
          job.status = fresh.status
          const progress = `已经统计 ${fresh.scannedObjects} 个文件，${formatBytes(fresh.scannedBytes)}`
          if (fresh.status === 'RUNNING' || fresh.status === 'QUEUED') running.push(`${job.name}：${fresh.status === 'QUEUED' ? '排队中' : progress}`)
          else {
            failed = failed || fresh.status === 'FAILED'
            finished = fresh.status === 'COMPLETED'
              ? `${job.name} 统计完成，一共 ${fresh.scannedObjects} 个文件`
              : `${job.name} 统计${fresh.status === 'FAILED' ? '失败' : '已取消'}${fresh.errorText ? '：' + fresh.errorText : ''}`
          }
        } catch { /* 任务查询失败时下一轮再试 */ }
      }
      saveWatched(jobs)
      if (stopped) return
      if (running.length) {
        setKind('run')
        setNote(running.join('。'))
        return
      }
      if (finished) {
        setKind(failed ? 'error' : 'done')
        setNote(finished)
        if (typeof Notification !== 'undefined' && Notification.permission === 'granted') new Notification('统计文件', { body: finished })
      }
    }
    void tick()
    const timer = window.setInterval(() => { void tick() }, 2000)
    return () => { stopped = true; window.clearInterval(timer) }
  }, [connected])
  if (!note) return null
  return <div className={`inventory-live ${kind}`}><strong>{kind === 'done' ? '统计完成' : kind === 'error' ? '统计失败' : '正在统计'}</strong><span>{note}</span></div>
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

  if (fatal) return <main className="fatal-screen"><div className="fatal-card"><h1>隔网镜像</h1><p>这台电脑上的程序没有准备好。</p><pre>{fatal}</pre></div></main>

  return <div className="shell">
    <aside className="sidebar">
      <div className="brand"><div className="brand-mark">AM</div><div><strong>隔网镜像</strong><small>把软件源放到内网</small></div></div>
      <nav>
        <button className={tab === 'sources' ? 'active' : ''} onClick={() => setTab('sources')}><span>01</span><div>服务器上的软件源<small>连接服务器，查看已有软件</small></div></button>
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
      <InventoryNotice connected={!!overview?.connected} />
      {tab === 'sources' && <SourceStatePage overview={overview} onOverview={setOverview} onCapsuleChanged={reloadCapsules} />}
      {tab === 'sync' && <InternetSyncPage capsules={capsules} onCapsules={setCapsules} />}
      {tab === 'server' && <ServerUpdatePage overview={overview} />}
    </main>
  </div>
}
