package agent

import "encoding/json"

// Listener 接收 Agent 运行过程中产生的事件，由调用方决定怎么展示
type Listener interface {
	OnText(delta string)
	OnToolStart(name string, args json.RawMessage)
	OnToolEnd(name string, output string, err error)
	OnTurnEnd()
}
