import { useState } from 'react'

// 隐藏状态按客户端、服务器及列表区分，保留后台任务和日志。
export function useRecordList(scope: string) {
  const key = 'airgap-hidden:' + scope
  const [,refresh] = useState(0)
  const hidden = new Set<string>(JSON.parse(localStorage.getItem(key) || '[]'))
  function hide(ids: string[]) {
    for (const id of ids) hidden.add(id)
    localStorage.setItem(key, JSON.stringify([...hidden]))
    refresh(n => n+1)
  }
  return { visible: (id: string) => !hidden.has(id), hide }
}
