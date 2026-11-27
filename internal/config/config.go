package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	LLM   LLM   `yaml:"llm"`
	Agent Agent `yaml:"agent"`
	Tools Tools `yaml:"tools"`
}

// Tools 是本地工具的运行参数
type Tools struct {
	Bash Bash `yaml:"bash"`
}

// Bash bash 工具的沙箱边界
type Bash struct {
	// WorkDir 是命令唯一允许的工作目录，默认当前目录
	WorkDir string `yaml:"work_dir"`
	// TimeoutSeconds 单条命令的超时，默认 60 秒
	TimeoutSeconds int `yaml:"timeout_seconds"`
	// MaxOutputBytes 单条命令的输出上限，默认 8KB
	MaxOutputBytes int `yaml:"max_output_bytes"`
}

// LLM chat completions 客户端需要的参数
type LLM struct {
	BaseURL     string   `yaml:"base_url"`
	Model       string   `yaml:"model"`
	Effort      string   `yaml:"effort"`
	MaxTokens   int      `yaml:"max_tokens"`
	Temperature *float64 `yaml:"temperature"`
	APIKey      string   `yaml:"-"`
}

// Agent 循环需要的参数
type Agent struct {
	SystemPrompt string `yaml:"system_prompt"`
	MaxSteps     int    `yaml:"max_steps"`
}

// Load 读取 YAML 配置并合并环境变量，最后统一校验
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("打开配置文件 %s 失败: %w", path, err)
	}
	defer f.Close()

	c := Config{}
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true) // 配置文件里拼错字段名时直接报错，而不是静默忽略
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}

	c.LLM.APIKey = os.Getenv("LLM_APIKEY")

	if c.LLM.Effort == "" {
		c.LLM.Effort = "none"
	}
	if c.Tools.Bash.WorkDir == "" {
		c.Tools.Bash.WorkDir = "."
	}
	if c.Tools.Bash.TimeoutSeconds == 0 {
		c.Tools.Bash.TimeoutSeconds = 60
	}
	if c.Tools.Bash.MaxOutputBytes == 0 {
		c.Tools.Bash.MaxOutputBytes = 8 * 1024
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) validate() error {
	var missing []string
	// llm
	if c.LLM.BaseURL == "" {
		missing = append(missing, "llm.base_url")
	}
	if c.LLM.Model == "" {
		missing = append(missing, "llm.model")
	}
	if len(missing) > 0 {
		return fmt.Errorf("配置文件缺少必填项: %v", missing)
	}

	var noEnv []string
	if c.LLM.APIKey == "" {
		noEnv = append(noEnv, "LLM_APIKEY")
	}
	if len(noEnv) > 0 {
		return fmt.Errorf("缺少必填环境变量: %v", noEnv)
	}

	switch c.LLM.Effort {
	case "none", "low", "high", "max":
	default:
		return fmt.Errorf("llm.effort 非法: %q，可选 none/low/high/max", c.LLM.Effort)
	}

	if c.LLM.MaxTokens < 0 || c.LLM.MaxTokens > 393216 {
		return fmt.Errorf("llm.max_tokens 超出范围: %d", c.LLM.MaxTokens)
	}
	if c.LLM.Temperature != nil && (*c.LLM.Temperature < 0 || *c.LLM.Temperature > 2) {
		return fmt.Errorf("llm.temperature 超出范围: %v", *c.LLM.Temperature)
	}
	if c.Agent.MaxSteps < 1 || c.Agent.MaxSteps > 50 {
		return fmt.Errorf("agent.max_steps 超出范围: %d", c.Agent.MaxSteps)
	}
	if c.Tools.Bash.TimeoutSeconds < 1 || c.Tools.Bash.TimeoutSeconds > 600 {
		return fmt.Errorf("tools.bash.timeout_seconds 超出范围: %d（1-600）", c.Tools.Bash.TimeoutSeconds)
	}
	if c.Tools.Bash.MaxOutputBytes < 1 || c.Tools.Bash.MaxOutputBytes > 1<<20 {
		return fmt.Errorf("tools.bash.max_output_bytes 超出范围: %d（1-1048576）", c.Tools.Bash.MaxOutputBytes)
	}
	return nil
}
