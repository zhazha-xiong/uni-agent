package agent

import (
	"context"
	"encoding/json"
)

// UI 既接收事件，也提供用户输入
type UI interface {
	Listener
	Input(ctx context.Context) (string, error)
}

// Listener 接收 Agent 运行过程中产生的事件，只负责输出
type Listener interface {
	OnText(delta string)
	OnToolStart(name string, args json.RawMessage)
	OnToolEnd(name string, output string, err error)
	OnTurnEnd()
}
