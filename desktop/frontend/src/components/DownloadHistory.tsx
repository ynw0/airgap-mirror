import { formatBytes, formatCount, formatDate, shortID, statusLabel } from '../format'
import { useRecordList } from './useRecordList'
import type { Epoch } from '../types'

export function canCancelDownload(task: Epoch) {
  return task.status === 'PLANNED' || task.status === 'DOWNLOADING' || task.status === 'TRANSFERRING'
}

type Props = {
  tasks: Epoch[]
  disabled: boolean
  refresh: () => void
  open: (task: Epoch) => void
  change: (task: Epoch) => void
}

export function DownloadHistory({ tasks, disabled, refresh, open, change }: Props) {
  const list = useRecordList('downloads')
  tasks = tasks.filter(t => list.visible(t.id))
  const ended = tasks.filter(t => ['COMPLETE','FAILED','CANCELLED'].includes(t.status))
  return <details className="secondary-section">
    <summary>历史下载任务</summary>
    <div className="secondary-section-body"><div className="card table-card">
      <div className="card-title"><span>{formatCount(tasks.length)} 项任务</span><button disabled={disabled} onClick={refresh}>刷新</button><button disabled={disabled || !ended.length} onClick={() => list.hide(ended.map(t=>t.id))}>清空已结束记录</button></div>
      <div className="table-wrap"><table>
        <thead><tr><th>任务编号</th><th>状态</th><th>版本变化</th><th>数据量</th><th>批次</th><th>创建时间</th><th>操作</th></tr></thead>
        <tbody>{tasks.length ? tasks.map(task => {
          const cancellable = canCancelDownload(task)
          return <tr key={task.id}>
            <td><code>{shortID(task.id)}</code></td>
            <td><span className={`status status-${task.status.toLowerCase()}`}>{statusLabel(task.status)}</span></td>
            <td><small className="mono clip">{task.baseCursor.value} → {task.targetCursor.value}</small></td>
            <td>{formatBytes(task.totalBytes)}<small>{formatCount(task.totalObjects)} 个文件</small></td>
            <td>{task.totalBatches}</td>
            <td>{formatDate(task.createdAt)}</td>
            <td><div className="button-row">
              <button disabled={disabled} onClick={() => open(task)}>查看</button>
              {(cancellable || ended.includes(task)) && <button className="danger-ghost" disabled={disabled} onClick={() => cancellable ? change(task) : list.hide([task.id])}>{cancellable ? '取消任务' : '移除记录'}</button>}
            </div></td>
          </tr>
        }) : <tr><td colSpan={7} className="empty">暂无历史下载任务。</td></tr>}</tbody>
      </table></div>
    </div></div>
  </details>
}
