// 记住正在清点的任务。页面切走以后仍能在完成时通知。

const storageKey = 'airgap-inventory-watch'

export type WatchedInventory = { id: string; name: string; status: string }

export function loadWatched(): WatchedInventory[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(storageKey) || '[]') as WatchedInventory[]
    return Array.isArray(parsed) ? parsed.filter(item => item && item.id && item.name) : []
  } catch {
    return []
  }
}

export function saveWatched(items: WatchedInventory[]) {
  localStorage.setItem(storageKey, JSON.stringify(items))
}

export function trackInventory(id: string, name: string) {
  const items = loadWatched().filter(item => item.id !== id)
  items.push({ id, name, status: 'QUEUED' })
  saveWatched(items)
}
