package domain

import "errors"

var (
	ErrNotFound = errors.New("未找到")
	ErrConflict = errors.New("冲突")
	ErrInvalid  = errors.New("无效数据")
)
