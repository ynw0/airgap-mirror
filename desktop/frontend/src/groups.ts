import type { AgentSourceView } from './types'

// 同一仓库目录下的套件归成一组，避免每个套件占一行。
export function groupByRoot(rows: AgentSourceView[]) {
  const map = new Map<string, AgentSourceView[]>()
  for (const row of rows) {
    const key = row.source.rootPath || row.source.id
    const list = map.get(key)
    if (list) list.push(row)
    else map.set(key, [row])
  }
  return [...map.values()].map(items => {
    items.sort((a, b) => a.source.name.localeCompare(b.source.name, 'zh'))
    return { path: items[0].source.rootPath || items[0].source.name, items }
  })
}
