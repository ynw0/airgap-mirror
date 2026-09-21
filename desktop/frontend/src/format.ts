const statusLabels: Record<string, string> = {
  PLANNED: '已规划',
  DOWNLOADING: '下载中',
  VERIFYING: '校验中',
  READY: '就绪',
  TRANSFERRING: '传输中',
  IMPORTING: '导入中',
  IMPORTED: '已导入',
  PUBLISHABLE: '可发布',
  PUBLISHED: '已发布',
  COMPLETE: '已完成',
  COMPLETED: '已完成',
  FAILED: '失败',
  CANCELLED: '已取消',
  QUEUED: '排队中',
  RUNNING: '运行中',
  BATCH_IMPORTED: '批次已导入',
}

const cursorKindLabels: Record<string, string> = {
  'apt-subset-v1': 'APT 子集',
  'pypi-subset-v1': 'PyPI 子集',
  'npm-update-seq': 'npm 序号',
  'maven-index-sha256': 'Maven 索引',
  'maven-central-dependency-set': 'Maven 依赖集',
}

const jobKindLabels: Record<string, string> = {
  INVENTORY: '清点',
  GC: '回收',
}

const transferKindLabels: Record<string, string> = {
  manifest: '清单',
  pack: '数据包',
  'pack-committed': '数据包已提交',
}

const sourceTypeLabels: Record<string, string> = {
  apt: 'APT',
  pypi: 'PyPI',
  npm: 'npm',
  maven: 'Maven',
}

const providerLabels: Record<string, string> = {
  'apt-generic': '通用 APT',
  pypi: 'PyPI',
  npmjs: 'npmjs',
  'maven-generic': '通用 Maven',
  'maven-central': 'Maven Central',
}

export function formatStatus(status?: string): string {
  if (!status) return '—'
  return statusLabels[status] ?? status
}

export function formatCursorKind(kind?: string): string {
  if (!kind) return '—'
  return cursorKindLabels[kind] ?? kind
}

export function formatJobKind(kind?: string): string {
  if (!kind) return '—'
  return jobKindLabels[kind] ?? kind
}

export function formatTransferKind(kind?: string): string {
  if (!kind) return '—'
  return transferKindLabels[kind] ?? kind
}

export function formatSourceType(type?: string): string {
  if (!type) return '—'
  return sourceTypeLabels[type] ?? type
}

export function formatProvider(provider?: string): string {
  if (!provider) return '—'
  return providerLabels[provider] ?? provider
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value < 0) return '—'
  if (value === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let n = value
  let i = 0
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++ }
  return `${n >= 100 || i === 0 ? n.toFixed(0) : n.toFixed(2)} ${units[i]}`
}

export function formatCount(value: number): string {
  return Number.isFinite(value) ? new Intl.NumberFormat('zh-CN').format(value) : '—'
}

export function formatDate(value?: string): string {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN')
}

export function shortID(value?: string): string {
  if (!value) return '—'
  return value.length <= 14 ? value : `${value.slice(0, 8)}…${value.slice(-4)}`
}

export function errorText(error: unknown): string {
  if (error instanceof Error) return error.message
  if (typeof error === 'string') return error
  try { return JSON.stringify(error) } catch { return String(error) }
}
