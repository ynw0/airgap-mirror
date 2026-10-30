# 在 Linux 上安装 Agent

离线机不需要安装 Go。把 `airgap-mirror-linux-amd64.tar.gz` 拷到服务器后：

```bash
tar -xzf airgap-mirror-linux-amd64.tar.gz
cd airgap-mirror-linux-amd64
sudo ./scripts/install-agent.sh
sudo systemctl enable --now airgap-mirror-agent
sudo systemctl restart airgap-mirror-agent
```

浏览器打开 `http://127.0.0.1:8787/`。别的电脑打开 `http://mirror.costar.com/mirror-control/`。不登录的源列表在 `http://mirror.costar.com/mirror-list`，那里可以下载配置脚本。Apache 需要把 `/mirror-list` 转到 `http://127.0.0.1:8787/mirror-list`。

账号是 `admin`。密码在 `/etc/airgap-mirror/agent.env`：有 `AIRGAP_MIRROR_PASSWORD` 用它，没有就用 `AIRGAP_MIRROR_TOKEN`。

不要从别的电脑连接 `IP:8787`。8787 只监听服务器自己。网站地址不要漏掉 `/mirror-control/`。

磁盘上已经有的 APT 仓库：打开页面，扫描目录，点「用本机钥匙重新签名」。这一步不重新下载软件包。
