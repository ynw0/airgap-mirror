import { useMemo, useState } from 'react'
import type { Source, SourceInput, SourceType } from '../types'

type Kind = 'apt' | 'pypi' | 'npm' | 'maven-generic' | 'maven-central'

type Coordinate = {
  groupId: string
  artifactId: string
  version: string
  packaging: string
  classifier: string
}

type Props = {
  source: Source | null
  busy: boolean
  onCancel: () => void
  onSubmit: (input: SourceInput) => Promise<void>
}

const kinds: Array<{ id: Kind; label: string; type: SourceType; provider: string }> = [
  { id: 'apt', label: 'APT', type: 'apt', provider: 'apt-generic' },
  { id: 'pypi', label: 'PyPI', type: 'pypi', provider: 'pypi' },
  { id: 'npm', label: 'npm', type: 'npm', provider: 'npmjs' },
  { id: 'maven-generic', label: 'Maven Generic', type: 'maven', provider: 'maven-generic' },
  { id: 'maven-central', label: 'Maven Central', type: 'maven', provider: 'maven-central' },
]

function asObject(value: unknown): Record<string, unknown> {
  if (typeof value === 'string') {
    try {
      const parsed = JSON.parse(value)
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return parsed as Record<string, unknown>
    } catch { /* 非 JSON 字符串按空对象处理，提交时由 Agent ValidateConfig 拒绝 */ }
    return {}
  }
  if (value && typeof value === 'object' && !Array.isArray(value)) return value as Record<string, unknown>
  return {}
}

function kindOf(type: string, provider: string): Kind {
  const found = kinds.find(k => k.type === type && k.provider === provider)
  return found?.id ?? 'apt'
}

function emptyCoordinate(): Coordinate {
  return { groupId: '', artifactId: '', version: '', packaging: 'jar', classifier: '' }
}

function coordinatesFrom(config: Record<string, unknown>): Coordinate[] {
  const raw = config.coordinates
  if (!Array.isArray(raw) || raw.length === 0) return [emptyCoordinate()]
  return raw.map(item => {
    const row = (item && typeof item === 'object') ? item as Record<string, unknown> : {}
    return {
      groupId: String(row.groupId ?? ''),
      artifactId: String(row.artifactId ?? ''),
      version: String(row.version ?? ''),
      packaging: String(row.packaging ?? 'jar') || 'jar',
      classifier: String(row.classifier ?? ''),
    }
  })
}

function listField(value: unknown, fallback = ''): string {
  if (Array.isArray(value)) return value.map(v => String(v).trim()).filter(Boolean).join(', ')
  if (typeof value === 'string') return value
  return fallback
}

function parseList(value: string): string[] {
  return value.split(/[,\s]+/).map(v => v.trim()).filter(Boolean)
}

export function SourceEditor({ source, busy, onCancel, onSubmit }: Props) {
  const editing = !!source
  const initial = asObject(source?.config)
  const [kind, setKind] = useState<Kind>(source ? kindOf(source.type, source.provider) : 'apt')
  const [name, setName] = useState(source?.name ?? '')
  const [upstreamUrl, setUpstreamUrl] = useState(source?.upstreamUrl ?? '')
  const [rootPath, setRootPath] = useState(source?.rootPath ?? '')
  const [publicUrl, setPublicUrl] = useState(source?.publicUrl ?? '')
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  const [suite, setSuite] = useState(String(initial.suite ?? 'bookworm'))
  const [releaseMode, setReleaseMode] = useState(String(initial.releaseMode ?? 'inrelease'))
  const [gcOwnsPool, setGcOwnsPool] = useState(initial.gcOwnsPool === true)
  const [architectures, setArchitectures] = useState(listField(initial.architectures, 'amd64'))
  const [components, setComponents] = useState(listField(initial.components, 'main'))
  const [includeSource, setIncludeSource] = useState(initial.includeSource === true)
  const [signingKeyFile, setSigningKeyFile] = useState(String(initial.signingKeyFile ?? ''))
  const [platforms, setPlatforms] = useState(listField(initial.platforms))
  const [includeSdist, setIncludeSdist] = useState(initial.includeSdist === true)
  const [replicationUrl, setReplicationUrl] = useState(String(initial.replicationUrl ?? 'https://replicate.npmjs.com/registry'))
  const [changePageSize, setChangePageSize] = useState(Number(initial.changePageSize ?? 10000))
  const [allDocsPageSize, setAllDocsPageSize] = useState(Number(initial.allDocsPageSize ?? 10000))
  const [indexUrl, setIndexUrl] = useState(String(initial.indexUrl ?? ''))
  const [inventoryMode, setInventoryMode] = useState(String(initial.inventoryMode ?? 'filesystem'))
  const [coordinates, setCoordinates] = useState<Coordinate[]>(coordinatesFrom(initial))

  const spec = useMemo(() => kinds.find(k => k.id === kind) ?? kinds[0], [kind])

  function changeKind(next: Kind) {
    setKind(next)
    if (editing) return
    if (next === 'apt') { setSuite('bookworm'); setReleaseMode('inrelease'); setGcOwnsPool(false); setArchitectures('amd64'); setComponents('main'); setIncludeSource(false); setSigningKeyFile('') }
    if (next === 'pypi') { setPlatforms(''); setIncludeSdist(false) }
    if (next === 'npm') { setReplicationUrl('https://replicate.npmjs.com/registry'); setChangePageSize(10000); setAllDocsPageSize(10000) }
    if (next === 'maven-generic') { setInventoryMode('filesystem') }
    if (next === 'maven-central' && coordinates.length === 0) setCoordinates([emptyCoordinate()])
  }

  function config(): unknown {
    switch (kind) {
      case 'apt':
        return {
          suite: suite.trim(),
          releaseMode,
          gcOwnsPool,
          architectures: parseList(architectures),
          components: parseList(components),
          includeSource,
          signingKeyFile: signingKeyFile.trim(),
        }
      case 'pypi':
        return { platforms: parseList(platforms), includeSdist }
      case 'npm':
        return { replicationUrl: replicationUrl.trim(), changePageSize, allDocsPageSize }
      case 'maven-generic':
        return { indexUrl: indexUrl.trim(), inventoryMode: inventoryMode.trim() }
      case 'maven-central':
        return {
          mode: 'dependency-set',
          coordinates: coordinates
            .map(c => ({
              groupId: c.groupId.trim(),
              artifactId: c.artifactId.trim(),
              version: c.version.trim(),
              packaging: c.packaging.trim() || 'jar',
              ...(c.classifier.trim() ? { classifier: c.classifier.trim() } : {}),
            }))
            .filter(c => c.groupId || c.artifactId || c.version),
        }
    }
  }

  async function submit() {
    await onSubmit({
      ...(source?.id ? { id: source.id } : {}),
      name: name.trim(),
      type: spec.type,
      provider: spec.provider,
      upstreamUrl: upstreamUrl.trim(),
      rootPath: rootPath.trim(),
      publicUrl: publicUrl.trim(),
      enabled,
      config: config(),
    })
  }

  return <div className="card source-editor">
    <div className="card-title">
      <span>{editing ? '编辑源' : '新建源'}</span>
      {source ? <code>{source.id}</code> : <span>提交后由 Agent 分配 ID</span>}
    </div>
    <div className="form-grid source-form">
      <label>名称<input value={name} onChange={e => setName(e.target.value)} /></label>
      <label>类型
        <select value={kind} onChange={e => changeKind(e.target.value as Kind)}>
          {kinds.map(k => <option key={k.id} value={k.id}>{k.label} · {k.provider}</option>)}
        </select>
      </label>
      <label className="checkbox">启用
        <input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} />
      </label>
      <label className="span-2">上游 URL<input value={upstreamUrl} onChange={e => setUpstreamUrl(e.target.value)} placeholder={
        kind === 'apt' ? 'https://deb.debian.org/debian' :
        kind === 'pypi' ? 'https://pypi.org/simple' :
        kind === 'npm' ? 'https://registry.npmjs.org' :
        kind === 'maven-central' ? 'https://repo.maven.apache.org/maven2' :
        'https://upstream.example/repository'
      } /></label>
      <label>仓库 rootPath<input value={rootPath} onChange={e => setRootPath(e.target.value)} placeholder="/srv/mirror/..." /></label>
      <label className="span-2">内网 publicUrl<input value={publicUrl} onChange={e => setPublicUrl(e.target.value)} placeholder="https://repo.internal/..." /></label>
      {kind === 'apt' && <>
        <label>suite<input value={suite} onChange={e => setSuite(e.target.value)} /></label>
        <label>releaseMode
          <select value={releaseMode} onChange={e => setReleaseMode(e.target.value)}>
            <option value="inrelease">inrelease</option>
            <option value="detached">detached</option>
          </select>
        </label>
        <label className="checkbox">gcOwnsPool
          <input type="checkbox" checked={gcOwnsPool} onChange={e => setGcOwnsPool(e.target.checked)} />
        </label>
        <label>architectures<input value={architectures} onChange={e => setArchitectures(e.target.value)} placeholder="amd64,all" /></label>
        <label>components<input value={components} onChange={e => setComponents(e.target.value)} placeholder="main,contrib" /></label>
        <label className="checkbox">includeSource
          <input type="checkbox" checked={includeSource} onChange={e => setIncludeSource(e.target.checked)} />
        </label>
        <label className="span-2">signingKeyFile<input value={signingKeyFile} onChange={e => setSigningKeyFile(e.target.value)} placeholder="/etc/airgap-mirror/apt.key" /></label>
      </>}
      {kind === 'pypi' && <>
        <label className="span-2">platforms<input value={platforms} onChange={e => setPlatforms(e.target.value)} placeholder="manylinux2014_x86_64,any" /></label>
        <label className="checkbox">includeSdist
          <input type="checkbox" checked={includeSdist} onChange={e => setIncludeSdist(e.target.checked)} />
        </label>
      </>}
      {kind === 'npm' && <>
        <label className="span-2">replicationUrl<input value={replicationUrl} onChange={e => setReplicationUrl(e.target.value)} /></label>
        <label>changePageSize<input type="number" min={1} max={10000} value={changePageSize} onChange={e => setChangePageSize(Number(e.target.value))} /></label>
        <label>allDocsPageSize<input type="number" min={1} max={10000} value={allDocsPageSize} onChange={e => setAllDocsPageSize(Number(e.target.value))} /></label>
      </>}
      {kind === 'maven-generic' && <>
        <label className="span-2">indexUrl<input value={indexUrl} onChange={e => setIndexUrl(e.target.value)} placeholder="https://upstream.example/mirror-index.ndjson" /></label>
        <label>inventoryMode
          <select value={inventoryMode} onChange={e => setInventoryMode(e.target.value)}>
            <option value="filesystem">filesystem</option>
          </select>
        </label>
      </>}
    </div>
    {kind === 'maven-central' && <div className="coord-block">
      <div className="card-title"><span>dependency-set coordinates</span><button type="button" onClick={() => setCoordinates(prev => [...prev, emptyCoordinate()])}>添加坐标</button></div>
      <div className="table-wrap"><table><thead><tr><th>groupId</th><th>artifactId</th><th>version</th><th>packaging</th><th>classifier</th><th></th></tr></thead>
        <tbody>{coordinates.map((c, i) => <tr key={i}>
          <td><input value={c.groupId} onChange={e => setCoordinates(prev => prev.map((x, n) => n === i ? { ...x, groupId: e.target.value } : x))} /></td>
          <td><input value={c.artifactId} onChange={e => setCoordinates(prev => prev.map((x, n) => n === i ? { ...x, artifactId: e.target.value } : x))} /></td>
          <td><input value={c.version} onChange={e => setCoordinates(prev => prev.map((x, n) => n === i ? { ...x, version: e.target.value } : x))} /></td>
          <td><input value={c.packaging} onChange={e => setCoordinates(prev => prev.map((x, n) => n === i ? { ...x, packaging: e.target.value } : x))} /></td>
          <td><input value={c.classifier} onChange={e => setCoordinates(prev => prev.map((x, n) => n === i ? { ...x, classifier: e.target.value } : x))} /></td>
          <td><button type="button" className="danger-ghost" disabled={coordinates.length === 1} onClick={() => setCoordinates(prev => prev.filter((_, n) => n !== i))}>删除</button></td>
        </tr>)}</tbody>
      </table></div>
    </div>}
    <div className="button-row">
      <button className="primary" disabled={busy} onClick={() => void submit()}>{editing ? '保存' : '创建'}</button>
      <button disabled={busy} onClick={onCancel}>取消</button>
    </div>
  </div>
}
