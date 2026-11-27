package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/joho/godotenv"

	"uni-agent/internal/agent"
	"uni-agent/internal/cli"
	"uni-agent/internal/config"
	"uni-agent/internal/llm"
	"uni-agent/internal/tool"
	"uni-agent/internal/tool/local"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

// run 启动 agent
func run() error {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()

	restore := redirectLogs("../log/agent-debug.log")
	defer restore()

	if err := godotenv.Load(); err != nil {
		slog.Warn("未找到 .env 文件，使用系统环境变量")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("配置加载失败: %w", err)
	}

	// 准备 llm client
	client, err := llm.NewChatClient(llm.Options{
		APIKey:      cfg.LLM.APIKey,
		BaseURL:     cfg.LLM.BaseURL,
		Model:       cfg.LLM.Model,
		Effort:      llm.ReasoningEffort(cfg.LLM.Effort),
		MaxTokens:   cfg.LLM.MaxTokens,
		Temperature: cfg.LLM.Temperature,
	})
	if err != nil {
		return fmt.Errorf("初始化 LLM client 失败: %w", err)
	}

	// 注册工具
	reg := tool.NewRegistry()
	reg.Register(local.NewBash(local.BashOptions{
		WorkDir:        cfg.Tools.Bash.WorkDir,
		Timeout:        time.Duration(cfg.Tools.Bash.TimeoutSeconds) * time.Second,
		MaxOutputBytes: cfg.Tools.Bash.MaxOutputBytes,
	}))

	// 准备 agent loop
	ui := cli.NewUI(os.Stdin, os.Stdout, os.Stderr)
	loop, err := agent.NewLoop(client, reg, agent.Options{
		SystemPrompt: cfg.Agent.SystemPrompt,
		MaxSteps:     cfg.Agent.MaxSteps,
		UI:           ui,
	})
	if err != nil {
		return fmt.Errorf("初始化 agent loop 失败: %w", err)
	}

	// Ctrl+C 取消当前对话
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := loop.Run(ctx); err != nil {
		return fmt.Errorf("agent loop: %w", err)
	}
	return nil
}

// redirectLogs 把 slog 输出重定向到文件，避免污染终端上的对话
func redirectLogs(logPath string) (restore func()) {
	previous := slog.Default()

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
		return func() { slog.SetDefault(previous) }
	}

	logger := slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	return func() {
		slog.SetDefault(previous)
		f.Close()
	}
}
