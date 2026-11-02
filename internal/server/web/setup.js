// 按发行版代号归类并生成客户端配置脚本。Ubuntu 与 Debian 分开，版本带发行号。
;(function () {
  const ubuntuRelease = {
    lucid: '10.04', maverick: '10.10', natty: '11.04', oneiric: '11.10', precise: '12.04', quantal: '12.10',
    raring: '13.04', saucy: '13.10', trusty: '14.04', utopic: '14.10', vivid: '15.04', wily: '15.10',
    xenial: '16.04', yakkety: '16.10', zesty: '17.04', artful: '17.10', bionic: '18.04', cosmic: '18.10',
    disco: '19.04', eoan: '19.10', focal: '20.04', groovy: '20.10', hirsute: '21.04', impish: '21.10',
    jammy: '22.04', kinetic: '22.10', lunar: '23.04', mantic: '23.10', noble: '24.04', oracular: '24.10',
    plucky: '25.04', questing: '25.10', resolute: '26.04'
  }
  const debianRelease = {
    squeeze: '6', wheezy: '7', jessie: '8', stretch: '9', buster: '10', bullseye: '11',
    bookworm: '12', trixie: '13', forky: '14', sid: '不稳定'
  }

  function baseSuite(suite) {
    return String(suite || '').replace(/-(updates|security|backports|proposed)$/, '')
  }

  function labelOf(code) {
    const num = ubuntuRelease[code] || debianRelease[code]
    return num ? code + '（' + num + '）' : code
  }

  function sortKey(code) {
    if (code === 'sid') return -1
    const text = ubuntuRelease[code] || debianRelease[code] || ''
    const n = parseFloat(text)
    return isFinite(n) ? n : 0
  }

  function repoKind(url) {
    const path = String(url || '')
    if (path.indexOf('ubuntu-ports') >= 0) return 'ports'
    if (path.indexOf('ubuntu-ppa') >= 0) return 'ppa'
    if (path.indexOf('/ros') >= 0) return 'ros'
    return 'archive'
  }

  function familyOf(code, url) {
    if (ubuntuRelease[code]) return 'ubuntu'
    if (debianRelease[code]) return 'debian'
    const path = String(url || '')
    if (path.indexOf('debin') >= 0 || path.indexOf('debian') >= 0) return 'debian'
    if (path.indexOf('ubuntu') >= 0) return 'ubuntu'
    return 'other'
  }

  function pocketRank(suite) {
    const code = baseSuite(suite)
    if (suite === code) return 0
    const pocket = suite.slice(code.length + 1)
    const rank = { updates: 1, security: 2, backports: 3, proposed: 4 }
    return rank[pocket] == null ? 9 : rank[pocket]
  }

  function groupVersions(suites) {
    const map = {}
    ;(suites || []).forEach(function (suite) {
      if (!suite) return
      const code = baseSuite(suite)
      if (!map[code]) map[code] = []
      if (map[code].indexOf(suite) < 0) map[code].push(suite)
    })
    return Object.keys(map).sort(function (a, b) {
      return sortKey(b) - sortKey(a) || a.localeCompare(b)
    }).map(function (code) {
      const items = map[code].slice().sort(function (a, b) {
        return pocketRank(a) - pocketRank(b) || a.localeCompare(b)
      })
      return { code: code, label: labelOf(code), suites: items }
    })
  }

  function placeName(url) {
    try {
      const parts = new URL(url).pathname.split('/').filter(Boolean)
      if (parts[parts.length - 1] === 'simple') parts.pop()
      if (parts[parts.length - 1] === 'web') parts.pop()
      if (parts.length) return parts[parts.length - 1]
    } catch (e) { /* 地址不完整时用原文 */ }
    return String(url || '')
  }

  function sections(sources) {
    const list = sources || []
    const apt = list.filter(function (src) {
      return src && src.type === 'apt' && src.enabled !== false && src.publicUrl && src.suite
    })
    function aptSection(title, os, rows, mode) {
      return {
        title: title,
        os: os,
        env: 'apt',
        mode: mode,
        sources: rows,
        versions: groupVersions(rows.map(function (src) { return src.suite }))
      }
    }
    const out = []
    const ubuntuRows = apt.filter(function (src) {
      const kind = repoKind(src.publicUrl)
      return kind !== 'ppa' && kind !== 'ros' && familyOf(baseSuite(src.suite), src.publicUrl) === 'ubuntu'
    })
    const debianRows = apt.filter(function (src) {
      const kind = repoKind(src.publicUrl)
      return kind !== 'ppa' && kind !== 'ros' && familyOf(baseSuite(src.suite), src.publicUrl) === 'debian'
    })
    const ppaRows = apt.filter(function (src) { return repoKind(src.publicUrl) === 'ppa' })
    const rosRows = apt.filter(function (src) { return repoKind(src.publicUrl) === 'ros' })
    if (ubuntuRows.length) out.push(aptSection('Ubuntu', 'ubuntu', ubuntuRows, 'os'))
    if (debianRows.length) out.push(aptSection('Debian', 'debian', debianRows, 'os'))
    if (ppaRows.length) out.push(aptSection('Ubuntu PPA', 'ubuntu', ppaRows, 'ppa'))
    if (rosRows.length) out.push(aptSection('ROS', 'ubuntu', rosRows, 'ros'))

    const byType = {}
    list.forEach(function (src) {
      if (!src || src.type === 'apt' || src.enabled === false || !src.publicUrl) return
      if (!byType[src.type]) byType[src.type] = []
      byType[src.type].push(src)
    })
    const titles = { pypi: 'Python', maven: 'Maven', conda: 'Conda', gradle: 'Gradle', jenkins: 'Jenkins' }
    const envs = { pypi: 'python', maven: 'maven', conda: 'conda', gradle: 'gradle', jenkins: 'jenkins' }
    ;['pypi', 'maven', 'conda', 'gradle', 'jenkins'].forEach(function (type) {
      const rows = byType[type]
      if (!rows || !rows.length) return
      out.push({
        title: titles[type],
        env: envs[type],
        items: rows.map(function (src) {
          return { name: placeName(src.publicUrl), address: src.publicUrl, sources: [src] }
        })
      })
    })
    return out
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
    const sorted = rows.slice().sort(function (a, b) {
      return pocketRank(a.suite) - pocketRank(b.suite) || String(a.suite).localeCompare(String(b.suite))
    })
    return sorted.map(function (src) {
      const comps = (src.components && src.components.length) ? src.components.join(' ') : 'main'
      return 'deb [arch=' + arch + ' signed-by=/etc/apt/keyrings/airgap-mirror.gpg] ' +
        src.publicUrl + ' ' + src.suite + ' ' + comps
    }).join('\n')
  }

  function richest(rows) {
    const count = {}
    rows.forEach(function (src) { count[src.publicUrl] = (count[src.publicUrl] || 0) + 1 })
    let best = rows[0].publicUrl
    rows.forEach(function (src) {
      if (count[src.publicUrl] > count[best]) best = src.publicUrl
    })
    return best
  }

  function pickApt(sources, family, arch, version, mode) {
    let rows = (sources || []).filter(function (src) {
      return src && src.enabled !== false && src.publicUrl && src.suite && baseSuite(src.suite) === version
    })
    if (mode === 'ppa') rows = rows.filter(function (src) { return repoKind(src.publicUrl) === 'ppa' })
    else if (mode === 'ros') rows = rows.filter(function (src) { return repoKind(src.publicUrl) === 'ros' })
    else {
      rows = rows.filter(function (src) {
        const kind = repoKind(src.publicUrl)
        if (kind === 'ppa' || kind === 'ros') return false
        return familyOf(baseSuite(src.suite), src.publicUrl) === family
      })
      if (arch === 'amd64') {
        const main = rows.filter(function (src) { return repoKind(src.publicUrl) !== 'ports' })
        if (main.length) rows = main
      } else {
        const ports = rows.filter(function (src) { return repoKind(src.publicUrl) === 'ports' })
        if (ports.length) rows = ports
      }
    }
    if (!rows.length) {
      const archName = arch === 'amd64' ? '64 位' : (arch === 'arm64' ? '64 位 ARM' : '32 位 ARM')
      throw new Error('没有 ' + labelOf(version) + ' 的' + archName + '源')
    }
    const url = richest(rows)
    return rows.filter(function (src) { return src.publicUrl === url })
  }

  function versionsFor(sources, family, mode) {
    const seen = {}
    ;(sources || []).forEach(function (src) {
      if (!src || !src.suite || src.enabled === false) return
      if (src.type && src.type !== 'apt') return
      const kind = repoKind(src.publicUrl)
      if (mode === 'ppa') { if (kind !== 'ppa') return }
      else if (mode === 'ros') { if (kind !== 'ros') return }
      else if (kind === 'ppa' || kind === 'ros') return
      const code = baseSuite(src.suite)
      if (family && familyOf(code, src.publicUrl) !== family && mode !== 'ppa' && mode !== 'ros') return
      seen[code] = true
    })
    return Object.keys(seen).sort(function (a, b) { return sortKey(b) - sortKey(a) || a.localeCompare(b) })
  }

  function inferMode(sources) {
    const kinds = {}
    ;(sources || []).forEach(function (src) {
      if (src && src.publicUrl && (!src.type || src.type === 'apt')) kinds[repoKind(src.publicUrl)] = true
    })
    const names = Object.keys(kinds)
    if (names.length === 1 && (names[0] === 'ppa' || names[0] === 'ros')) return names[0]
    return 'os'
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

  function condaChannels(src) {
    const base = String(src.publicUrl || '').replace(/\/$/, '')
    const rows = src.channels && src.channels.length ? src.channels : ['.']
    return rows.map(function (item) {
      if (!item || item === '.') return base
      return base + '/' + String(item).replace(/^\/+|\/+$/g, '')
    })
  }

  function condaScript(src, windows) {
    const lines = condaChannels(src).map(function (item) { return '  - ' + item }).join('\n')
    const body = "channels:\n" + lines + "\nshow_channel_urls: true\n"
    if (windows) {
      return "$dest = Join-Path $env:USERPROFILE '.condarc'\n@'\n" + body + "'@ | Set-Content -Encoding utf8 $dest\nWrite-Output 'conda 已改用内网源'\n"
    }
    return "#!/bin/sh\nset -eu\ncat > \"$HOME/.condarc\" <<'EOF'\n" + body + "EOF\necho 'conda 已改用内网源'\n"
  }

  function gradleScript(src, windows) {
    const prop = (String(src.publicUrl || '').replace(/\/$/, '') + '/distributions/').replace(/:/g, '\\:')
    if (windows) {
      return "$file = Join-Path (Get-Location) 'gradle\\wrapper\\gradle-wrapper.properties'\n" +
        "if (-not (Test-Path $file)) { Write-Error '请在 Gradle 工程目录里运行。当前目录没有 gradle\\wrapper\\gradle-wrapper.properties'; exit 1 }\n" +
        "$text = Get-Content -Raw $file\n" +
        "$text = $text.Replace('https\\://services.gradle.org/distributions/', '" + prop + "')\n" +
        "$text = $text.Replace('http\\://services.gradle.org/distributions/', '" + prop + "')\n" +
        "Set-Content -Encoding ascii -NoNewline $file $text\n" +
        "Write-Output '这个工程的 Gradle 安装包已改到内网'\n"
    }
    return "#!/bin/sh\nset -eu\nfile=gradle/wrapper/gradle-wrapper.properties\n" +
      "if [ ! -f \"$file\" ]; then echo '请在 Gradle 工程目录里运行。当前目录没有 gradle/wrapper/gradle-wrapper.properties'; exit 1; fi\n" +
      "sed -i 's#https\\\\://services.gradle.org/distributions/#" + prop + "#; s#http\\\\://services.gradle.org/distributions/#" + prop + "#' \"$file\"\n" +
      "echo '这个工程的 Gradle 安装包已改到内网'\n"
  }

  function jenkinsScript(src, windows) {
    const base = String(src.publicUrl || '').replace(/\/$/, '')
    const entry = src.entry ? String(src.entry).replace(/^\/+/, '') : 'update-center.json'
    const url = base + '/' + entry
    const xml = "<?xml version='1.1' encoding='UTF-8'?>\n<sites>\n  <site>\n    <id>default</id>\n    <url>" + url + "</url>\n  </site>\n</sites>\n"
    if (windows) {
      return "$dest = Join-Path $env:USERPROFILE '.jenkins\\hudson.model.UpdateCenter.xml'\nNew-Item -ItemType Directory -Force -Path (Split-Path $dest) | Out-Null\n@'\n" + xml + "'@ | Set-Content -Encoding utf8 $dest\nWrite-Output 'Jenkins 插件更新地址已改到内网。请重启 Jenkins。'\n"
    }
    return "#!/bin/sh\nset -eu\nmkdir -p \"$HOME/.jenkins\"\ncat > \"$HOME/.jenkins/hudson.model.UpdateCenter.xml\" <<'EOF'\n" + xml + "EOF\necho 'Jenkins 插件更新地址已改到内网。请重启 Jenkins。'\n"
  }

  function build(choice, sources, key) {
    const env = choice.env
    if (env === 'apt') {
      if (!key || key.indexOf('BEGIN PGP PUBLIC KEY BLOCK') < 0) throw new Error('服务器上还没有 APT 公钥')
      const family = choice.family || (choice.os === 'debian' ? 'debian' : 'ubuntu')
      const rows = pickApt(sources, family, choice.arch, choice.version, choice.mode || 'os')
      const windows = choice.os === 'windows'
      return { name: 'airgap-' + family + '-' + choice.version + '-' + choice.arch + '-apt.sh', text: aptScript(rows, choice.arch, key, windows) }
    }
    const kinds = { python: ['pypi', '没有可用的 Python 源'], maven: ['maven', '没有可用的 Maven 源'], conda: ['conda', '没有可用的 Conda 源'], gradle: ['gradle', '没有可用的 Gradle 源'], jenkins: ['jenkins', '没有可用的 Jenkins 源'] }
    const kind = kinds[env]
    if (!kind) throw new Error('请选择要配置的软件')
    const hit = (sources || []).find(function (src) { return src && src.enabled !== false && src.type === kind[0] && src.publicUrl })
    if (!hit) throw new Error(kind[1])
    const windows = choice.os === 'windows'
    if (env === 'python') return { name: windows ? 'airgap-pip.ps1' : 'airgap-pip.sh', text: pypiScript(hit, windows) }
    if (env === 'maven') return { name: windows ? 'airgap-maven.ps1' : 'airgap-maven.sh', text: mavenScript(hit, windows) }
    if (env === 'conda') return { name: windows ? 'airgap-conda.ps1' : 'airgap-conda.sh', text: condaScript(hit, windows) }
    if (env === 'gradle') return { name: windows ? 'airgap-gradle.ps1' : 'airgap-gradle.sh', text: gradleScript(hit, windows) }
    return { name: windows ? 'airgap-jenkins.ps1' : 'airgap-jenkins.sh', text: jenkinsScript(hit, windows) }
  }

  function ensureDialog() {
    if (typeof document === 'undefined' || document.querySelector('#scriptDialog')) return
    const style = document.createElement('style')
    style.textContent = '#scriptDialog{position:fixed;inset:0;background:rgba(28,25,23,.35);display:flex;align-items:center;justify-content:center;z-index:30}#scriptDialog form{background:#fff;color:#1c1917;padding:18px;border-radius:6px;width:min(360px,calc(100% - 32px));display:grid;gap:12px;font-family:"Segoe UI","Microsoft YaHei",sans-serif}#scriptDialog h2{margin:0;font-size:18px}#scriptDialog label{display:grid;gap:4px;font-size:13px}#scriptDialog label[hidden]{display:none}#scriptDialog select{font:inherit;padding:8px;border:1px solid #d6d3d1;background:#fff;color:#1c1917}#scriptDialog .hint{min-height:1.2em;margin:0;color:#b91c1c;font-size:13px}#scriptDialog.hidden{display:none}#scriptDialog button{font:inherit;padding:7px 12px;border:1px solid #1c1917;background:#fff;cursor:pointer}#scriptDialog button.primary{background:#1c1917;color:#fff}'
    document.head.appendChild(style)
    const box = document.createElement('div')
    box.id = 'scriptDialog'
    box.className = 'hidden'
    box.innerHTML = '<form><h2>下载配置脚本</h2><label>系统<select name="os"></select></label><label>架构<select name="arch"><option value="amd64">64 位 Intel/AMD</option><option value="arm64">64 位 ARM</option><option value="armhf">32 位 ARM</option></select></label><label>版本<select name="version"></select></label><label>软件<select name="env"><option value="apt">系统软件源</option><option value="python">Python</option><option value="maven">Maven</option><option value="conda">Conda</option><option value="gradle">Gradle</option><option value="jenkins">Jenkins</option></select></label><p class="hint"></p><div><button type="submit" class="primary">下载</button> <button type="button" data-close>关闭</button></div></form>'
    document.body.appendChild(box)
  }

  function fillOs(select, env, family) {
    let options
    if (env === 'apt') {
      if (family === 'debian') options = [['debian', 'Debian'], ['windows', 'Windows（子系统）']]
      else if (family === 'ubuntu') options = [['ubuntu', 'Ubuntu'], ['windows', 'Windows（子系统）']]
      else options = [['ubuntu', 'Ubuntu'], ['debian', 'Debian'], ['windows', 'Windows（子系统）']]
    } else {
      options = [['ubuntu', 'Linux'], ['windows', 'Windows']]
    }
    const current = select.value
    select.innerHTML = options.map(function (item) { return '<option value="' + item[0] + '">' + item[1] + '</option>' }).join('')
    if (current && options.some(function (item) { return item[0] === current })) select.value = current
  }

  function fillVersions(select, sources, family, mode) {
    const list = versionsFor(sources, family, mode)
    select.innerHTML = list.map(function (code) { return '<option value="' + code + '">' + labelOf(code) + '</option>' }).join('')
    return list
  }

  function showLabel(form, name, visible) {
    const el = form.elements[name]
    const label = el && el.closest ? el.closest('label') : null
    if (label) label.hidden = !visible
  }

  function open(options) {
    ensureDialog()
    const dialog = document.querySelector('#scriptDialog')
    const form = dialog.querySelector('form')
    const hint = dialog.querySelector('.hint')
    const opts = options || {}
    const sources = opts.sources || []
    const mode = opts.mode || inferMode(sources)
    const env = form.elements.env
    const os = form.elements.os
    const version = form.elements.version
    const envByType = { pypi: 'python', maven: 'maven', conda: 'conda', gradle: 'gradle', jenkins: 'jenkins' }
    const focus = opts.focus || null
    env.value = opts.env || (focus && envByType[focus.type]) || 'apt'
    let family = opts.os === 'debian' ? 'debian' : (opts.os === 'ubuntu' ? 'ubuntu' : '')
    if (family !== 'ubuntu' && family !== 'debian') family = ''
    const focusFamily = focus && focus.suite ? familyOf(baseSuite(focus.suite), focus.publicUrl) : ''
    fillOs(os, env.value, family)
    if (opts.os === 'windows') os.value = 'windows'
    else if (family === 'debian' || (!family && focusFamily === 'debian')) os.value = 'debian'
    else if (env.value === 'apt') os.value = 'ubuntu'
    function activeFamily() {
      if (os.value === 'debian') return 'debian'
      if (family === 'debian' || family === 'ubuntu') return os.value === 'windows' ? family : (os.value === 'debian' ? 'debian' : family)
      return os.value === 'debian' ? 'debian' : 'ubuntu'
    }
    function refreshVersions() {
      const list = fillVersions(version, sources, activeFamily(), mode)
      if (focus && focus.suite && list.indexOf(baseSuite(focus.suite)) >= 0) version.value = baseSuite(focus.suite)
    }
    showLabel(form, 'env', !opts.env)
    showLabel(form, 'arch', env.value === 'apt')
    showLabel(form, 'version', env.value === 'apt')
    hint.textContent = ''
    refreshVersions()
    os.onchange = function () { hint.textContent = ''; refreshVersions() }
    env.onchange = function () {
      fillOs(os, env.value, family)
      showLabel(form, 'arch', env.value === 'apt')
      showLabel(form, 'version', env.value === 'apt')
      hint.textContent = ''
      if (env.value === 'apt') refreshVersions()
    }
    form.onsubmit = function (event) {
      event.preventDefault()
      try {
        const choice = {
          os: os.value,
          arch: form.elements.arch.value,
          version: version.value,
          env: env.value,
          family: env.value === 'apt' ? activeFamily() : '',
          mode: mode
        }
        const file = build(choice, sources, opts.key || '')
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

  const api = {
    open: open,
    sections: sections,
    groupVersions: groupVersions,
    labelOf: labelOf,
    baseSuite: baseSuite,
    familyOf: familyOf,
    pickApt: pickApt,
    build: build
  }
  if (typeof window !== 'undefined') window.AirgapSetup = api
  if (typeof module !== 'undefined' && module.exports) module.exports = api
})()
