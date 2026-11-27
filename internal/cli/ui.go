package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// UI 是终端前端：把 agent 事件渲染到屏幕，并从 in 读用户输入
// out 承载对话内容，errOut 承载工具调用这类诊断信息
type UI struct {
	in      *bufio.Reader
	out     io.Writer
	errOut  io.Writer
	inBlock bool
}

// NewUI 构造终端前端，in 为输入源，out 为对话输出，errOut 为诊断输出
func NewUI(in io.Reader, out, errOut io.Writer) *UI {
	return &UI{in: bufio.NewReader(in), out: out, errOut: errOut}
}

func (u *UI) OnText(delta string) {
	if !u.inBlock {
		fmt.Fprint(u.out, "assistant: ")
		u.inBlock = true
	}
	fmt.Fprint(u.out, delta)
}

func (u *UI) OnTurnEnd() {
	if u.inBlock {
		fmt.Fprintln(u.out)
		u.inBlock = false
	}
}

func (u *UI) OnToolStart(name string, args json.RawMessage) {
	fmt.Fprintf(u.errOut, "[tool] %s %s\n", name, string(args))
}

func (u *UI) OnToolEnd(name string, output string, err error) {
	if err != nil {
		fmt.Fprintf(u.errOut, "[tool] %s 失败: %v\n", name, err)
	}
}

// Input 读一行用户输入，ctx 取消时立即返回
func (u *UI) Input(ctx context.Context) (string, error) {
	fmt.Fprint(u.out, "user: ")

	// ReadString 不支持取消，放到 goroutine 里读，主流程用 select 响应 Ctrl+C
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := u.in.ReadString('\n')
		ch <- result{line: line, err: err}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		return r.line, r.err
	}
}
