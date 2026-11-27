package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validYAML = `llm:
  base_url: https://api.deepseek.com
  model: deepseek-flash
  effort: low
  max_tokens: 2048
  temperature: 0.3
agent:
  max_steps: 10
  system_prompt: |
    你是一个测试用的 agent
`

// writeConfig 把内容写进临时目录并返回路径
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("写入临时配置失败: %v", err)
	}
	return p
}

func TestLoad_OK(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, validYAML)

	c, err := Load(p)
	if err != nil {
		t.Fatalf("期望加载成功，实际报错: %v", err)
	}
	if c.LLM.BaseURL != "https://api.deepseek.com" {
		t.Errorf("BaseURL = %q", c.LLM.BaseURL)
	}
	if c.LLM.Model != "deepseek-flash" {
		t.Errorf("Model = %q", c.LLM.Model)
	}
	if c.LLM.MaxTokens != 2048 {
		t.Errorf("MaxTokens = %d, 期望 2048", c.LLM.MaxTokens)
	}
	if c.LLM.Effort != "low" {
		t.Errorf("Effort = %q, 期望 low", c.LLM.Effort)
	}
	if c.LLM.Temperature == nil || *c.LLM.Temperature != 0.3 {
		t.Errorf("Temperature = %v, 期望 0.3", c.LLM.Temperature)
	}
	if c.LLM.APIKey != "sk-test" {
		t.Errorf("APIKey = %q, 期望来自环境变量 sk-test", c.LLM.APIKey)
	}
	if c.Agent.MaxSteps != 10 {
		t.Errorf("Agent.MaxSteps = %d, 期望 10", c.Agent.MaxSteps)
	}
	if !strings.Contains(c.Agent.SystemPrompt, "测试用的 agent") {
		t.Errorf("SystemPrompt 解析错误: %q", c.Agent.SystemPrompt)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")

	_, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err == nil {
		t.Fatal("配置文件不存在时应返回错误")
	}
	if !strings.Contains(err.Error(), "nope.yaml") {
		t.Errorf("错误信息应包含文件路径，实际: %v", err)
	}
}

func TestLoad_BadYAML(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, "llm: [unclosed")

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "解析配置文件") {
		t.Fatalf("非法 YAML 应报错，实际: %v", err)
	}
}

func TestLoad_UnknownField(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	// modle 是拼错的字段名，严格模式应当报错而不是静默忽略
	p := writeConfig(t, strings.Replace(validYAML, "model:", "modle:", 1))

	_, err := Load(p)
	if err == nil {
		t.Fatal("未知字段应报错")
	}
}

func TestLoad_EffortDefaultsToNone(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "  effort: low\n", "", 1))

	c, err := Load(p)
	if err != nil {
		t.Fatalf("期望加载成功，实际报错: %v", err)
	}
	if c.LLM.Effort != "none" {
		t.Errorf("Effort = %q, 未设置时应默认 none", c.LLM.Effort)
	}
}

func TestLoad_EffortInvalid(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "effort: low", "effort: turbo", 1))

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatalf("非法 effort 应报错，实际: %v", err)
	}
}

func TestLoad_TemperatureOptional(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "  temperature: 0.3\n", "", 1))

	c, err := Load(p)
	if err != nil {
		t.Fatalf("期望加载成功，实际报错: %v", err)
	}
	if c.LLM.Temperature != nil {
		t.Errorf("Temperature = %v, 未设置时应为 nil", *c.LLM.Temperature)
	}
}

func TestLoad_TemperatureOutOfRange(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "temperature: 0.3", "temperature: 9", 1))

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "temperature") {
		t.Fatalf("超范围 temperature 应报错，实际: %v", err)
	}
}

func TestLoad_MissingModel(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "  model: deepseek-flash\n", "", 1))

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "llm.model") {
		t.Fatalf("缺少 model 应报错，实际: %v", err)
	}
}

func TestLoad_MissingAPIKeyEnv(t *testing.T) {
	t.Setenv("LLM_APIKEY", "")
	p := writeConfig(t, validYAML)

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "LLM_APIKEY") {
		t.Fatalf("缺少 LLM_APIKEY 应报错，实际: %v", err)
	}
}

func TestLoad_MaxStepsOutOfRange(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, strings.Replace(validYAML, "max_steps: 10", "max_steps: 0", 1))

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "max_steps") {
		t.Fatalf("非法 max_steps 应报错，实际: %v", err)
	}
}

func TestLoad_ReportsAllMissing(t *testing.T) {
	t.Setenv("LLM_APIKEY", "")
	p := writeConfig(t, "llm: {}\nagent: {}\n")

	_, err := Load(p)
	if err == nil {
		t.Fatal("全部缺失时应返回错误")
	}
	for _, want := range []string{"llm.base_url", "llm.model"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息应包含 %s，实际: %v", want, err)
		}
	}
}

func TestLoad_ToolsDefaults(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, validYAML) // validYAML 里没有 tools 段

	c, err := Load(p)
	if err != nil {
		t.Fatalf("期望加载成功，实际报错: %v", err)
	}
	if c.Tools.Bash.WorkDir != "." {
		t.Errorf("WorkDir = %q, 默认应为 .", c.Tools.Bash.WorkDir)
	}
	// timeout 与输出上限的 0 值表示"交给工具层用默认"，默认值只在 local 包维护
	if c.Tools.Bash.TimeoutSeconds != 0 {
		t.Errorf("TimeoutSeconds = %d, 未配置时应为 0", c.Tools.Bash.TimeoutSeconds)
	}
	if c.Tools.Bash.MaxOutputBytes != 0 {
		t.Errorf("MaxOutputBytes = %d, 未配置时应为 0", c.Tools.Bash.MaxOutputBytes)
	}
}

func TestLoad_ToolsParsed(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, validYAML+`
tools:
  bash:
    work_dir: D:/workspace
    timeout_seconds: 30
    max_output_bytes: 4096
`)

	c, err := Load(p)
	if err != nil {
		t.Fatalf("期望加载成功，实际报错: %v", err)
	}
	if c.Tools.Bash.WorkDir != "D:/workspace" {
		t.Errorf("WorkDir = %q", c.Tools.Bash.WorkDir)
	}
	if c.Tools.Bash.TimeoutSeconds != 30 {
		t.Errorf("TimeoutSeconds = %d", c.Tools.Bash.TimeoutSeconds)
	}
	if c.Tools.Bash.MaxOutputBytes != 4096 {
		t.Errorf("MaxOutputBytes = %d", c.Tools.Bash.MaxOutputBytes)
	}
}

func TestLoad_BashTimeoutOutOfRange(t *testing.T) {
	t.Setenv("LLM_APIKEY", "sk-test")
	p := writeConfig(t, validYAML+`
tools:
  bash:
    timeout_seconds: 601
`)

	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "timeout_seconds") {
		t.Fatalf("超范围 timeout 应报错，实际: %v", err)
	}
}
