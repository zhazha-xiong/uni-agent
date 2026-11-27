package tool

import "sort"

// Registry 保存一组工具，按名称索引
// 目前只在启动期写入，不做并发保护
type Registry struct {
	tools map[string]Tool
}

// NewRegistry 创建一个空注册表
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

// Register 注册工具，同名工具会被后注册的覆盖
func (r *Registry) Register(t Tool) {
	r.tools[t.Name] = t
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// All 按名称排序返回，保证发给模型的工具列表稳定
func (r *Registry) All() []Tool {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]Tool, 0, len(names))
	for _, name := range names {
		out = append(out, r.tools[name])
	}
	return out
}
