package domain

const (
	DefaultDownloadTimeoutSeconds = 30
	DefaultDownloadRetries        = 1
)

// DownloadPolicy 记录任务在联网侧使用的镜像顺序和单地址重试设置。
type DownloadPolicy struct {
	PrimaryRoot    string   `json:"primaryRoot"`
	Mirrors        []string `json:"mirrors"`
	TimeoutSeconds int      `json:"timeoutSeconds"`
	Retries        int      `json:"retries"`
}
