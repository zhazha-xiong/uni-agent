package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
)

// NewInput 返回一个可从终端读一行输入的函数，ctx 取消时立即返回
func NewInput(in io.Reader, out io.Writer) func(ctx context.Context) (string, error) {
	// 必须复用同一个 bufio.Reader，否则每次调用都会丢掉上一次预读的字节
	reader := bufio.NewReader(in)

	return func(ctx context.Context) (string, error) {
		fmt.Fprint(out, "user: ")

		// ReadString 不支持取消，放到 goroutine 里读，主流程用 select 响应 Ctrl+C
		type result struct {
			line string
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			line, err := reader.ReadString('\n')
			ch <- result{line: line, err: err}
		}()

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case r := <-ch:
			return r.line, r.err
		}
	}
}
