package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"uni-agent/internal/tool"
)

type BashOptions struct {
	// WorkDir 是命令唯一允许的工作目录，必须是已存在的目录
	WorkDir string
	// Timeout 为 0 时使用默认 60 秒
	Timeout time.Duration
	// MaxOutputBytes 为 0 时使用默认 8KB，超出部分丢弃并标记 truncated
	MaxOutputBytes int
	// Blocked 追加到内置黑名单之后，按命令段前缀匹配，例如 "del /s"
	Blocked []string
}

const (
	defaultTimeout        = 60 * time.Second
	defaultMaxOutputBytes = 8 * 1024
)

var (
	// 盘符路径或 UNC 路径
	absPathRe = regexp.MustCompile(`(?i)(^|[\s"'(=])[a-z]:[\\/]`)
	uncPathRe = regexp.MustCompile(`^\\\\[^\\]`)
	// 环境变量展开后可能拼出工作目录之外的路径
	envVarRe = regexp.MustCompile(`%[A-Za-z_][A-Za-z0-9_]*%`)
	// 命令分隔符：&& || | & ; 以及换行
	sepRe = regexp.MustCompile(`[&|;]|\r?\n`)
)

// builtinForbidden 是会在工作目录之外产生副作用的命令名
var builtinForbidden = map[string]bool{
	"cd": true, "chdir": true, "pushd": true, "popd": true,
	"subst": true, "mklink": true,
	"format": true, "diskpart": true, "bcdedit": true, "shutdown": true,
	"takeown": true, "icacls": true, "vssadmin": true, "wbadmin": true,
	"runas": true, "taskkill": true, "reg": true, "sc": true,
	"cmd": true, "powershell": true, "pwsh": true, "start": true, "call": true,
	"wscript": true, "cscript": true, "mshta": true, "rundll32": true, "regsvr32": true,
}

// builtinBlocked 是多词命令前缀，默认全部拒绝
var builtinBlocked = []string{
	"net user", "net localgroup", "net use",
	"del /s", "del /f /s", "rd /s", "rmdir /s",
	"certutil -urlcache", "invoke-expression",
}

type bashArgs struct {
	Command string `json:"command"`
}

// NewBash 构造 bash 工具，命令只能在工作目录内执行
func NewBash(opts BashOptions) tool.Tool {
	return tool.Tool{
		Name:        "bash",
		Description: "在固定的工作目录下执行 Windows 命令，工作目录之外的路径会被拒绝",
		Params: tool.Object(map[string]tool.Param{
			"command": tool.String("要执行的 cmd 命令。工作目录已固定，不要使用 cd、绝对路径或 .."),
		}, "command"),
		Handler: func(ctx context.Context, raw json.RawMessage) (string, error) {
			return runBash(ctx, raw, opts)
		},
	}
}

func runBash(ctx context.Context, raw json.RawMessage, opts BashOptions) (string, error) {
	var a bashArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	cmdStr := strings.TrimSpace(a.Command)
	if cmdStr == "" {
		return "", fmt.Errorf("command is empty")
	}

	root, err := resolveRoot(opts.WorkDir)
	if err != nil {
		return "", err
	}
	if err := checkCommand(cmdStr, opts.Blocked); err != nil {
		return "", err
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	limit := opts.MaxOutputBytes
	if limit <= 0 {
		limit = defaultMaxOutputBytes
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 中文 Windows 的 cmd 默认 GBK，切到 UTF-8 才能让模型读到正确文本
	full := "chcp 65001>nul & " + cmdStr
	cmd := exec.Command("cmd", "/d", "/c", full)
	cmd.Dir = root
	cmd.Env = sandboxEnv()

	stdout := &limitedBuffer{limit: limit}
	stderr := &limitedBuffer{limit: limit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动命令失败: %w", err)
	}

	// 不能直接用 CommandContext：它只杀 cmd.exe，子进程仍持有输出管道，
	// Wait 会一直等到子进程自己结束，超时形同虚设
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var runErr error
	select {
	case runErr = <-waitCh:
	case <-runCtx.Done():
		killTree(cmd.Process.Pid)
		runErr = <-waitCh
	}

	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	res := result{
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Truncated: stdout.truncated || stderr.truncated,
	}
	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		res.TimedOut = true
		res.ExitCode = -1
	case runErr == nil:
		res.ExitCode = 0
	default:
		if exitErr, ok := errors.AsType[*exec.ExitError](runErr); ok {
			res.ExitCode = exitErr.ExitCode()
		} else {
			return "", fmt.Errorf("启动命令失败: %w", runErr)
		}
	}
	return res.Render(), nil
}

// killTree 连子进程一起结束，Windows 上没有进程组可以用
func killTree(pid int) {
	killer := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	_ = killer.Run()
}

// resolveRoot 规范化工作目录，不存在或不是目录时直接失败
func resolveRoot(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("未配置 bash 工作目录")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("工作目录非法: %w", err)
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("工作目录不存在: %s", abs)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("工作目录不是目录: %s", abs)
	}
	return abs, nil
}

// checkCommand 拦下会跳出工作目录或造成系统级破坏的命令
// 这是防手滑，不是安全沙箱，字符串检查注定可以被绕过
func checkCommand(cmdStr string, extra []string) error {
	if envVarRe.MatchString(cmdStr) {
		return fmt.Errorf("命令包含环境变量展开，可能跳出工作目录: %s", cmdStr)
	}

	for _, seg := range sepRe.Split(cmdStr, -1) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		lower := strings.ToLower(seg)

		if absPathRe.MatchString(lower) || uncPathRe.MatchString(lower) {
			return fmt.Errorf("命令包含工作目录之外的绝对路径: %s", seg)
		}

		tokens := strings.Fields(lower)
		if len(tokens) == 0 {
			continue
		}

		name := strings.Trim(tokens[0], `"'`)
		name = strings.TrimSuffix(name, ".exe")
		if builtinForbidden[name] {
			return fmt.Errorf("命令 %q 被禁止执行", name)
		}

		if hit, ok := matchPrefix(lower, builtinBlocked); ok {
			return fmt.Errorf("命令命中黑名单 %q", hit)
		}
		if hit, ok := matchPrefix(lower, extra); ok {
			return fmt.Errorf("命令命中黑名单 %q", hit)
		}

		for _, tok := range tokens {
			t := strings.Trim(tok, `"',`)
			if t == ".." || strings.HasPrefix(t, `..\`) || strings.HasPrefix(t, "../") {
				return fmt.Errorf("命令包含上跳路径 ..: %s", seg)
			}
		}
	}
	return nil
}

// matchPrefix 判断命令段是否以某个黑名单项开头，按空格边界避免 format 匹配 formatting
func matchPrefix(seg string, list []string) (string, bool) {
	for _, b := range list {
		b = strings.ToLower(strings.TrimSpace(b))
		if b == "" {
			continue
		}
		if seg == b || strings.HasPrefix(seg, b+" ") {
			return b, true
		}
	}
	return "", false
}

// sandboxEnv 只保留 cmd 与 Go 工具链运行所必需的环境变量
// 进程环境里有 godotenv 注入的 API key，绝不能透传给子进程
func sandboxEnv() []string {
	keys := []string{
		"SystemRoot", "windir", "COMSPEC", "PATH", "PATHEXT",
		"TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA", "APPDATA",
		"HOMEDRIVE", "HOMEPATH", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	}
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type result struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
	TimedOut  bool
}

// Render 把结果渲染成给模型看的纯文本
func (r result) Render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "exit_code: %d\n", r.ExitCode)
	if r.TimedOut {
		b.WriteString("timed_out: true\n")
	}
	if r.Truncated {
		b.WriteString("truncated: true\n")
	}
	if r.Stdout != "" {
		b.WriteString("--- stdout ---\n")
		b.WriteString(strings.TrimRight(r.Stdout, "\r\n"))
		b.WriteString("\n")
	}
	if r.Stderr != "" {
		b.WriteString("--- stderr ---\n")
		b.WriteString(strings.TrimRight(r.Stderr, "\r\n"))
		b.WriteString("\n")
	}
	if r.Stdout == "" && r.Stderr == "" {
		b.WriteString("(no output)\n")
	}
	return b.String()
}

// limitedBuffer 只保留前 limit 个字节，超出后继续接收但丢弃，避免 cmd 报短写错误
type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remain := b.limit - b.buf.Len()
	if remain <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		b.buf.Write(p[:remain])
		b.truncated = true
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

// String 返回内容，截断可能切在多字节字符中间，用 ToValidUTF8 清理
func (b *limitedBuffer) String() string {
	return strings.ToValidUTF8(b.buf.String(), "")
}
