package main

import (
	"fmt"
	"github.com/ynw0/airgap-mirror/internal/logarchive"
)

func (a *App) GetArchiveSettings(server bool) (logarchive.Settings, error) {
	if server {
		agent, err := a.agentRef()
		if err != nil {
			return logarchive.Settings{}, err
		}
		return agent.ArchiveSettings(a.ctx)
	}
	if a.archive == nil {
		return logarchive.Settings{}, fmt.Errorf("日志服务尚未就绪")
	}
	return a.archive.Settings(a.ctx)
}
func (a *App) SetArchiveMonths(server bool, months int) error {
	if server {
		agent, err := a.agentRef()
		if err != nil {
			return err
		}
		return agent.SetArchiveMonths(a.ctx, months)
	}
	if a.archive == nil {
		return fmt.Errorf("日志服务尚未就绪")
	}
	return a.archive.Set(a.ctx, months)
}
func (a *App) RecordActivity(action, state string) error {
	if a.archive == nil {
		return fmt.Errorf("日志服务尚未就绪")
	}
	return a.archive.Record(a.ctx, action, state)
}
