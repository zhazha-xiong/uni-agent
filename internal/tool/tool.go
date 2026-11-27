package tool

import (
	"context"
	"encoding/json"
)

// Tool 是一个可被模型调用的工具
type Tool struct {
	Name        string
	Description string
	// Schema 描述参数结构，序列化后作为 JSON Schema 交给模型
	Schema Param
	// Handler 执行工具，返回值会作为 tool 消息内容回灌给模型
	Handler func(ctx context.Context, args json.RawMessage) (string, error)
}

// Param 是一个 JSON Schema 节点，只覆盖工具参数用得到的子集
type Param struct {
	Type        string           `json:"type"` // object / string / integer / number / boolean / array
	Description string           `json:"description,omitempty"`
	Properties  map[string]Param `json:"properties,omitempty"` // type=object 时
	Required    []string         `json:"required,omitempty"`   // type=object 时
	Items       *Param           `json:"items,omitempty"`      // type=array 时
	Enum        []any            `json:"enum,omitempty"`
	Default     any              `json:"default,omitempty"`
}

// Object 构造一个 object 节点，required 列出必填字段
func Object(props map[string]Param, required ...string) Param {
	return Param{Type: "object", Properties: props, Required: required}
}

// String 构造一个 string 节点
func String(desc string) Param {
	return Param{Type: "string", Description: desc}
}

// Number 构造一个 number 节点
func Number(desc string) Param {
	return Param{Type: "number", Description: desc}
}

// Integer 构造一个 integer 节点
func Integer(desc string) Param {
	return Param{Type: "integer", Description: desc}
}

// Boolean 构造一个 boolean 节点
func Boolean(desc string) Param {
	return Param{Type: "boolean", Description: desc}
}

// ArrayOf 构造一个 array 节点，元素结构由 items 决定
func ArrayOf(items Param, desc string) Param {
	return Param{Type: "array", Description: desc, Items: &items}
}

// EnumOf 构造一个带枚举约束的节点，typ 由调用方决定
func EnumOf(typ, desc string, values ...any) Param {
	return Param{Type: typ, Description: desc, Enum: values}
}
