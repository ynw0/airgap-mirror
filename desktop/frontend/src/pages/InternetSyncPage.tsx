import { useEffect, useMemo, useState } from 'react'
import { app, onEvent } from '../backend'
import { errorText, formatBytes, formatCount, formatCursorKind, formatDate, formatStatus, shortID } from '../format'
import type { Batch, BatchDownloadProgress, Epoch, EpochView, StateCapsule, SyncPlan, UpstreamState } from '../types'
import { familiesFor, loadUpstreams, saveUpstreams, builtinUpstreams, type UpstreamPreset } from '../upstreams'

type Props = { capsules: StateCapsule[]; onCapsules: (items: StateCapsule[]) => void }

function groupSyncSources(rows: StateCapsule['sources']) {
  const map = new Map<string, { label: string; items: StateCapsule['sources'] }>()
  for (const row of rows) {
    const label = row.source.rootPath || row.source.publicUrl || row.source.name
    const found = map.get(label)
    if (found) found.items.push(row)
    else map.set(label, { label, items: [row] })
  }
  return Array.from(map.values())
}

const TIB = 1024 ** 4
const GIB = 1024 ** 3

export function InternetSyncPage({ capsules, onCapsules }: Props) {
  const [capsuleID, setCapsuleID] = useState(capsules[0]?.id ?? '')
  const capsule = useMemo(() => capsules.find(x => x.id === capsuleID) ?? null, [capsules, capsuleID])
  const [sourceID, setSourceID] = useState('')
  const [upstream, setUpstream] = useState('')
  const [presets, setPresets] = useState<UpstreamPreset[]>(() => loadUpstreams())
  const [probe, setProbe] = useState<UpstreamState | null>(null)
  const [plan, setPlan] = useState<SyncPlan | null>(null)
  const [epochView, setEpochView] = useState<EpochView | null>(null)
  const [history, setHistory] = useState<Epoch[]>([])
  const [destination, setDestination] = useState('')
  const [batchTiB, setBatchTiB] = useState(2)
  const [packGiB, setPackGiB] = useState(32)
  const [concurrency, setConcurrency] = useState(4)
  const [progress, setProgress] = useState<Record<string, BatchDownloadProgress>>({})
  const [running, setRunning] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')

  useEffect(() => {
    if (!capsuleID && capsules[0]) setCapsuleID(capsules[0].id)
  }, [capsules, capsuleID])
  useEffect(() => {
    const first = capsule?.sources[0]?.source.id ?? ''
    if (!capsule?.sources.some(x => x.source.id === sourceID)) setSourceID(first)
    setProbe(null); setPlan(null); setEpochView(null)
  }, [capsuleID])
  useEffect(() => {
    const src = capsule?.sources.find(x => x.source.id === sourceID)
    setUpstream(src?.source.upstreamUrl ?? '')
    if (!capsuleID || !sourceID) { setHistory([]); return }
    let disposed = false
    app().ListEpochs(capsuleID, sourceID).then(items => { if (!disposed) setHistory(items ?? []) }).catch(() => {})
    return () => { disposed = true }
  }, [capsule, capsuleID, sourceID])
  useEffect(() => onEvent<{batchId: string; state: string; error?: string}>('download-state', p => {
    if (!p?.batchId) return
    setRunning(prev => { const n = new Set(prev); p.state === 'running' ? n.add(p.batchId) : n.delete(p.batchId); return n })
    if (p.error) setMessage(p.error)
    void refreshBatchProgress(p.batchId)
  }), [])

  async function reloadCapsules() { const items = await app().ListCapsules(); onCapsules(items); if (!capsuleID && items[0]) setCapsuleID(items[0].id) }
  async function importCapsule() {
    setBusy(true); setMessage('')
    try {
      const path = await app().PickCapsuleFile(); if (!path) return
      const imported = await app().ImportCapsule(path)
      await reloadCapsules(); setCapsuleID(imported.capsule.id); setMessage(`已导入 ${imported.capsule.id}`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function probeSource() {
    if (!capsuleID || !sourceID) return
    setBusy(true); setMessage('')
    try { setProbe(await app().ProbeSource(capsuleID, sourceID, upstream.trim())) } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function analyze() {
    if (!capsuleID || !sourceID) return
    setBusy(true); setMessage('')
    try {
      const result = await app().AnalyzeSource(capsuleID, sourceID, { maxBatchBytes: Math.round(batchTiB * TIB), targetPackBytes: Math.round(packGiB * GIB), pageSize: 1000, upstreamUrl: upstream.trim() })
      setPlan(result)
      if (!result.noChanges) setEpochView({ epoch: result.plan.epoch, batches: result.batches })
      setHistory(await app().ListEpochs(capsuleID, sourceID))
      setMessage(result.noChanges ? '网上版本没有变化，不用下载。' : `已经分成 ${result.batches.length} 批，可以开始下载。`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function cancelLocal(epochID: string) {
    if (!window.confirm('取消这次还没下载的计划？取消后才能重新计算。')) return
    setBusy(true); setMessage('')
    try {
      await app().CancelLocalEpoch(epochID)
      setEpochView(null); setPlan(null)
      setHistory(await app().ListEpochs(capsuleID, sourceID))
      setMessage('已取消。可以重新分析。')
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function resume(epochID: string) {
    setBusy(true); setMessage('')
    try { setEpochView(await app().ResumeEpoch(epochID)) } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function chooseDestination() { const value = await app().PickDownloadDirectory(); if (value) setDestination(value) }
  async function refreshBatchProgress(batchID: string) {
    try { const p = await app().BatchProgress(batchID); setProgress(prev => ({ ...prev, [batchID]: p })) } catch { /* batch may not exist after workspace rotation */ }
  }
  async function download(batch: Batch) {
    let target = destination
    if (!target) {
      target = await app().PickDownloadDirectory()
      if (!target) return
      setDestination(target)
    }
    setRunning(prev => new Set(prev).add(batch.id)); setMessage('')
    try { const bundle = await app().DownloadBatch(batch.id, target, concurrency); setMessage(`第 ${batch.sequence} 批已就绪：${bundle.path}`) }
    catch (e) { setMessage(errorText(e)) }
    finally { setRunning(prev => { const n = new Set(prev); n.delete(batch.id); return n }); await refreshBatchProgress(batch.id) }
  }
  async function pause(batchID: string) { try { await app().PauseDownload(batchID) } catch (e) { setMessage(errorText(e)) } }
  function rememberPresets(next: UpstreamPreset[]) { setPresets(next); saveUpstreams(next) }
  function addPreset() {
    const url = upstream.trim().replace(/\/$/, '')
    if (!/^https?:\/\//i.test(url)) { setMessage('上游地址要以 http:// 或 https:// 开头'); return }
    if (presets.some(item => item.url === url)) { setMessage('这个地址已经在列表里'); return }
    const family = families[0] ?? 'debian'
    let name = url
    try { name = new URL(url).host } catch { /* 地址不完整时用原文当名称 */ }
    rememberPresets([...presets, { id: crypto.randomUUID(), name, url, family }])
    setUpstream(url)
    setMessage('已添加上游')
  }
  function removePreset() {
    const url = upstream.trim().replace(/\/$/, '')
    const next = presets.filter(item => item.url !== url)
    if (next.length === presets.length) { setMessage('列表里没有这个地址'); return }
    rememberPresets(next)
    setUpstream(next.find(item => families.includes(item.family))?.url ?? '')
    setMessage('已删除上游')
  }
  function restorePresets() {
    rememberPresets(builtinUpstreams.map(item => ({ ...item })))
    setMessage('已恢复内置镜像')
  }

  const selectedSource = capsule?.sources.find(item => item.source.id === sourceID)?.source
  const families = familiesFor(selectedSource)
  const visiblePresets = presets.filter(item => families.includes(item.family))

  const batches = epochView?.batches ?? plan?.batches ?? []
  return <section className="page-stack">
    <div className="page-header"><div><h2>从网上下载</h2><p>先导入服务器上的源清单，再选择从哪个网站下载新文件，下到移动硬盘。下载可以中断，下次接着下。</p></div><button className="primary" disabled={busy} onClick={importCapsule}>导入源清单</button></div>

    <div className="card form-grid sync-selector">
      <label>源清单<select value={capsuleID} onChange={e => setCapsuleID(e.target.value)}><option value="">请选择</option>{capsules.map(c => <option key={c.id} value={c.id}>{shortID(c.id)} · {formatDate(c.exportedAt)}</option>)}</select></label>
      <label>软件源<select value={sourceID} onChange={e => { setSourceID(e.target.value); setProbe(null); setPlan(null); setEpochView(null) }}><option value="">请选择</option>{groupSyncSources(capsule?.sources ?? []).map(group => <optgroup key={group.label} label={group.label}>{group.items.map(s => <option key={s.source.id} value={s.source.id}>{s.source.name}</option>)}</optgroup>)}</select></label>
      <label>上游地址<select value={visiblePresets.some(item => item.url === upstream) ? upstream : ''} onChange={e => { if (e.target.value) setUpstream(e.target.value) }}><option value="">自己填写</option>{visiblePresets.map(item => <option key={item.id} value={item.url}>{item.name}</option>)}</select></label>
      <label>地址<input value={upstream} onChange={e => setUpstream(e.target.value)} placeholder="https://mirrors.tuna.tsinghua.edu.cn/debian" /></label>
      <div className="button-row align-end"><button type="button" onClick={addPreset}>添加</button><button type="button" onClick={removePreset}>删除</button><button type="button" onClick={restorePresets}>恢复内置</button></div>
      <label>每批上限 (TiB)<input type="number" min="0.1" step="0.1" value={batchTiB} onChange={e => setBatchTiB(Number(e.target.value))} /></label>
      <label>每包目标 (GiB)<input type="number" min="1" step="1" value={packGiB} onChange={e => setPackGiB(Number(e.target.value))} /></label>
      <div className="button-row align-end"><button disabled={!sourceID || busy} onClick={probeSource}>查看网上版本</button><button className="primary" disabled={!sourceID || busy} onClick={analyze}>计算要下载的文件</button></div>
    </div>

    {probe && !plan && <div className="notice">已经看到网上的版本，但还没有下载清单。请点「计算要下载的文件」。要从网上下新文件，上面的地址要填网上的镜像，不要填内网这台服务器自己。</div>}
    {plan && <div className="metrics-grid">
      <div className="metric"><span>服务器现在的版本</span><strong>{formatCursorKind(plan?.state.liveCursor.kind ?? capsule?.sources.find(x => x.source.id === sourceID)?.state.liveCursor.kind)}</strong><small>{plan?.state.liveCursor.value ?? '—'}</small></div>
      <div className="metric"><span>网上的版本</span><strong>{formatCursorKind(plan?.plan.epoch.targetCursor.kind ?? probe?.cursor.kind)}</strong><small>{plan?.plan.epoch.targetCursor.value ?? probe?.cursor.value ?? '—'}</small></div>
      <div className="metric"><span>准备下载</span><strong>{formatBytes(plan?.plan.epoch.totalBytes ?? 0)}</strong><small>{formatCount(plan?.plan.artifactCount ?? 0)} 个文件</small></div>
      <div className="metric"><span>要一起更新的组</span><strong>{formatCount(plan?.plan.publishUnitCount ?? 0)}</strong><small>{formatCount(plan?.plan.metadataCount ?? 0)} 个索引文件</small></div>
    </div>}

    <div className="card">
      <div className="card-title"><span>下载到硬盘</span><div className="path-picker compact"><input value={destination} onChange={e => setDestination(e.target.value)} placeholder="移动硬盘或下载文件夹" /><button onClick={chooseDestination}>选择文件夹</button><label className="inline-label">同时下载<input type="number" min="1" max="16" value={concurrency} onChange={e => setConcurrency(Number(e.target.value))} /></label></div></div>
      {batches.length ? <div className="batch-grid">{batches.map(batch => {
        const p = progress[batch.id]; const total = p?.totalBytes ?? batch.plannedBytes; const done = p?.downloadedBytes ?? 0; const pct = total ? Math.min(100, done / total * 100) : (batch.status === 'READY' ? 100 : 0); const active = running.has(batch.id)
        return <article className="batch-card" key={batch.id}><div className="batch-head"><div><strong>第 {batch.sequence} 批</strong><small>{shortID(batch.id)}</small></div><span className={`status status-${batch.status.toLowerCase()}`}>{formatStatus(p?.batch.status ?? batch.status)}</span></div><div className="batch-stats"><span>{formatBytes(batch.plannedBytes)}</span><span>{formatCount(batch.objectCount)} 个对象</span><span>{batch.packCount} 个数据包</span></div><div className="progress"><div style={{width: `${pct}%`}} /></div><small>{formatBytes(done)} / {formatBytes(total)} · {pct.toFixed(1)}%{p ? ` · ${p.verifiedEntries}/${p.totalEntries} 已校验` : ''}</small><div className="button-row"><button onClick={() => refreshBatchProgress(batch.id)}>刷新</button>{active ? <button onClick={() => pause(batch.id)}>暂停</button> : <button className="primary" disabled={batch.status === 'READY' || batch.status === 'IMPORTED'} onClick={() => download(batch)}>下载 / 继续</button>}</div></article>
      })}</div> : <div className="empty panel-empty">{plan ? '这次没有要下载的新文件。' : '点「计算要下载的文件」后，这里才会出现可以下载的内容。只点「查看网上版本」不会开始下载。'}</div>}
    </div>

    <div className="card table-card"><div className="card-title"><span>这台电脑上的下载记录</span><button disabled={!sourceID} onClick={async () => sourceID && setHistory(await app().ListEpochs(capsuleID, sourceID))}>刷新</button></div><div className="table-wrap"><table><thead><tr><th>这一次下载</th><th>状态</th><th>从哪个版本到哪个版本</th><th>大小</th><th>分成几批</th><th>创建时间</th><th></th></tr></thead><tbody>{history.length ? history.map(e => <tr key={e.id}><td><code>{shortID(e.id)}</code></td><td><span className={`status status-${e.status.toLowerCase()}`}>{formatStatus(e.status)}</span></td><td><small className="mono clip">{e.baseCursor.value} → {e.targetCursor.value}</small></td><td>{formatBytes(e.totalBytes)}<small>{formatCount(e.totalObjects)} 个文件</small></td><td>{e.totalBatches}</td><td>{formatDate(e.createdAt)}</td><td><div className="button-row">{e.totalBatches > 0 && <button onClick={() => resume(e.id)}>打开</button>}{e.status === 'PLANNED' && <button className="danger-ghost" disabled={busy} onClick={() => cancelLocal(e.id)}>取消</button>}</div></td></tr>) : <tr><td colSpan={7} className="empty">暂无历史。</td></tr>}</tbody></table></div></div>
    {message && <div className="notice">{message}</div>}
  </section>
}
