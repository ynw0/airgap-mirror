#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "error: run as root" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# 与 release tarball 的 bin/ 布局一致；解压后无参即可安装。
AGENT_BIN="${1:-${REPO_ROOT}/bin/mirror-agent}"
CTL_BIN="${2:-${REPO_ROOT}/bin/mirrorctl}"
SERVICE_USER=airgap-mirror
SERVICE_GROUP=airgap-mirror
ETC_DIR=/etc/airgap-mirror
STATE_DIR=/var/lib/airgap-mirror

if [[ ! -f "${AGENT_BIN}" ]]; then
  echo "error: mirror-agent binary not found: ${AGENT_BIN}" >&2
  echo "build it first: go build -o bin/mirror-agent ./cmd/mirror-agent" >&2
  exit 1
fi

# Do not overwrite an installed service while it may be writing repository data.
if systemctl is-active --quiet airgap-mirror-agent.service; then
  echo "请先确认导入和清理任务已结束，暂停可恢复的清点任务，然后停止 Agent 并备份状态目录。" >&2
  echo "sudo systemctl stop airgap-mirror-agent" >&2
  echo "停止并备份后重新运行本安装脚本；详见 docs/DEPLOYMENT.md 的升级说明。" >&2
  exit 1
fi
if [[ ! -f "${REPO_ROOT}/deploy/systemd/airgap-mirror-agent.service" ]]; then
  echo "error: systemd service file not found" >&2
  exit 1
fi

# Check the binaries on this host before overwriting an installed Agent.
for binary in "${AGENT_BIN}" "${CTL_BIN}"; do
  [[ -f "${binary}" ]] || continue
  if ! output="$("${binary}" -h 2>&1)"; then
    printf '无法运行新版程序：%s\n%s\n' "${binary}" "${output}" >&2
    echo "尚未替换现有程序，请检查服务器架构及运行环境。" >&2
    exit 1
  fi
done

if ! getent group "${SERVICE_GROUP}" >/dev/null; then
  groupadd --system "${SERVICE_GROUP}"
fi
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --gid "${SERVICE_GROUP}" --home-dir "${STATE_DIR}" --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"
fi

install -D -m 0755 "${AGENT_BIN}" /usr/local/bin/mirror-agent
if [[ -f "${CTL_BIN}" ]]; then
  install -D -m 0755 "${CTL_BIN}" /usr/local/bin/mirrorctl
fi

install -d -m 0750 -o root -g "${SERVICE_GROUP}" "${ETC_DIR}"
install -d -m 0750 -o "${SERVICE_USER}" -g "${SERVICE_GROUP}" "${STATE_DIR}"
install -d -m 0750 -o "${SERVICE_USER}" -g "${SERVICE_GROUP}" \
  "${STATE_DIR}/transfer-staging" "${STATE_DIR}/state-exports" "${STATE_DIR}/maintenance"

ENV_FILE="${ETC_DIR}/agent.env"
if [[ ! -e "${ENV_FILE}" ]]; then
  token="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
  if [[ ${#token} -ne 64 ]]; then
    echo "error: failed to generate Agent token" >&2
    exit 1
  fi
  umask 0027
  printf 'AIRGAP_MIRROR_TOKEN=%s\nAIRGAP_MIRROR_LISTEN=127.0.0.1:8787\n' "${token}" > "${ENV_FILE}"
  chown root:"${SERVICE_GROUP}" "${ENV_FILE}"
  chmod 0640 "${ENV_FILE}"
  echo "generated ${ENV_FILE}"
else
  chown root:"${SERVICE_GROUP}" "${ENV_FILE}"
  chmod 0640 "${ENV_FILE}"
fi

install -D -m 0644 "${REPO_ROOT}/deploy/systemd/airgap-mirror-agent.service" /etc/systemd/system/airgap-mirror-agent.service
systemctl daemon-reload
systemctl enable airgap-mirror-agent.service
systemctl restart airgap-mirror-agent

# 在现有网站配置里补上 /mirror-list。已有的软件目录别名不动。检查失败就恢复原文件。
configure_apache() {
  local ctl="" site="" backup="" tmp=""
  if command -v apache2ctl >/dev/null 2>&1; then
    ctl=apache2ctl
  elif command -v apachectl >/dev/null 2>&1; then
    ctl=apachectl
  else
    echo "这台机器没有 Apache，网站配置没有改。"
    return 0
  fi
  local candidate
  for candidate in /etc/apache2/sites-enabled/*.conf; do
    [[ -f "${candidate}" ]] || continue
    if grep -Eq 'ProxyPass[[:space:]]+/mirror-control/|ServerName[[:space:]]+mirror\.costar\.com' "${candidate}"; then
      site="$(readlink -f "${candidate}")"
      break
    fi
  done
  if [[ -z "${site}" ]]; then
    echo "没有找到已启用的镜像网站，Apache 没有改。"
    return 0
  fi
  if grep -q 'Location[[:space:]]\+/mirror-list' "${site}"; then
    echo "Apache 已经把 /mirror-list 转到本机代理：${site}"
    return 0
  fi
  if command -v a2enmod >/dev/null 2>&1; then
    a2enmod proxy proxy_http >/dev/null
  fi
  backup="${site}.airgap-bak"
  tmp="$(mktemp)"
  cp -a "${site}" "${backup}"
  if grep -Eq 'ProxyPassReverse[[:space:]]+/mirror-control/' "${site}"; then
    awk '
      /ProxyPassReverse[[:space:]]+\/mirror-control\// && !done {
        print
        print ""
        print "    <Location /mirror-list>"
        print "        ProxyPass http://127.0.0.1:8787/mirror-list"
        print "        ProxyPassReverse http://127.0.0.1:8787/mirror-list"
        print "    </Location>"
        done = 1
        next
      }
      { print }
    ' "${site}" > "${tmp}"
  else
    awk '
      /<\/VirtualHost>/ && !done {
        print "    ProxyPass        /mirror-control/ http://127.0.0.1:8787/ nocanon"
        print "    ProxyPassReverse /mirror-control/ http://127.0.0.1:8787/"
        print "    <Location /mirror-list>"
        print "        ProxyPass http://127.0.0.1:8787/mirror-list"
        print "        ProxyPassReverse http://127.0.0.1:8787/mirror-list"
        print "    </Location>"
        done = 1
      }
      { print }
    ' "${site}" > "${tmp}"
  fi
  cat "${tmp}" > "${site}"
  rm -f "${tmp}"
  if ! "${ctl}" configtest; then
    cp -a "${backup}" "${site}"
    echo "Apache 配置检查失败，已恢复 ${site}" >&2
    exit 1
  fi
  systemctl reload apache2
  echo "已把 /mirror-list 写进 ${site} ，并重新加载 Apache。"
}

configure_apache

echo
echo "安装完成。"
echo "本机管理页：http://127.0.0.1:8787/"
echo "别的电脑：http://mirror.costar.com/mirror-control/"
echo "不用登录的软件源：http://mirror.costar.com/mirror-list"
echo "连接令牌在 ${ENV_FILE} 。如已设置管理账号密码，也可用账号登录。"
echo "磁盘上的软件包目录没有改动。"
