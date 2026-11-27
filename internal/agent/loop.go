package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"uni-agent/internal/llm"
	"uni-agent/internal/tool"
)

type Options struct {
	SystemPrompt string
	MaxSteps     int
	UI           UI
}

type Loop struct {
	client   llm.Client
	registry *tool.Registry
	tools    []llm.ToolSpec
	messages []llm.Message
	opts     Options
}

func NewLoop(c llm.Client, reg *tool.Registry, opts Options) (*Loop, error) {
	if c == nil {
		return nil, fmt.Errorf("llm client is nil")
	}
	if reg == nil {
		return nil, fmt.Errorf("tool registry is nil")
	}
	if opts.UI == nil {
		return nil, fmt.Errorf("ui is nil")
	}
	if opts.MaxSteps <= 0 {
		opts.MaxSteps = 20
	}

	l := &Loop{client: c, registry: reg, opts: opts}
	if opts.SystemPrompt != "" {
		l.messages = append(l.messages, llm.Message{Role: llm.RoleSystem, Content: opts.SystemPrompt})
	}
	for _, t := range reg.All() {
		spec, err := toolToSpec(t)
		if err != nil {
			return nil, err
		}
		l.tools = append(l.tools, *spec)
	}
	return l, nil
}

// Run 不断读取用户输入并驱动对话，直到输入结束或 ctx 被取消
func (l *Loop) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		input, err := l.opts.UI.Input(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return nil
			}
			return fmt.Errorf("读取输入失败: %w", err)
		}
		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}

		l.messages = append(l.messages, llm.Message{Role: llm.RoleUser, Content: input})
		if err := l.runTurn(ctx); err != nil {
			return err
		}
	}
}

// runTurn 处理一轮用户输入，期间可能连续多次调用模型与工具
func (l *Loop) runTurn(ctx context.Context) error {
	for step := 0; step < l.opts.MaxSteps; step++ {
		ch, err := l.client.Stream(ctx, &llm.Request{Messages: l.messages, Tools: l.tools})
		if err != nil {
			return fmt.Errorf("调用模型失败: %w", err)
		}
		choice, err := llm.ReadStream(ch, l.opts.UI.OnText)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return fmt.Errorf("读取流式响应失败: %w", err)
		}
		l.opts.UI.OnTurnEnd()
		l.messages = append(l.messages, choice.Message)

		switch choice.FinishReason {
		case llm.FinishStop:
			return nil
		case llm.FinishToolCalls:
			l.handleToolCalls(ctx, choice.Message.ToolCalls)
		case llm.FinishLength:
			return fmt.Errorf("输出被 max_tokens 截断，工具参数可能不完整")
		default:
			return fmt.Errorf("未知 finish_reason: %q", choice.FinishReason)
		}
	}
	return fmt.Errorf("超过最大步数 %d，终止本轮", l.opts.MaxSteps)
}

// handleToolCalls 逐个执行工具并把结果回灌成 tool 消息
func (l *Loop) handleToolCalls(ctx context.Context, calls []llm.ToolCall) {
	for _, tc := range calls {
		out, err := l.runTool(ctx, tc)

		content := out
		if err != nil {
			content = fmt.Sprintf("tool call 发生错误: name: %s, reason: %v", tc.Function.Name, err)
		}
		l.messages = append(l.messages, llm.Message{
			Role:       llm.RoleTool,
			Content:    content,
			ToolCallID: tc.ID,
		})
	}
}

// runTool 执行单个工具，panic 会被转成错误而不是带崩进程
func (l *Loop) runTool(ctx context.Context, tc llm.ToolCall) (out string, err error) {
	name := tc.Function.Name
	args := json.RawMessage(tc.Function.Arguments)
	l.opts.UI.OnToolStart(name, args)

	t, ok := l.registry.Get(name)
	if !ok {
		err = fmt.Errorf("不是合法的工具名")
		l.opts.UI.OnToolEnd(name, "", err)
		return "", err
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("工具 panic: %v", r)
			out = ""
		}
		l.opts.UI.OnToolEnd(name, out, err)
	}()

	out, err = t.Handler(ctx, args)
	return out, err
}

// toolToSpec 根据 tool 组装 toolSpec
func toolToSpec(t tool.Tool) (*llm.ToolSpec, error) {
	spec := llm.ToolSpec{Type: "function"}
	params, err := json.Marshal(t.Params)
	if err != nil {
		return nil, fmt.Errorf("序列化失败, 请检查 Tool Params: %w", err)
	}
	spec.Function = llm.FunctionDef{Name: t.Name, Description: t.Description, Parameters: params}
	return &spec, nil
}
