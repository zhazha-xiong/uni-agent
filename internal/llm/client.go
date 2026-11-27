package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ChatClient 是 OpenAI 兼容协议的客户端实现
type ChatClient struct {
	apiKey      string
	baseURL     string
	model       string
	effort      ReasoningEffort
	maxTokens   int
	temperature *float64
	httpClient  *http.Client
}

// Options 是创建 ChatClient 所需的参数
type Options struct {
	APIKey      string
	BaseURL     string
	Model       string
	Effort      ReasoningEffort
	MaxTokens   int
	Temperature *float64
	// HTTPClient 为空时使用默认客户端，测试可注入
	HTTPClient *http.Client
}

var _ Client = (*ChatClient)(nil)

// NewChatClient 创建 OpenAI 兼容协议的客户端
func NewChatClient(o Options) (*ChatClient, error) {
	if o.MaxTokens < 0 || o.MaxTokens > 393216 {
		return nil, fmt.Errorf("max_tokens 超出范围: %d", o.MaxTokens)
	}
	if o.Temperature != nil && (*o.Temperature < 0 || *o.Temperature > 2) {
		return nil, fmt.Errorf("temperature 超出范围: %v", *o.Temperature)
	}

	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}

	c := &ChatClient{
		apiKey:      o.APIKey,
		baseURL:     strings.TrimRight(o.BaseURL, "/"),
		model:       o.Model,
		effort:      o.Effort,
		maxTokens:   o.MaxTokens,
		temperature: o.Temperature,
		httpClient:  hc,
	}
	return c, nil
}

// Stream 发起流式请求，返回的事件 channel 由生产端关闭
// 调用方必须读到 channel 关闭，或在提前放弃时取消 ctx
func (c *ChatClient) Stream(ctx context.Context, req *Request) (<-chan *StreamEvent, error) {
	chatReq, err := c.buildChatRequest(req, true)
	if err != nil {
		return nil, err
	}
	respBody, err := c.doHttpRequest(ctx, chatReq)
	if err != nil {
		return nil, err
	}

	messageChan := make(chan *StreamEvent)
	go func() {
		processStreamResp(ctx, respBody, messageChan)
	}()
	return messageChan, nil
}

// Call 发起非流式请求，等待完整回复后返回
func (c *ChatClient) Call(ctx context.Context, req *Request) (*ChatResponse, error) {
	chatReq, err := c.buildChatRequest(req, false)
	if err != nil {
		return nil, err
	}
	respBody, err := c.doHttpRequest(ctx, chatReq)
	if err != nil {
		return nil, err
	}
	return processCallResp(respBody)
}

// buildChatRequest 把中立的 Request 和客户端配置合并成线上格式
func (c *ChatClient) buildChatRequest(req *Request, stream bool) (*chatRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("request 为空")
	}
	chatReq := &chatRequest{
		Model:           c.model,
		Messages:        req.Messages,
		ReasoningEffort: c.effort,
		MaxTokens:       c.maxTokens,
		Temperature:     c.temperature,
		Stream:          stream,
		Tools:           req.Tools,
	}
	return chatReq, nil
}

// doHttpRequest 发送请求并返回未关闭的 response body，由调用方负责关闭
func (c *ChatClient) doHttpRequest(ctx context.Context, req *chatRequest) (io.ReadCloser, error) {
	if len(req.Messages) == 0 {
		return nil, fmt.Errorf("messages 为空")
	}
	reqBody, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("request body 序列化失败: %w", err)
	}
	url := c.baseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("创建 http request 失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	if req.Stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("发送 http request 失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("chat completions 返回 %s: %s", resp.Status, body)
	}

	return resp.Body, nil
}

func processCallResp(respBody io.ReadCloser) (*ChatResponse, error) {
	defer respBody.Close()
	resp, err := io.ReadAll(respBody)
	if err != nil {
		return nil, fmt.Errorf("读取 response body 失败: %w", err)
	}

	var chatResp ChatResponse
	if err := json.Unmarshal(resp, &chatResp); err != nil {
		return nil, fmt.Errorf("response 反序列化失败: %w", err)
	}
	if len(chatResp.Choices) == 0 {
		return nil, fmt.Errorf("response choices 为空")
	}
	return &chatResp, nil
}

// processStreamResp 逐行解析 SSE，把每一帧推给 channel，结束时关闭
func processStreamResp(ctx context.Context, respBody io.ReadCloser, messageChan chan *StreamEvent) {
	defer close(messageChan)
	defer respBody.Close()

	br := bufio.NewReader(respBody)
	for {
		var se StreamEvent
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")

			if strings.HasPrefix(line, "data: ") {
				data := strings.TrimPrefix(line, "data: ")

				if data == "[DONE]" {
					return
				}

				var chunk Chunk
				if err := json.Unmarshal([]byte(data), &chunk); err != nil {
					se.Err = fmt.Errorf("sse chunk 反序列化失败: %w", err)
					sendStreamEvent(ctx, messageChan, se)
					return
				}
				se.Chunk = &chunk
				sendStreamEvent(ctx, messageChan, se)
			}
		}
		if err == io.EOF {
			se.Err = fmt.Errorf("流在收到 [DONE] 之前结束")
			sendStreamEvent(ctx, messageChan, se)
			return
		}
		if err != nil {
			se.Err = fmt.Errorf("读取 sse 流失败: %w", err)
			sendStreamEvent(ctx, messageChan, se)
			return
		}
	}
}

// sendStreamEvent 推送一帧，ctx 取消时放弃推送
func sendStreamEvent(ctx context.Context, messageChan chan<- *StreamEvent, se StreamEvent) {
	select {
	case messageChan <- &se:
	case <-ctx.Done():
	}
}
