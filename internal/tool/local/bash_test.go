package local

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"uni-agent/internal/tool"
)

func newTool(t *testing.T, opts BashOptions) tool.Tool {
	t.Helper()
	if opts.WorkDir == "" {
		opts.WorkDir = t.TempDir()
	}
	return NewBash(opts)
}

func run(t *testing.T, tl tool.Tool, command string) (string, error) {
	t.Helper()
	args, err := json.Marshal(bashArgs{Command: command})
	if err != nil {
		t.Fatalf("构造参数失败: %v", err)
	}
	return tl.Handler(context.Background(), args)
}

func TestBash_Echo(t *testing.T) {
	out, err := run(t, newTool(t, BashOptions{}), "echo hello")
	if err != nil {
		t.Fatalf("期望成功，实际报错: %v", err)
	}
	if !strings.Contains(out, "exit_code: 0") {
		t.Errorf("期望 exit_code 0，实际输出:\n%s", out)
	}
	if !strings.Contains(out, "hello") {
		t.Errorf("期望输出包含 hello，实际输出:\n%s", out)
	}
}

func TestBash_NonZeroExitIsNotError(t *testing.T) {
	out, err := run(t, newTool(t, BashOptions{}), "exit 1")
	if err != nil {
		t.Fatalf("非零退出码不应返回 error，实际: %v", err)
	}
	if !strings.Contains(out, "exit_code: 1") {
		t.Errorf("期望 exit_code 1，实际输出:\n%s", out)
	}
}

func TestBash_RejectsParentDir(t *testing.T) {
	_, err := run(t, newTool(t, BashOptions{}), `type ..\secret.txt`)
	if err == nil || !strings.Contains(err.Error(), "..") {
		t.Fatalf("上跳路径应被拒绝，实际: %v", err)
	}
}

func TestBash_RejectsAbsolutePath(t *testing.T) {
	_, err := run(t, newTool(t, BashOptions{}), `type C:\Windows\win.ini`)
	if err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("绝对路径应被拒绝，实际: %v", err)
	}
}

func TestBash_RejectsDangerousCommand(t *testing.T) {
	cases := []string{"format c:", "diskpart", "shutdown /s", "reg delete HKLM\\x"}
	for _, c := range cases {
		_, err := run(t, newTool(t, BashOptions{}), c)
		if err == nil {
			t.Errorf("%q 应被拒绝", c)
		}
	}
}

func TestBash_RejectsEnvVarExpand(t *testing.T) {
	_, err := run(t, newTool(t, BashOptions{}), `echo %USERPROFILE%`)
	if err == nil || !strings.Contains(err.Error(), "环境变量") {
		t.Fatalf("环境变量展开应被拒绝，实际: %v", err)
	}
}

func TestBash_RejectsChainedCd(t *testing.T) {
	_, err := run(t, newTool(t, BashOptions{}), `echo ok && cd .. && dir`)
	if err == nil {
		t.Fatal("链路中的 cd 应被拒绝")
	}
}

func TestBash_AllowsGoPackagePattern(t *testing.T) {
	// ./... 里的点不能被误判成上跳路径
	out, err := run(t, newTool(t, BashOptions{}), "echo ./...")
	if err != nil {
		t.Fatalf("./... 不应被拒绝，实际: %v", err)
	}
	if !strings.Contains(out, "./...") {
		t.Errorf("期望输出包含 ./...，实际:\n%s", out)
	}
}

func TestBash_Timeout(t *testing.T) {
	tl := newTool(t, BashOptions{Timeout: time.Second})
	out, err := run(t, tl, "ping -n 6 127.0.0.1")
	if err != nil {
		t.Fatalf("超时不应返回 error，实际: %v", err)
	}
	if !strings.Contains(out, "timed_out: true") {
		t.Errorf("期望标记超时，实际输出:\n%s", out)
	}
}

func TestBash_DoesNotLeakEnv(t *testing.T) {
	t.Setenv("LLM_APIKEY", "super-secret-key")
	t.Setenv("AMAP_KEY", "amap-secret")

	tl := newTool(t, BashOptions{MaxOutputBytes: 64 * 1024})
	out, err := run(t, tl, "set")
	if err != nil {
		t.Fatalf("set 执行失败: %v", err)
	}
	if strings.Contains(out, "super-secret-key") || strings.Contains(out, "LLM_APIKEY") {
		t.Errorf("子进程环境泄漏了 API key，实际输出:\n%s", out)
	}
}

func TestBash_OutputTruncated(t *testing.T) {
	tl := newTool(t, BashOptions{MaxOutputBytes: 32})
	out, err := run(t, tl, "for /l %i in (1,1,200) do @echo 0123456789")
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !strings.Contains(out, "truncated: true") {
		t.Errorf("期望标记截断，实际输出:\n%s", out)
	}
}

func TestBash_UTF8Output(t *testing.T) {
	out, err := run(t, newTool(t, BashOptions{}), "echo 你好世界")
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !strings.Contains(out, "你好世界") {
		t.Errorf("中文输出应保持 UTF-8，实际:\n%s", out)
	}
}

func TestBash_EmptyCommand(t *testing.T) {
	_, err := run(t, newTool(t, BashOptions{}), "   ")
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("空命令应报错，实际: %v", err)
	}
}

func TestBash_InvalidJSON(t *testing.T) {
	tl := newTool(t, BashOptions{})
	_, err := tl.Handler(context.Background(), json.RawMessage(`{`))
	if err == nil || !strings.Contains(err.Error(), "invalid args") {
		t.Fatalf("非法参数应报错，实际: %v", err)
	}
}

func TestBash_MissingWorkDir(t *testing.T) {
	tl := NewBash(BashOptions{WorkDir: ""})
	_, err := run(t, tl, "echo hi")
	if err == nil || !strings.Contains(err.Error(), "工作目录") {
		t.Fatalf("未配置工作目录应报错，实际: %v", err)
	}
}

func TestBash_RunsInWorkDir(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker.txt")
	if err := os.WriteFile(marker, []byte("hi"), 0o600); err != nil {
		t.Fatalf("创建标记文件失败: %v", err)
	}

	tl := newTool(t, BashOptions{WorkDir: dir})
	out, err := run(t, tl, "dir /b")
	if err != nil {
		t.Fatalf("执行 dir 失败: %v", err)
	}
	if !strings.Contains(out, "marker.txt") {
		t.Errorf("命令应在指定目录执行，期望看到 marker.txt，实际:\n%s", out)
	}
}
