// 按系统、架构、版本、环境生成客户端配置脚本，并提供下载。
;(function () {
  const versions = {
    ubuntu: ['focal', 'jammy', 'noble', 'plucky', 'questing', 'resolute'],
    debian: ['bookworm', 'trixie'],
    windows: ['10', '11']
  }

  function baseSuite(suite) {
    return String(suite || '').replace(/-(updates|security|backports|proposed)$/, '')
  }

  function repoOf(url) {
    const path = String(url || '')
    if (path.includes('ubuntu-ports')) return 'ports'
    if (path.includes('ubuntu-ppa')) return 'ppa'
    if (path.includes('/ros')) return 'ros'
    if (path.includes('ubuntu')) return 'ubuntu'
    if (path.includes('debin') || path.includes('debian')) return 'debian'
    return 'other'
  }

  function hostOf(url) {
    try { return new URL(url).host } catch (e) { return '' }
  }

  function keyBlock(key) {
    return "install -d -m 0755 /etc/apt/keyrings\n" +
      "cat > /etc/apt/keyrings/airgap-mirror.gpg.tmp <<'AIRGAP_APT_KEY'\n" +
      key.trim() + "\nAIRGAP_APT_KEY\n" +
      "gpg --dearmor --yes -o /etc/apt/keyrings/airgap-mirror.gpg /etc/apt/keyrings/airgap-mirror.gpg.tmp\n" +
      "rm -f /etc/apt/keyrings/airgap-mirror.gpg.tmp\n" +
      "chmod 0644 /etc/apt/keyrings/airgap-mirror.gpg\n"
  }

  function aptLines(rows, arch) {
    const rank = { '': 0, updates: 1, security: 2, backports: 3, proposed: 4 }
    const sorted = rows.slice().sort(function (a, b) {
      const as = String(a.suite || '')
      const bs = String(b.suite || '')
      const ak = as.includes('-') ? as.slice(as.indexOf('-') + 1) : ''
      const bk = bs.includes('-') ? bs.slice(bs.indexOf('-') + 1) : ''
      return (rank[ak] ?? 9) - (rank[bk] ?? 9)
    })
    return sorted.map(function (src) {
      return 'deb [arch=' + arch + ' signed-by=/etc/apt/keyrings/airgap-mirror.gpg] ' +
        src.publicUrl + ' ' + src.suite + ' ' + src.components.join(' ')
    }).join('\n')
  }

  function pickApt(sources, os, arch, version) {
    const rows = sources.filter(function (src) {
      return src.enabled && src.publicUrl && src.suite && src.components && src.components.length && baseSuite(src.suite) === version
    })
    const kinds = {}
    rows.forEach(function (src) { kinds[repoOf(src.publicUrl)] = true })
    const kindNames = Object.keys(kinds)
    if (kindNames.length === 1 && kindNames[0] !== 'ubuntu' && kindNames[0] !== 'ports' && kindNames[0] !== 'debian') return rows
    if (os === 'debian') return rows.filter(function (src) { return repoOf(src.publicUrl) === 'debian' })
    if (arch !== 'amd64') {
      const ports = rows.filter(function (src) { return repoOf(src.publicUrl) === 'ports' })
      if (ports.length) return ports
    }
    return rows.filter(function (src) { return repoOf(src.publicUrl) === 'ubuntu' })
  }

  function aptScript(rows, arch, key, windows) {
    const lines = aptLines(rows, arch)
    const body = "#!/bin/sh\nset -eu\n" +
      (windows ? "# 在 Windows 的 Ubuntu 子系统里运行。\n" : "") +
      "if [ \"$(id -u)\" -ne 0 ]; then echo '请用 sudo 运行'; exit 1; fi\n" +
      keyBlock(key) +
      "install -d -m 0755 /etc/apt/sources.list.d\n" +
      "cat > /etc/apt/sources.list.d/airgap-mirror.list <<'EOF'\n" + lines + "\nEOF\n" +
      "apt-get update\n"
    return body
  }

  function pypiIndex(url) {
    const value = String(url || '').replace(/\/$/, '')
    return value.endsWith('/simple') ? value : value + '/simple'
  }

  function pypiScript(src, windows) {
    const index = pypiIndex(src.publicUrl)
    const host = hostOf(src.publicUrl)
    if (windows) {
      return "$dir = Join-Path $env:APPDATA 'pip'\n" +
        "New-Item -ItemType Directory -Force -Path $dir | Out-Null\n" +
        "@'\n[global]\nindex-url = " + index + "\ntrusted-host = " + host + "\n'@ | Set-Content -Encoding ascii (Join-Path $dir 'pip.ini')\n" +
        "Write-Output 'pip 已改用内网源'\n"
    }
    return "#!/bin/sh\nset -eu\nmkdir -p \"$HOME/.config/pip\"\ncat > \"$HOME/.config/pip/pip.conf\" <<EOF\n[global]\nindex-url = " + index + "\ntrusted-host = " + host + "\nEOF\necho 'pip 已改用内网源'\n"
  }

  function mavenScript(src, windows) {
    const xml = "<settings>\n  <mirrors>\n    <mirror>\n      <id>airgap</id>\n      <url>" + src.publicUrl + "</url>\n      <mirrorOf>*</mirrorOf>\n    </mirror>\n  </mirrors>\n</settings>\n"
    if (windows) {
      return "$dir = Join-Path $env:USERPROFILE '.m2'\nNew-Item -ItemType Directory -Force -Path $dir | Out-Null\n@'\n" + xml + "'@ | Set-Content -Encoding utf8 (Join-Path $dir 'settings.xml')\nWrite-Output 'Maven 已改用内网源'\n"
    }
    return "#!/bin/sh\nset -eu\nmkdir -p \"$HOME/.m2\"\ncat > \"$HOME/.m2/settings.xml\" <<'EOF'\n" + xml + "EOF\necho 'Maven 已改用内网源'\n"
  }

  function build(choice, sources, key) {
    const env = choice.env
    if (env === 'apt') {
      if (!key || key.indexOf('BEGIN PGP PUBLIC KEY BLOCK') < 0) throw new Error('服务器上还没有 APT 公钥')
      const rows = pickApt(sources, choice.os, choice.arch, choice.version)
      if (!rows.length) throw new Error('没有 ' + choice.version + ' / ' + choice.arch + ' 的 APT 源')
      const windows = choice.os === 'windows'
      return { name: 'airgap-' + choice.os + '-' + choice.version + '-' + choice.arch + '-apt.sh', text: aptScript(rows, choice.arch, key, windows) }
    }
    const type = env === 'python' ? 'pypi' : 'maven'
    const hit = sources.find(function (src) { return src.enabled && src.type === type && src.publicUrl })
    if (!hit) throw new Error(env === 'python' ? '没有可用的 Python 源' : '没有可用的 Maven 源')
    const windows = choice.os === 'windows'
    if (env === 'python') return { name: windows ? 'airgap-pip.ps1' : 'airgap-pip.sh', text: pypiScript(hit, windows) }
    return { name: windows ? 'airgap-maven.ps1' : 'airgap-maven.sh', text: mavenScript(hit, windows) }
  }

  function scoped(sources, focus, env) {
    if (!focus) return sources
    const sameType = (env === 'apt' && focus.type === 'apt') || (env === 'python' && focus.type === 'pypi') || (env === 'maven' && focus.type === 'maven')
    if (!sameType) return sources
    if (env !== 'apt') return sources.filter(function (src) { return src.publicUrl === focus.publicUrl })
    return sources.filter(function (src) { return src.publicUrl === focus.publicUrl })
  }

  function ensureDialog() {
    if (document.querySelector('#scriptDialog')) return
    const style = document.createElement('style')
    style.textContent = '#scriptDialog{position:fixed;inset:0;background:rgba(0,0,0,.45);display:flex;align-items:center;justify-content:center;z-index:20}#scriptDialog form{background:var(--card,#fff);color:var(--text,#111);border:1px solid var(--line,#ccc);padding:20px;border-radius:12px;min-width:280px;display:grid;gap:10px}#scriptDialog label{display:grid;gap:4px;font-size:14px}#scriptDialog select{font:inherit;padding:8px}#scriptDialog.hidden{display:none}'
    document.head.appendChild(style)
    const box = document.createElement('div')
    box.id = 'scriptDialog'
    box.className = 'hidden'
    box.innerHTML = '<form><h2>下载配置脚本</h2><label>系统<select name="os"><option value="ubuntu">Ubuntu</option><option value="debian">Debian</option><option value="windows">Windows</option></select></label><label>架构<select name="arch"><option value="amd64">amd64</option><option value="arm64">arm64</option><option value="armhf">armhf</option></select></label><label>版本<select name="version"></select></label><label>环境<select name="env"><option value="apt">APT 软件源</option><option value="python">Python</option><option value="maven">Maven</option></select></label><p class="hint"></p><div><button type="submit" class="primary">下载</button> <button type="button" data-close>关闭</button></div></form>'
    document.body.appendChild(box)
  }

  function fillVersions(select, os, preferred) {
    const list = (versions[os] || []).slice()
    if (preferred && list.indexOf(preferred) < 0) list.unshift(preferred)
    select.innerHTML = list.map(function (item) { return '<option value="' + item + '">' + item + '</option>' }).join('')
    if (preferred && list.indexOf(preferred) >= 0) select.value = preferred
  }

  function open(options) {
    ensureDialog()
    const dialog = document.querySelector('#scriptDialog')
    const form = dialog.querySelector('form')
    const hint = dialog.querySelector('.hint')
    const focus = options.focus || null
    const os = form.elements.os
    const version = form.elements.version
    const env = form.elements.env
    if (focus && focus.type === 'pypi') env.value = 'python'
    else if (focus && focus.type === 'maven') env.value = 'maven'
    else env.value = 'apt'
    const preferred = focus && focus.suite ? baseSuite(focus.suite) : ''
    if (preferred && versions.debian.indexOf(preferred) >= 0) os.value = 'debian'
    else if (focus && focus.type === 'apt' && repoOf(focus.publicUrl) === 'debian') os.value = 'debian'
    else if (os.value === 'windows' && env.value === 'apt') os.value = 'ubuntu'
    fillVersions(version, os.value, preferred)
    hint.textContent = '下载后直接运行。APT 脚本会写入钥匙和软件源并执行 apt-get update。'
    os.onchange = function () { fillVersions(version, os.value, preferred) }
    form.onsubmit = function (event) {
      event.preventDefault()
      try {
        const choice = { os: os.value, arch: form.elements.arch.value, version: version.value, env: env.value }
        const file = build(choice, scoped(options.sources || [], focus, choice.env), options.key || '')
        const blob = new Blob([file.text], { type: 'text/plain;charset=utf-8' })
        const link = document.createElement('a')
        link.href = URL.createObjectURL(blob)
        link.download = file.name
        link.click()
        URL.revokeObjectURL(link.href)
        dialog.classList.add('hidden')
      } catch (e) {
        hint.textContent = e.message || String(e)
      }
    }
    dialog.querySelector('[data-close]').onclick = function () { dialog.classList.add('hidden') }
    dialog.classList.remove('hidden')
  }

  window.AirgapSetup = { open: open }
})()
