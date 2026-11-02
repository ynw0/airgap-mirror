import { useEffect, useMemo, useState } from 'react'
import { app } from '../backend'
import { MaintenancePanel } from '../components/MaintenancePanel'
import { SourceEditor } from '../components/SourceEditor'
import { errorText, formatBytes, formatCount, formatDate, formatStatus, shortID } from '../format'
import { groupByRoot } from '../groups'
import type { AgentOverview, Epoch, Source, SourceInput } from '../types'

type Props = {
  overview: AgentOverview | null
  onOverview: (value: AgentOverview | null) => void
  onCapsuleChanged: () => Promise<void>
}

export function SourceStatePage({ overview, onOverview, onCapsuleChanged }: Props) {
  const [baseURL, setBaseURL] = useState('http://mirror.costar.com')
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [destination, setDestination] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [editor, setEditor] = useState<Source | 'create' | null>(null)
  const [epochSourceID, setEpochSourceID] = useState('')
  const [epochs, setEpochs] = useState<Epoch[]>([])
  const selectedIDs = useMemo(() => [...selected], [selected])

  const epochSource = useMemo(() => overview?.sources.find(x => x.source.id === epochSourceID), [overview, epochSourceID])

  useEffect(() => {
    const sources = overview?.sources ?? []
    if (!sources.length) {
      setEpochSourceID('')
      return
    }
    if (!sources.some(x => x.source.id === epochSourceID)) {
      const stuck = sources.find(x => x.state.activeEpochId)
      setEpochSourceID((stuck ?? sources[0]).source.id)
    }
  }, [overview, epochSourceID])

  useEffect(() => {
    if (!overview || !epochSourceID) {
      setEpochs([])
      return
    }
    let disposed = false
    app().ListAgentEpochs(epochSourceID).then(items => {
      if (!disposed) setEpochs(items ?? [])
    }).catch(e => {
      if (!disposed) setMessage(errorText(e))
    })
    return () => { disposed = true }
  }, [overview, epochSourceID])

  async function connect() {
    setBusy(true); setMessage('')
    try {
      const value = await app().ConnectWithPassword(baseURL, username, password)
      onOverview(value)
      setSelected(new Set())
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function refresh() {
    setBusy(true); setMessage('')
    try { onOverview(await app().RefreshAgent()) } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function disconnect() {
    await app().DisconnectAgent(); onOverview(null); setSelected(new Set()); setEditor(null)
  }
  async function saveSource(input: SourceInput) {
    setBusy(true); setMessage('')
    try {
      const value = input.id ? await app().UpdateSource(input) : await app().CreateSource(input)
      onOverview(value)
      setSelected(prev => {
        const alive = new Set(value.sources.map(row => row.source.id))
        return new Set([...prev].filter(id => alive.has(id)))
      })
      setEditor(null)
      setMessage(input.id ? `源已更新：${input.name}` : `源已创建：${input.name}`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function deleteSource(row: Source) {
    if (!window.confirm(`将删除源「${row.name}」的控制面记录（目录索引与同步历史）。仓库目录中的文件不会删除。\n\n确定继续？`)) return
    setBusy(true); setMessage('')
    try {
      const value = await app().DeleteSource(row.id)
      onOverview(value)
      setSelected(prev => { const n = new Set(prev); n.delete(row.id); return n })
      if (editor && editor !== 'create' && editor.id === row.id) setEditor(null)
      if (epochSourceID === row.id) setEpochSourceID('')
      setMessage(`源已删除：${row.name}`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function chooseDestination() {
    const value = await app().PickStateDestination()
    if (value) setDestination(value)
  }
  async function cancelEpoch(epoch: Epoch) {
    if (epoch.status === 'COMPLETE' || epoch.status === 'CANCELLED') return
    if (!window.confirm(`取消这次同步 ${shortID(epoch.id)}？`)) return
    setBusy(true); setMessage('')
    try {
      const value = await app().CancelEpoch(epoch.id)
      onOverview(value)
      setEpochs(await app().ListAgentEpochs(epochSourceID) ?? [])
      setMessage(`同步已取消：${shortID(epoch.id)}`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function exportCapsule() {
    if (!selectedIDs.length) { setMessage('至少选择一个源。'); return }
    let target = destination
    if (!target) target = await app().PickStateDestination()
    if (!target) return
    setDestination(target); setBusy(true); setMessage('')
    try {
      const result = await app().ExportStateCapsule(selectedIDs, target)
      setMessage(`源清单已保存：${result.path}`)
      await onCapsuleChanged()
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }

  return <section className="page-stack">
    <div className="page-header">
      <div><h2>服务器上的软件源</h2><p>别的电脑请填网站地址，例如 http://mirror.costar.com 。不要填 8787，那个端口只在服务器自己身上开着。账号默认 admin，密码写在服务器文件 /etc/airgap-mirror/agent.env 里。</p></div>
      <span className={`connection ${overview?.connected ? 'ok' : ''}`}>{overview?.connected ? '已连接' : '未连接'}</span>
    </div>

    <div className="card form-grid agent-form">
      <label>服务器地址<input value={baseURL} onChange={e => setBaseURL(e.target.value)} disabled={!!overview} placeholder="http://mirror.costar.com" /></label>
      <label>账号<input value={username} onChange={e => setUsername(e.target.value)} disabled={!!overview} placeholder="admin" /></label>
      <label>密码<input type="password" value={password} onChange={e => setPassword(e.target.value)} disabled={!!overview} /></label>
      <div className="button-row align-end">
        {!overview ? <button className="primary" disabled={busy} onClick={connect}>连接</button> : <>
          <button disabled={busy} onClick={refresh}>刷新</button><button className="danger-ghost" onClick={disconnect}>断开</button>
        </>}
      </div>
    </div>

    <div className="card table-card">
      <div className="card-title">
        <span>已经登记的软件源</span>
        <div className="button-row">{overview ? <>
          <span>{groupByRoot(overview.sources).length} 个目录 · {overview.sources.length} 个版本</span>
          {overview.sources[0] && <span>{formatBytes(overview.sources[0].capacity.freeBytes)} 可用</span>}
          <button disabled={busy} onClick={() => setEditor('create')}>新建软件源</button>
        </> : <span>等待连接</span>}</div>
      </div>
      <p>一个目录算一个软件源，下面列出它包含的版本。装软件请打开 http://mirror.costar.com/mirror-list ，下载一次脚本即可。文件个数要等服务器统计完成后才有数字。请在网页上提前统计，不要在这里对几 TB 的目录现点现算。</p>
      <div className="table-wrap"><table><thead><tr><th></th><th>目录</th><th>已统计的文件</th><th>更新时间</th></tr></thead>
        <tbody>{overview?.sources.length ? groupByRoot(overview.sources).map(group => {
          const ids = group.items.map(row => row.source.id)
          const objects = group.items.reduce((n, row) => n + row.state.liveObjects, 0)
          const bytes = group.items.reduce((n, row) => n + row.state.liveBytes, 0)
          const updated = group.items.map(row => row.state.updatedAt).sort().at(-1) || ''
          return <tr key={group.path}>
            <td><input type="checkbox" checked={ids.every(id => selected.has(id))} onChange={e => setSelected(prev => { const n = new Set(prev); ids.forEach(id => e.target.checked ? n.add(id) : n.delete(id)); return n })} /></td>
            <td><strong>{group.path}</strong><small>{group.items.length} 个版本</small>
              <details><summary>查看里面的版本</summary><ul className="suite-list">{group.items.map(row => <li key={row.source.id}><span>{row.source.name}</span><span className="button-row"><button disabled={busy} onClick={() => setEditor(row.source)}>修改</button><button className="danger-ghost" disabled={busy || !!row.state.activeEpochId} onClick={() => void deleteSource(row.source)}>删除</button></span></li>)}</ul></details>
            </td>
            <td>{formatCount(objects)}<small>{formatBytes(bytes)}</small></td>
            <td>{formatDate(updated)}</td>
          </tr>
        }) : <tr><td colSpan={4} className="empty">连上服务器后，这里列出已经登记的软件源。</td></tr>}</tbody>
      </table></div>
    </div>

    {overview && editor && <SourceEditor key={editor === 'create' ? 'new' : editor.id} source={editor === 'create' ? null : editor} busy={busy} onCancel={() => setEditor(null)} onSubmit={saveSource} />}

    {overview && <div className="card table-card">
      <div className="card-title">
        <span>服务端同步任务</span>
        <span>{epochSource?.state.activeEpochId ? `进行中 ${shortID(epochSource.state.activeEpochId)}` : '没有进行中的同步'}</span>
      </div>
      <div className="form-grid">
        <label>源<select value={epochSourceID} onChange={e => setEpochSourceID(e.target.value)} disabled={busy}>
          {groupByRoot(overview.sources ?? []).map(group => <optgroup key={group.path} label={group.path}>{group.items.map(x => <option key={x.source.id} value={x.source.id}>{x.source.name}{x.state.activeEpochId ? ' · 进行中' : ''}</option>)}</optgroup>)}
        </select></label>
      </div>
      <div className="table-wrap"><table><thead><tr><th>这一次更新</th><th>状态</th><th>从哪个版本到哪个版本</th><th>大小</th><th>分成几批</th><th>创建时间</th><th></th></tr></thead>
        <tbody>{epochs.length ? epochs.map(e => <tr key={e.id}>
          <td><code>{shortID(e.id)}</code></td>
          <td><span className={`status status-${e.status.toLowerCase()}`}>{formatStatus(e.status)}</span></td>
          <td><small className="mono clip">{e.baseCursor.value || '∅'} → {e.targetCursor.value || '∅'}</small></td>
          <td>{formatBytes(e.totalBytes)}<small>{formatCount(e.totalObjects)} 个对象</small></td>
          <td>{e.totalBatches}</td>
          <td>{formatDate(e.createdAt)}</td>
          <td>{e.status !== 'COMPLETE' && e.status !== 'CANCELLED' ? <button className="danger-ghost" disabled={busy} onClick={() => cancelEpoch(e)}>取消</button> : null}</td>
        </tr>) : <tr><td colSpan={7} className="empty">该源没有同步记录。</td></tr>}</tbody>
      </table></div>
    </div>}

    <MaintenancePanel overview={overview} />

    <div className="card export-row">
      <div><h3>导出源清单</h3><p>只保存软件源的名单和当前版本，不包含软件包本身。拿到能上网的电脑后，用它计算还要下载哪些新文件。</p></div>
      <div className="path-picker"><input value={destination} onChange={e => setDestination(e.target.value)} placeholder="选择 .mstate 保存位置" /><button onClick={chooseDestination}>浏览</button><button className="primary" disabled={!overview || busy || !selectedIDs.length} onClick={exportCapsule}>导出 {selectedIDs.length ? `(${selectedIDs.length})` : ''}</button></div>
    </div>
    {message && <div className="notice">{message}</div>}
  </section>
}
