package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Listener 把 agent 的事件渲染到终端
type Listener struct {
	out     io.Writer
	inBlock bool
}

func NewListener() *Listener {
	return &Listener{out: os.Stdout}
}

func (l *Listener) OnText(delta string) {
	if !l.inBlock {
		fmt.Fprint(l.out, "assistant: ")
		l.inBlock = true
	}
	fmt.Fprint(l.out, delta)
}

func (l *Listener) OnTurnEnd() {
	if l.inBlock {
		fmt.Fprintln(l.out)
		l.inBlock = false
	}
}

func (l *Listener) OnToolStart(name string, args json.RawMessage) {
	fmt.Fprintf(os.Stderr, "[tool] %s %s\n", name, string(args))
}

func (l *Listener) OnToolEnd(name string, output string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tool] %s 失败: %v\n", name, err)
	}
}
