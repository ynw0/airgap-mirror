export type AptDistro = 'debian' | 'ubuntu' | 'custom'

type AptPreset = {
  label: string
  archiveUrl: string
  securityUrl: string
  suites: string[]
}

// 发行版只是界面预置，真正合同仍是 upstreamUrl + suite。
export const aptDistros: Record<Exclude<AptDistro, 'custom'>, AptPreset> = {
  debian: {
    label: 'Debian',
    archiveUrl: 'https://deb.debian.org/debian',
    securityUrl: 'https://security.debian.org/debian-security',
    suites: [
      'bookworm', 'bookworm-updates', 'bookworm-backports', 'bookworm-security',
      'trixie', 'trixie-updates', 'trixie-backports', 'trixie-security',
      'bullseye', 'bullseye-updates', 'bullseye-backports', 'bullseye-security',
    ],
  },
  ubuntu: {
    label: 'Ubuntu',
    archiveUrl: 'https://archive.ubuntu.com/ubuntu',
    securityUrl: 'https://security.ubuntu.com/ubuntu',
    suites: [
      'jammy', 'jammy-updates', 'jammy-backports', 'jammy-security',
      'noble', 'noble-updates', 'noble-backports', 'noble-security',
      'focal', 'focal-updates', 'focal-backports', 'focal-security',
    ],
  },
}

export function aptUpstreamFor(distro: AptDistro, suite: string): string {
  if (distro === 'custom') return ''
  const preset = aptDistros[distro]
  return suite.endsWith('-security') ? preset.securityUrl : preset.archiveUrl
}

export function inferAptDistro(upstreamUrl: string): AptDistro {
  const url = upstreamUrl.trim().replace(/\/+$/, '')
  if (url === aptDistros.debian.archiveUrl || url === aptDistros.debian.securityUrl) return 'debian'
  if (url === aptDistros.ubuntu.archiveUrl || url === aptDistros.ubuntu.securityUrl) return 'ubuntu'
  return 'custom'
}

export function aptRootPlaceholder(distro: AptDistro | ''): string {
  if (distro === 'ubuntu') return '/srv/mirror/apt/ubuntu'
  if (distro === 'debian') return '/srv/mirror/apt/debian'
  return '/srv/mirror/apt/...'
}
