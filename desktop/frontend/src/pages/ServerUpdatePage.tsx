import { useEffect, useMemo, useState } from 'react'
import { app, onEvent } from '../backend'
import { errorText, formatBytes, formatCount, formatCursorKind, formatStatus, formatTransferKind, shortID } from '../format'
import type { AgentOverview, DesktopTransferResult, TransferProgress, ValidatedBundle } from '../types'

type Props = { overview: AgentOverview | null }

export function ServerUpdatePage({ overview }: Props) {
  const [path, setPath] = useState('')
  const [bundle, setBundle] = useState<ValidatedBundle | null>(null)
  const [requestID, setRequestID] = useState('')
  const [chunkMiB, setChunkMiB] = useState(64)
  const [progress, setProgress] = useState<TransferProgress | null>(null)
  const [result, setResult] = useState<DesktopTransferResult | null>(null)
  const [running, setRunning] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')

  useEffect(() => onEvent<TransferProgress>('transfer-progress', p => p && setProgress(p)), [])
  const pct = useMemo(() => progress?.total ? Math.min(100, progress.transferred / progress.total * 100) : 0, [progress])

  async function choose() {
    const value = await app().PickBatchDirectory()
    if (value) { setPath(value); setBundle(null); setResult(null); setProgress(null) }
  }
  async function validate() {
    if (!path) return
    setBusy(true); setMessage(''); setResult(null)
    try { const value = await app().ValidateBatchDirectory(path); setBundle(value); setMessage('文件检查通过，可以上传。') }
    catch (e) { setBundle(null); setMessage(errorText(e)) }
    finally { setBusy(false) }
  }
  async function transfer() {
    if (!bundle) { await validate(); return }
    if (!overview?.connected) { setMessage('请先打开「服务器上的软件源」，连上服务器。'); return }
    setRunning(true); setMessage(''); setResult(null)
    try {
      const value = await app().TransferBatchDirectory(path, { chunkSize: Math.round(chunkMiB * 1024 * 1024), requestId: requestID.trim() || undefined })
      setResult(value)
      setMessage(value.workspaceTracked ? '这批数据已导入，本机状态已与服务器对账。' : '这批数据已按独立介质模式导入服务器。')
    } catch (e) { setMessage(errorText(e)) }
    finally { setRunning(false) }
  }
  async function pause() {
    if (!bundle) return
    try { await app().PauseTransfer(bundle.descriptor.batchId) } catch (e) { setMessage(errorText(e)) }
  }

  const d = bundle?.descriptor
  return <section className="page-stack">
    <div className="page-header"><div><h2>传回服务器</h2><p>先检查移动硬盘里下好的文件，再上传到服务器。中途停了可以接着传。传完后，服务器上的软件源才会更新。</p></div><span className={`connection ${overview?.connected ? 'ok' : ''}`}>{overview?.connected ? `已连接 · ${overview.baseUrl}` : '还没连接服务器'}</span></div>

    <div className="card form-grid transfer-form">
      <label className="span-2">硬盘上的下载目录<div className="path-picker"><input value={path} onChange={e => { setPath(e.target.value); setBundle(null) }} placeholder="选择刚才下载好的那一个文件夹" /><button onClick={choose}>选择文件夹</button></div></label>
      <label>上传分片 (MiB)<input type="number" min="1" max="128" value={chunkMiB} onChange={e => setChunkMiB(Number(e.target.value))} /></label>
      <label>请求编号（可选）<input value={requestID} onChange={e => setRequestID(e.target.value)} placeholder="默认 batch-<id>" /></label>
      <div className="button-row align-end"><button disabled={!path || busy || running} onClick={validate}>先检查文件</button>{running ? <button onClick={pause}>暂停</button> : <button className="primary" disabled={!bundle || !overview?.connected} onClick={transfer}>上传到服务器</button>}</div>
    </div>

    {d ? <>
      <div className="metrics-grid">
        <div className="metric"><span>第几批</span><strong>#{d.batchSequence} / {d.epochTotalBatches}</strong><small>{shortID(d.batchId)}</small></div>
        <div className="metric"><span>数据量</span><strong>{formatBytes(d.batchBytes)}</strong><small>{formatCount(d.batchObjects)} 个对象</small></div>
        <div className="metric"><span>数据包</span><strong>{d.packs.length}</strong><small>清单 {formatBytes(d.manifestSize)}</small></div>
        <div className="metric"><span>同步任务</span><strong>{shortID(d.epochId)}</strong><small>{formatCursorKind(d.baseCursor.kind)} → {formatCursorKind(d.targetCursor.kind)}</small></div>
      </div>
      <div className="card table-card"><div className="card-title"><span>数据包清单</span><span>本地文件头与清单已校验</span></div><div className="table-wrap"><table><thead><tr><th>#</th><th>数据包编号</th><th>文件</th><th>大小</th><th>条目</th><th>SHA-256</th></tr></thead><tbody>{d.packs.map(p => <tr key={p.id}><td>{p.sequence}</td><td><code>{shortID(p.id)}</code></td><td className="mono">{p.file}</td><td>{formatBytes(p.size)}</td><td>{formatCount(p.entryCount)}</td><td><small className="mono clip">{p.sha256}</small></td></tr>)}</tbody></table></div></div>
    </> : <div className="card empty panel-empty">先选择硬盘上的下载目录，再点「先检查文件」。</div>}

    {progress && <div className="card progress-card"><div className="card-title"><span>{formatTransferKind(progress.kind)}</span><span>{progress.packId ? shortID(progress.packId) : '清单'}</span></div><div className="progress"><div style={{width: `${pct}%`}} /></div><div className="progress-caption"><span>{formatBytes(progress.transferred)} / {formatBytes(progress.total)}</span><strong>{pct.toFixed(1)}%</strong></div></div>}

    {result && <div className="card success-card"><h3>服务器导入完成</h3><p>{result.workspaceTracked ? '该分批属于当前工作区；本机状态已按服务器真实进度更新。' : '该分批未在本机工作区登记，已按自描述介质独立导入。'}</p><code>{formatStatus(result.local?.remote.status.session.status ?? result.standalone?.status.session.status ?? 'BATCH_IMPORTED')}</code></div>}
    {message && <div className="notice">{message}</div>}
  </section>
}
