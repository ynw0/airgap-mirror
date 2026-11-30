import { useEffect, useMemo, useRef, useState } from 'react'
import { app, onEvent } from '../backend'
import { canCancelDownload, DownloadHistory } from '../components/DownloadHistory'
import { sourceConfig, upstreamChoices } from '../upstreamPresets'
import { errorText, formatBytes, formatCount, formatDate, shortID, statusLabel } from '../format'
import type { Batch, BatchDownloadProgress, Epoch, EpochView, StateCapsule, SyncPlan, UpstreamState } from '../types'

type Props = { capsules: StateCapsule[]; onCapsules: (items: StateCapsule[]) => void }

const GIB = 1024 ** 3
const PAGE_SIZE = 36
const closedTask = (task: Epoch) => ['COMPLETE', 'FAILED', 'CANCELLED'].includes(task.status)
type OnlineAddress = { upstream: string; index: string; mirrors: string; timeout: number; retries: number }
function duration(seconds: number) { if (!Number.isFinite(seconds) || seconds < 0) return '—'; if (seconds < 60) return `${Math.ceil(seconds)} 秒`; if (seconds < 3600) return `${Math.ceil(seconds / 60)} 分钟`; if (seconds < 86400) return `${(seconds / 3600).toFixed(1)} 小时`; return `${(seconds / 86400).toFixed(1)} 天` }

export function InternetSyncPage({ capsules, onCapsules }: Props) {
  const [capsuleID, setCapsuleID] = useState(capsules[0]?.id ?? '')
  const capsule = useMemo(() => capsules.find(x => x.id === capsuleID) ?? null, [capsules, capsuleID])
  const [sourceID, setSourceID] = useState('')
  const [probe, setProbe] = useState<UpstreamState | null>(null)
  const [plan, setPlan] = useState<SyncPlan | null>(null)
  const [epochView, setEpochView] = useState<EpochView | null>(null)
  const [history, setHistory] = useState<Epoch[]>([])
  const [destination, setDestination] = useState('')
  const [batchGiB, setBatchGiB] = useState(8)
  const [packGiB, setPackGiB] = useState(1)
  const [concurrency, setConcurrency] = useState(4)
  const [progress, setProgress] = useState<Record<string, BatchDownloadProgress>>({})
  const [downloadErrors, setDownloadErrors] = useState<Record<string, string>>({})
  const samples = useRef<Record<string, { bytes: number; at: number; rate: number }>>({})
  const [rates, setRates] = useState<Record<string, number>>({})
  const [batchFilter, setBatchFilter] = useState('all')
  const [batchPage, setBatchPage] = useState(1)
  const [running, setRunning] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [historyState, setHistoryState] = useState<{key: string; ok: boolean; error?: string}>({key:'', ok:false})
  const [historyRetry, setHistoryRetry] = useState(0)
  const downloadOperation = useRef(false)
  const [message, setMessage] = useState('')
  const [pendingAction, setPendingAction] = useState<'probe' | 'analyze' | 'open' | ''>('')
  const historyKey = capsuleID + '\u0000' + sourceID
  const selectedSource = capsule?.sources.find(x => x.source.id === sourceID)?.source
  const validSource = !!selectedSource
  const choices = selectedSource ? upstreamChoices(selectedSource) : []
  const legacyURL = selectedSource?.upstreamUrl ?? ''
  const legacyIndex = selectedSource ? String(sourceConfig(selectedSource).indexUrl ?? '') : ''
  const [onlineAddresses, setOnlineAddresses] = useState<Record<string, OnlineAddress>>({})
  const address = onlineAddresses[historyKey] ?? {upstream: choices[0]?.[1] ?? '', index: '', mirrors: '', timeout: 30, retries: 1}
  const mirrors = address.mirrors.split('\n').map(value => value.trim()).filter(Boolean)
  const isGenericMaven = selectedSource?.provider === 'maven-generic'
  const validAddress = (raw: string) => { try { const u = new URL(raw.trim()); return ['http:', 'https:'].includes(u.protocol) && !!u.hostname && !u.username && !u.password && !u.hash } catch { return false } }
  const addressesReady = validAddress(address.upstream) && (!isGenericMaven || validAddress(address.index))
  const selectedTaskOpen = !!epochView && !closedTask(epochView.epoch)
  const hasOpenEpoch = selectedTaskOpen || history.some(task => !closedTask(task))
  function changeAddress(next: OnlineAddress) {
    setOnlineAddresses(prev => ({ ...prev, [historyKey]: next }))
    setProbe(null); setPlan(null); setMessage('')
  }
  const historyReady = validSource && historyState.key === historyKey && historyState.ok
  const locked = busy || running.size > 0

  useEffect(() => {
    if (!capsuleID && capsules[0]) setCapsuleID(capsules[0].id)
  }, [capsules, capsuleID])
  useEffect(() => {
    const first = capsule?.sources[0]?.source.id ?? ''
    if (!capsule?.sources.some(x => x.source.id === sourceID)) setSourceID(first)
    setProbe(null); setPlan(null); setEpochView(null); setHistory([])
  }, [capsuleID])
  useEffect(() => {
    if (!capsuleID || !validSource) return
    let cancelled = false
    setHistoryState({key: historyKey, ok: false})
    app().ListEpochs(capsuleID, sourceID).then(async items => {
      if (cancelled) return
      setHistory(items ?? [])
      const unfinished = (items ?? []).find(task => !closedTask(task))
      if (unfinished) {
        const view = await app().ResumeEpoch(unfinished.id)
        if (!cancelled) {
          setEpochView(view)
          setMessage('上次的下载任务还没完成。可以接着下载，不用重新分析更新。')
        }
      }
      if (!cancelled) setHistoryState({key: historyKey, ok: true})
    }).catch(e => { if (!cancelled) { setHistoryState({key: historyKey, ok: false, error: errorText(e)}) } })
    return () => { cancelled = true }
  }, [capsuleID, sourceID, historyRetry, validSource])

  useEffect(() => onEvent<{batchId: string}>('download-state', p => {
    if (!p?.batchId) return
    // The initiating promise owns the operation lock until all refreshes have finished.
    void refreshBatchProgress(p.batchId)
  }), [])

  useEffect(() => {
    if (!running.size) return
    let disposed = false, pending = false
    async function poll() {
      if (pending) return
      pending = true
      try {
        const items = await Promise.all([...running].map(async id => { try { return [id, await app().BatchProgress(id)] as const } catch { return null } }))
        if (!disposed) {
          const now = performance.now(), observed: Record<string, number> = {}
          for (const item of items) { if (!item) continue; const [id, p] = item; const prior = samples.current[id]; const elapsed = prior ? (now - prior.at) / 1000 : 0; const delta = prior ? p.downloadedBytes - prior.bytes : -1; const instant = elapsed > 0 && delta >= 0 ? delta / elapsed : 0; const rate = delta > 0 && prior ? (prior.rate > 0 ? prior.rate * .6 + instant * .4 : instant) : 0; samples.current[id] = { bytes: p.downloadedBytes, at: now, rate }; observed[id] = rate }
          setRates(prev => ({ ...prev, ...observed }))
          setProgress(prev => { const next = { ...prev }; for (const item of items) if (item) next[item[0]] = item[1]; return next })
        }
      } finally { pending = false }
    }
    void poll()
    const timer = window.setInterval(poll, 1500)
    return () => { disposed = true; window.clearInterval(timer) }
  }, [running])

  async function reloadCapsules() { const items = await app().ListCapsules(); onCapsules(items); if (!capsuleID && items[0]) setCapsuleID(items[0].id) }
  async function importCapsule() {
    setBusy(true); setPendingAction('open'); setMessage('')
    try {
      const path = await app().PickCapsuleFile(); if (!path) return
      const imported = await app().ImportCapsule(path)
      await reloadCapsules(); setCapsuleID(imported.capsule.id); setMessage('已打开状态文件。请选择要更新的软件源。')
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false); setPendingAction('') }
  }
  async function probeSource() {
    if (!validSource || locked || !addressesReady) return
    setBusy(true); setPendingAction('probe'); setMessage('')
    try { setProbe(await app().ProbeSource(capsuleID, sourceID, address.upstream.trim(), address.index.trim())); setMessage('已获取上游状态。点击“查看需要下载的更新”即可继续。') } catch (e) { setMessage(errorText(e)) } finally { setBusy(false); setPendingAction('') }
  }
  async function analyze() {
    if (!historyReady || locked || !addressesReady || hasOpenEpoch) return
    if (!Number.isInteger(address.timeout) || address.timeout < 1 || address.timeout > 600 ||
        !Number.isInteger(address.retries) || address.retries < 0 || address.retries > 10) {
      setMessage('单地址超时须为 1–600 秒，重试次数须为 0–10。')
      return
    }
    if (mirrors.some(url => !validAddress(url))) { setMessage('备用镜像须使用有效的 HTTP 或 HTTPS 文件根地址。'); return }
    if (!Number.isSafeInteger(batchGiB) || !Number.isSafeInteger(packGiB) || batchGiB < 1 || packGiB < 1 || packGiB > batchGiB || !Number.isSafeInteger(batchGiB * GIB)) { setMessage('请输入大于 0 的整数。单个文件包的目标大小不能超过每批的目标大小。'); return }
    setBusy(true); setPendingAction('analyze'); setMessage('')
    try {
      const result = await app().AnalyzeSource(capsuleID, sourceID, {
        maxBatchBytes: Math.round(batchGiB * GIB), targetPackBytes: Math.round(packGiB * GIB), pageSize: 1000,
        upstreamUrl: address.upstream.trim(), indexUrl: address.index.trim(),
        mirrorUrls: mirrors, timeoutSeconds: address.timeout, retries: address.retries,
      })
      setPlan(result)
      setEpochView(result.noChanges ? null : { epoch: result.plan.epoch, batches: result.batches })
      await refreshHistory()
      setMessage(result.noChanges ? '这次没有新文件需要下载。' : `本次更新分为 ${result.batches.length} 批。请选择保存位置，再逐批下载。`)
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false); setPendingAction('') }
  }
  async function resume(epochID: string) {
    setBusy(true); setMessage('')
    try { const next = await app().ResumeEpoch(epochID); setPlan(null); setProbe(null); setEpochView(next); setMessage('') } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function chooseDestination() {
    try { const value = await app().PickDownloadDirectory(); if (value) setDestination(value) }
    catch (e) { setMessage('无法选择保存目录：' + errorText(e)) }
  }
  async function refreshHistory() {
    setHistory(await app().ListEpochs(capsuleID, sourceID) ?? [])
  }
  async function changeTask(task: Epoch, remove: boolean) {
    if (locked || !window.confirm(remove ? '删除这条任务记录？磁盘上的下载文件将保留。' : '取消此下载任务？磁盘上的下载文件将保留。')) return
    setBusy(true)
    try {
      if (remove) await app().DeleteLocalEpoch(task.id)
      else await app().CancelLocalEpoch(task.id)
      if (epochView?.epoch.id === task.id) { setEpochView(null); setPlan(null) }
      setMessage(remove ? '已删除下载任务记录。' : '已取消下载任务。')
      await refreshHistory()
    } catch (e) { setMessage(errorText(e)) } finally { setBusy(false) }
  }
  async function refreshBatchProgress(batchID: string, manual = false) {
    try { const p = await app().BatchProgress(batchID); setProgress(prev => ({ ...prev, [batchID]: p })) } catch (e) { if (manual) setMessage('无法读取下载进度，请稍后重试。\n' + errorText(e)) }
  }
  async function download(batch: Batch) {
    if (downloadOperation.current || locked || !historyReady) return
    downloadOperation.current = true
    setBusy(true)
    try { await performDownload(batch, false) }
    catch (e) { setMessage(errorText(e)) }
    finally { downloadOperation.current = false; setBusy(false) }
  }
  async function redownload(batch: Batch) {
    if (downloadOperation.current || locked || !historyReady) return
    if (!window.confirm(`确定重新下载第 ${batch.sequence} 批吗？这会删除本批次已下载的文件，再重新下载。其他批次不受影响。`)) return
    downloadOperation.current = true
    setBusy(true)
    try { await performDownload(batch, true) }
    catch (e) { setMessage(errorText(e)) }
    finally { downloadOperation.current = false; setBusy(false) }
  }
  async function performDownload(batch: Batch, replace: boolean) {
    if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 16) { setMessage('同时下载的文件数必须为 1 至 16 的整数。'); return }
    let target = destination
    if (!target) {
      target = await app().PickDownloadDirectory()
      if (!target) return
      setDestination(target)
    }
    delete samples.current[batch.id]; setRates(prev => ({ ...prev, [batch.id]: 0 })); setRunning(prev => new Set(prev).add(batch.id)); setMessage('')
    setDownloadErrors(prev => ({ ...prev, [batch.id]: '' }))
    try {
      const bundle = await (replace ? app().RedownloadBatch(batch.id, target, concurrency) : app().DownloadBatch(batch.id, target, concurrency))
      setMessage(`第 ${batch.sequence} 批下载完成。保存位置：${bundle.path}。回到内网后，在“离线导入”中选择这个文件夹。`)
      setEpochView(await app().ResumeEpoch(batch.epochId))
      await refreshHistory()
    }
    catch (e) { setDownloadErrors(prev => ({ ...prev, [batch.id]: errorText(e) })) }
    finally { await refreshBatchProgress(batch.id); setRunning(prev => { const n = new Set(prev); n.delete(batch.id); return n }) }
  }
  async function pause(batchID: string) { try { await app().PauseDownload(batchID); setMessage('正在暂停下载，已保存的文件会保留。') } catch (e) { setMessage(errorText(e)) } }

  const batches = epochView?.batches ?? plan?.batches ?? []
  const batchState = (batch: Batch) => progress[batch.id]?.batch.status ?? batch.status
  const isFinished = (batch: Batch) => ['READY', 'IMPORTED'].includes(batchState(batch))
  const finishedCount = batches.filter(isFinished).length
  const failedCount = batches.filter(b => batchState(b) === 'FAILED').length
  const filteredBatches = batches.filter(b => batchFilter === 'all' || (batchFilter === 'pending' && !isFinished(b)) || (batchFilter === 'finished' && isFinished(b)) || (batchFilter === 'failed' && batchState(b) === 'FAILED'))
  const maxPage = Math.max(1, Math.ceil(filteredBatches.length / PAGE_SIZE))
  const page = Math.min(batchPage, maxPage)
  const visibleBatches = filteredBatches.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE)
  // Read saved progress for visible unfinished batches, not every batch in a large plan.
  const visibleResumeIDs = visibleBatches.filter(b => ['DOWNLOADING', 'VERIFYING'].includes(b.status)).map(b => b.id).join(',')
  useEffect(() => {
    if (!visibleResumeIDs || running.size) return
    let disposed = false
    async function restoreProgress() {
      const ids = visibleResumeIDs.split(',')
      for (let i = 0; i < ids.length && !disposed; i += 4) {
        const results = await Promise.all(ids.slice(i, i + 4).map(async id => { try { return [id, await app().BatchProgress(id)] as const } catch { return null } }))
        if (!disposed) setProgress(prev => { const next = {...prev}; for (const item of results) if (item) next[item[0]] = item[1]; return next })
      }
    }
    void restoreProgress()
    return () => { disposed = true }
  }, [visibleResumeIDs, running])
  useEffect(() => { setBatchPage(1); setBatchFilter('all') }, [epochView?.epoch.id, capsuleID, sourceID])
  return <section className="page-stack">
    <div className="page-header"><div><h2>在联网电脑上下载更新</h2><p>打开从内网导出的状态文件，选择软件源和公网下载地址，再检查需要下载的更新。下载可以暂停，之后继续。</p></div><button className="primary" disabled={locked} onClick={importCapsule}>{pendingAction === 'open' ? '正在打开…' : '打开状态文件'}</button></div>

    {message && <div className="notice" role="status" aria-live="polite">{message}</div>}
    <div className="card sync-selector">
      <div className="sync-source-fields">
      <label>状态文件<select disabled={locked} value={capsuleID} onChange={e => setCapsuleID(e.target.value)}><option value="">选择状态文件</option>{capsules.map(c => <option key={c.id} value={c.id}>{shortID(c.id)} · {formatDate(c.exportedAt)}</option>)}</select></label>
      <label>软件源<select disabled={locked} value={sourceID} onChange={e => { setSourceID(e.target.value); setProbe(null); setPlan(null); setEpochView(null); setHistory([]); setMessage('') }}><option value="">选择要更新的软件源</option>{capsule?.sources.map(s => <option key={s.source.id} value={s.source.id}>{s.source.name}（{s.source.type}）{s.source.enabled ? '' : ' · 已停用'}</option>)}</select></label>
      </div>
      {selectedSource && <div className="sync-upstream">
        <label htmlFor="sync-upstream-url">公网下载地址</label>
        <div className="sync-address-fields">
          {choices.length > 0 && <select aria-label="选择官方源或镜像站" value={choices.some(p => p[1] === address.upstream) ? address.upstream : ''} disabled={locked || hasOpenEpoch} onChange={e => changeAddress({...address, upstream: e.target.value})}>
            <option value="">自定义地址</option>{choices.map(p => <option key={p[1]} value={p[1]}>{p[0]}</option>)}
          </select>}
          <input id="sync-upstream-url" disabled={locked || hasOpenEpoch} value={address.upstream} onChange={e => changeAddress({...address, upstream: e.target.value})} placeholder="https://..." title={address.upstream} />
        </div>
        <div className="sync-address-help">
          {selectedSource.type === 'apt' && <small>发行版：{String(sourceConfig(selectedSource).suite ?? '未配置')}。请选择同一发行版的官方源或镜像站。</small>}
          {(selectedSource.type === 'pypi' || selectedSource.type === 'npm') && <small>部分镜像站不支持完整仓库同步所需的接口，请先查看上游状态。</small>}
          {legacyURL && legacyURL !== selectedSource.publicUrl && !choices.some(p => p[1] === legacyURL) && <button type="button" disabled={locked || hasOpenEpoch} onClick={() => changeAddress({...address, upstream: legacyURL})}>使用旧状态文件中的地址</button>}
          <small>此地址仅用于联网下载，不会修改内网服务器配置。</small>
        </div>
        {isGenericMaven && <label>公网仓库文件清单地址<input disabled={locked || hasOpenEpoch} value={address.index} onChange={e => changeAddress({...address, index: e.target.value})} placeholder="https://.../mirror-index.ndjson" />{legacyIndex && <button type="button" disabled={locked || hasOpenEpoch} onClick={() => changeAddress({...address, index: legacyIndex})}>使用旧状态文件中的清单地址</button>}</label>}
        {hasOpenEpoch && <p className="small">已有下载任务仍使用生成计划时的地址，继续下载无需重新选择。</p>}
      </div>}
      <div className="sync-actions">
      <details className="advanced-options"><summary>高级选项（默认无需修改）</summary><div className="form-grid">
        <label className="span-2">备用下载地址<textarea rows={3} disabled={locked || hasOpenEpoch} value={address.mirrors} onChange={e => changeAddress({...address, mirrors: e.target.value})} placeholder="每行一个文件根地址，按从上到下的顺序尝试" /></label>
        {selectedSource?.type === 'pypi' && <p className="small span-2">请填写可以访问 packages/ 的文件根地址。</p>}
        <label>单地址超时（秒）<input type="number" min="1" max="600" disabled={locked || hasOpenEpoch} value={address.timeout} onChange={e => changeAddress({...address, timeout: Number(e.target.value)})} /></label>
        <label>单地址重试次数<input type="number" min="0" max="10" disabled={locked || hasOpenEpoch} value={address.retries} onChange={e => changeAddress({...address, retries: Number(e.target.value)})} /></label>
        <label>每批目标大小 (GiB)<input type="number" min="1" step="1" disabled={locked} value={batchGiB} onChange={e => setBatchGiB(Number(e.target.value))} /></label>
        <label>每个文件包的目标大小 (GiB)<input type="number" min="1" step="1" disabled={locked} value={packGiB} onChange={e => setPackGiB(Number(e.target.value))} /></label>
      </div><p className="small">默认每批约 8 GiB，每个文件包约 1 GiB。如果单个文件较大，实际大小可能超过设定值。</p></details>
      <div className="button-row sync-check-buttons"><button disabled={!validSource || locked || !addressesReady} onClick={probeSource}>{pendingAction === 'probe' ? '正在查询…' : '查看上游状态'}</button><button className="primary" disabled={!historyReady || locked || !addressesReady || hasOpenEpoch} onClick={analyze}>{pendingAction === 'analyze' ? '正在检查更新…' : '查看需要下载的更新'}</button></div>
      </div>
    </div>

    {pendingAction === 'analyze' && <div className="card guidance" role="status">正在读取上游索引，并与内网状态文件中的记录比较。软件源较大时可能需要较长时间。</div>}
    {validSource && !historyReady && <div className="card guidance"><p>{historyState.key === historyKey && historyState.error ? '无法读取历史下载任务。可以查看上游状态，但请先重新读取任务，再开始下载或分析更新。' : '正在查找这个软件源历史下载任务……'}</p>{historyState.key === historyKey && historyState.error && <p className="error-detail">{historyState.error}</p>}<button disabled={locked} onClick={() => setHistoryRetry(n => n + 1)}>重新读取任务</button></div>}
    {(probe || plan) && <div className="metrics-grid">
      <div className="metric"><span>内网当前版本</span><strong>{plan?.state.liveCursor.kind ?? capsule?.sources.find(x => x.source.id === sourceID)?.state.liveCursor.kind ?? '—'}</strong><small>{plan?.state.liveCursor.value ?? capsule?.sources.find(x => x.source.id === sourceID)?.state.liveCursor.value ?? '—'}</small></div>
      <div className="metric"><span>目标版本</span><strong>{plan?.plan.epoch.targetCursor.kind ?? probe?.cursor.kind ?? '—'}</strong><small>{plan?.plan.epoch.targetCursor.value ?? probe?.cursor.value ?? '—'}</small></div>
      <div className="metric"><span>预计需要下载</span><strong>{plan ? formatBytes(plan.plan.epoch.totalBytes) : '尚未分析'}</strong><small>{plan ? formatCount(plan.plan.artifactCount) : '—'} 个文件</small></div>
      <div className="metric"><span>需要更新的软件清单</span><strong>{plan ? formatCount(plan.plan.publishUnitCount) : '—'}</strong><small>其中 {plan ? formatCount(plan.plan.metadataCount) : '—'} 份索引文件</small></div>
    </div>}

    {epochView && !['COMPLETE', 'FAILED', 'CANCELLED'].includes(epochView.epoch.status) && <div className="card">
      <strong>{epochView.epoch.status === 'TRANSFERRING' ? '下载完成，可以带回内网导入' : '本次下载任务'}</strong>
      <p>这次共 {epochView.batches.length} 批。未完成的批次可以直接继续下载，不用重新分析更新。</p>
      {canCancelDownload(epochView.epoch) &&
        <button className="danger-ghost" disabled={locked || !historyReady} onClick={() => changeTask(epochView.epoch, false)}>取消任务</button>}
    </div>}
    <div className="card sync-download-card">
      <div className="sync-download-header"><h3>下载保存位置</h3><div className="sync-destination-row"><input disabled={locked} value={destination} onChange={e => setDestination(e.target.value)} aria-label="下载保存位置" placeholder="选择移动硬盘或其他保存位置" /><button disabled={locked} onClick={chooseDestination}>浏览</button><details className="advanced-options compact-options"><summary>高级</summary><label className="inline-label">同时下载的文件数<input type="number" min="1" max="16" disabled={locked} value={concurrency} onChange={e => setConcurrency(Number(e.target.value))} /></label></details></div></div>
      {batches.length > 0 && <><div className="batch-overview"><div><span>全部批次</span><strong>{formatCount(batches.length)}</strong></div><div><span>已下载或导入</span><strong>{formatCount(finishedCount)}</strong></div><div><span>尚未完成</span><strong>{formatCount(batches.length - finishedCount)}</strong></div><div><span>失败批次</span><strong>{formatCount(failedCount)}</strong></div></div><div className="batch-toolbar"><label>筛选批次<select value={batchFilter} onChange={e => { setBatchFilter(e.target.value); setBatchPage(1) }}><option value="all">全部批次</option><option value="pending">尚未完成</option><option value="finished">已下载或导入</option><option value="failed">失败批次</option></select></label><span>显示 {filteredBatches.length ? (page - 1) * PAGE_SIZE + 1 : 0}–{Math.min(page * PAGE_SIZE, filteredBatches.length)} / {formatCount(filteredBatches.length)} 批</span></div></>}
      {batches.length ? <><div className="batch-grid">{visibleBatches.map(batch => {
        const p = progress[batch.id]; const total = p?.totalBytes ?? batch.plannedBytes; const state = p?.batch.status ?? batch.status; const finished = ['READY', 'IMPORTED'].includes(state); const done = p?.downloadedBytes ?? (finished ? total : 0); const pct = finished ? 100 : total ? Math.min(100, Math.max(0, done / total * 100)) : 0; const active = running.has(batch.id); const label = !active && state === 'DOWNLOADING' ? '等待继续下载' : !active && state === 'VERIFYING' ? '等待继续校验和打包' : statusLabel(state); const rate = active ? rates[batch.id] ?? 0 : 0; const savedProgressUnknown = !p && !finished && ['DOWNLOADING', 'VERIFYING'].includes(state)
        return <article className="batch-card" key={batch.id}><div className="batch-head"><div><strong>第 {batch.sequence} 批</strong><small>{shortID(batch.id)}</small></div><span className={`status status-${state.toLowerCase()}`}>{label}</span></div><div className="batch-stats"><span>{formatBytes(batch.plannedBytes)}</span><span>{formatCount(batch.objectCount)} 个文件</span><span>{batch.packCount} 个文件包</span></div><div className="progress" role="progressbar" aria-label={`第 ${batch.sequence} 批下载进度`} aria-valuenow={savedProgressUnknown ? undefined : Math.round(pct)} aria-valuemin={0} aria-valuemax={100}><div style={{width: `${pct}%`}} /></div><small>{savedProgressUnknown ? '尚未获取已保存的下载进度' : `${formatBytes(done)} / ${formatBytes(total)} · ${pct.toFixed(1)}%`}{p ? ` · ${p.verifiedEntries}/${p.totalEntries} 个文件已检查` : ''}</small>{active && <div className="batch-telemetry"><span>{rate > 0 ? `${formatBytes(rate)}/s` : '暂时没有新的下载进度'}</span><span>{rate > 0 && total > done ? `预计剩余 ${duration((total - done) / rate)}` : '暂时无法估算剩余时间'}</span></div>}{downloadErrors[batch.id] && <p className="error-detail" role="alert">下载已停止：{downloadErrors[batch.id]}</p>}{(p?.batch.errorText || batch.errorText) && <details className="advanced-options"><summary>查看错误详情</summary><p className="error-detail">{p?.batch.errorText || batch.errorText}</p></details>}<div className="button-row"><button onClick={() => refreshBatchProgress(batch.id, true)}>刷新</button>{active ? <button onClick={() => pause(batch.id)}>暂停</button> : (p?.batch.status ?? batch.status) === 'READY' ? <button disabled={!selectedTaskOpen || !historyReady || locked} onClick={() => redownload(batch)}>重新下载这一批</button> : <button className="primary" disabled={!selectedTaskOpen || !historyReady || locked || !['PLANNED', 'DOWNLOADING', 'VERIFYING'].includes(state)} onClick={() => download(batch)}>{state === 'DOWNLOADING' ? '继续下载' : state === 'VERIFYING' ? '继续校验和打包' : state === 'PLANNED' ? '开始下载' : state === 'IMPORTED' ? '已导入' : '无法下载'}</button>}</div></article>
      })}</div>{!filteredBatches.length && <p className="empty">没有符合条件的批次。</p>}{maxPage > 1 && <div className="batch-pagination"><button disabled={page <= 1} onClick={() => setBatchPage(page - 1)}>上一页</button><span>第 {page} / {maxPage} 页</span><button disabled={page >= maxPage} onClick={() => setBatchPage(page + 1)}>下一页</button></div>}<p className="small telemetry-note">下载速度和剩余时间仅供参考，不包括校验和打包所需的时间。</p></> : <p className="empty sync-empty">{validSource ? '选择公网下载地址后，点击“查看需要下载的更新”。' : '打开状态文件并选择软件源后，即可检查更新。'}</p>}
    </div>

    <DownloadHistory tasks={history} disabled={!historyReady || locked}
      refresh={() => void refreshHistory().catch(e => setMessage(errorText(e)))}
      open={task => void resume(task.id)} change={changeTask} />
  </section>
}
