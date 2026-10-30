// 互联网同步页可选的国内镜像和官方源。列表存在本机，可增删。

export type UpstreamFamily = 'debian' | 'ubuntu' | 'ports' | 'pypi' | 'maven'

export type UpstreamPreset = {
  id: string
  name: string
  url: string
  family: UpstreamFamily
}

const storageKey = 'airgap-upstream-presets'

export const builtinUpstreams: UpstreamPreset[] = [
  { id: 'debian-official', name: 'Debian 官方', url: 'https://deb.debian.org/debian', family: 'debian' },
  { id: 'debian-tuna', name: '清华 Debian', url: 'https://mirrors.tuna.tsinghua.edu.cn/debian', family: 'debian' },
  { id: 'debian-aliyun', name: '阿里云 Debian', url: 'https://mirrors.aliyun.com/debian', family: 'debian' },
  { id: 'debian-ustc', name: '中科大 Debian', url: 'https://mirrors.ustc.edu.cn/debian', family: 'debian' },
  { id: 'debian-huawei', name: '华为云 Debian', url: 'https://mirrors.huaweicloud.com/debian', family: 'debian' },
  { id: 'ubuntu-official', name: 'Ubuntu 官方', url: 'http://archive.ubuntu.com/ubuntu', family: 'ubuntu' },
  { id: 'ubuntu-tuna', name: '清华 Ubuntu', url: 'https://mirrors.tuna.tsinghua.edu.cn/ubuntu', family: 'ubuntu' },
  { id: 'ubuntu-aliyun', name: '阿里云 Ubuntu', url: 'https://mirrors.aliyun.com/ubuntu', family: 'ubuntu' },
  { id: 'ubuntu-ustc', name: '中科大 Ubuntu', url: 'https://mirrors.ustc.edu.cn/ubuntu', family: 'ubuntu' },
  { id: 'ubuntu-huawei', name: '华为云 Ubuntu', url: 'https://mirrors.huaweicloud.com/ubuntu', family: 'ubuntu' },
  { id: 'ports-official', name: 'Ubuntu Ports 官方', url: 'http://ports.ubuntu.com/ubuntu-ports', family: 'ports' },
  { id: 'ports-tuna', name: '清华 Ubuntu Ports', url: 'https://mirrors.tuna.tsinghua.edu.cn/ubuntu-ports', family: 'ports' },
  { id: 'pypi-official', name: 'PyPI 官方', url: 'https://pypi.org/simple', family: 'pypi' },
  { id: 'pypi-tuna', name: '清华 PyPI', url: 'https://pypi.tuna.tsinghua.edu.cn/simple', family: 'pypi' },
  { id: 'pypi-aliyun', name: '阿里云 PyPI', url: 'https://mirrors.aliyun.com/pypi/simple', family: 'pypi' },
  { id: 'pypi-ustc', name: '中科大 PyPI', url: 'https://mirrors.ustc.edu.cn/pypi/simple', family: 'pypi' },
  { id: 'maven-central', name: 'Maven Central', url: 'https://repo1.maven.org/maven2', family: 'maven' },
  { id: 'maven-aliyun', name: '阿里云 Maven', url: 'https://maven.aliyun.com/repository/public', family: 'maven' },
  { id: 'maven-huawei', name: '华为云 Maven', url: 'https://repo.huaweicloud.com/repository/maven', family: 'maven' },
]

export function familiesFor(source?: { type?: string; name?: string; publicUrl?: string; rootPath?: string }): UpstreamFamily[] {
  const blob = `${source?.type || ''} ${source?.name || ''} ${source?.publicUrl || ''} ${source?.rootPath || ''}`.toLowerCase()
  if (blob.includes('pypi')) return ['pypi']
  if (blob.includes('maven')) return ['maven']
  if (blob.includes('ubuntu-ports')) return ['ports']
  if (blob.includes('ubuntu')) return ['ubuntu']
  if (blob.includes('debin') || blob.includes('debian')) return ['debian']
  if (source?.type === 'apt') return ['debian', 'ubuntu', 'ports']
  return ['debian', 'ubuntu', 'ports', 'pypi', 'maven']
}

export function loadUpstreams(): UpstreamPreset[] {
  const raw = localStorage.getItem(storageKey)
  if (!raw) return builtinUpstreams.map(item => ({ ...item }))
  try {
    const parsed = JSON.parse(raw) as UpstreamPreset[]
    if (!Array.isArray(parsed)) return builtinUpstreams.map(item => ({ ...item }))
    return parsed.filter(item => item && item.id && item.name && item.url && item.family)
  } catch {
    return builtinUpstreams.map(item => ({ ...item }))
  }
}

export function saveUpstreams(items: UpstreamPreset[]) {
  localStorage.setItem(storageKey, JSON.stringify(items))
}
