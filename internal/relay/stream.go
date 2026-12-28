package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mixtusmax/norn-api/internal/billing"
	"github.com/mixtusmax/norn-api/internal/domain"
)

const (
	streamBaseWriteTimeout = 30 * time.Second
	streamMinDrainBytesSec = 8 << 10 // 8 KiB/s minimum slow-client drain rate
)

// streamGuard enforces an adaptive per-connection write deadline (preventing dead/slow clients
// from pinning SSE goroutines forever) and emits zero-overhead SSE ": keep-alive" heartbeats only
// when an upstream stays silent longer than pingInterval.
type streamGuard struct {
	w            http.ResponseWriter
	rc           *http.ResponseController
	flusher      http.Flusher
	canFlush     bool
	mu           sync.Mutex
	closed       bool
	drainBy      time.Time
	lastDeadline time.Time
	pingInterval time.Duration
	pingTimer    *time.Timer
}

func newStreamGuard(w http.ResponseWriter, pingInterval time.Duration) *streamGuard {
	flusher, canFlush := w.(http.Flusher)
	g := &streamGuard{
		w:            w,
		rc:           http.NewResponseController(w),
		flusher:      flusher,
		canFlush:     canFlush,
		pingInterval: pingInterval,
	}
	if pingInterval > 0 {
		g.mu.Lock()
		g.pingTimer = time.AfterFunc(pingInterval, g.sendKeepAlive)
		g.mu.Unlock()
	}
	return g
}

func (g *streamGuard) applyDeadlineLocked(n int) {
	now := time.Now()
	if !g.lastDeadline.IsZero() && now.Sub(g.lastDeadline) < time.Second && n < 64<<10 {
		return
	}
	if g.drainBy.Before(now) {
		g.drainBy = now
	}
	g.drainBy = g.drainBy.Add(time.Duration(n) * time.Second / streamMinDrainBytesSec)
	_ = g.rc.SetWriteDeadline(g.drainBy.Add(streamBaseWriteTimeout))
	g.lastDeadline = now
}

func (g *streamGuard) writeAndFlush(p []byte) error {
	if g.pingInterval > 0 {
		g.mu.Lock()
		defer g.mu.Unlock()
	}
	g.applyDeadlineLocked(len(p))
	if _, err := g.w.Write(p); err != nil {
		return err
	}
	if g.canFlush {
		g.flusher.Flush()
	}
	if g.pingTimer != nil {
		g.pingTimer.Reset(g.pingInterval)
	}
	return nil
}

func (g *streamGuard) writeSSE(eventName string, data []byte) error {
	if g.pingInterval > 0 {
		g.mu.Lock()
		defer g.mu.Unlock()
	}
	totalLen := len(data) + len(eventName) + 16
	g.applyDeadlineLocked(totalLen)
	if eventName != "" {
		if _, err := fmt.Fprintf(g.w, "event: %s\n", eventName); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(g.w, "data: %s\n\n", data); err != nil {
		return err
	}
	if g.canFlush {
		g.flusher.Flush()
	}
	if g.pingTimer != nil {
		g.pingTimer.Reset(g.pingInterval)
	}
	return nil
}

func (g *streamGuard) sendKeepAlive() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.applyDeadlineLocked(14)
	if _, err := g.w.Write([]byte(": keep-alive\n\n")); err != nil {
		return
	}
	if g.canFlush {
		g.flusher.Flush()
	}
	if g.pingTimer != nil && !g.closed {
		g.pingTimer.Reset(g.pingInterval)
	}
}

func (g *streamGuard) Close() {
	if g.pingInterval > 0 {
		g.mu.Lock()
		g.closed = true
		if g.pingTimer != nil {
			g.pingTimer.Stop()
		}
		g.mu.Unlock()
	}
	// Clear write deadline so HTTP/1.1 keep-alive connections reused by the client never inherit a stream deadline.
	if !g.lastDeadline.IsZero() {
		_ = g.rc.SetWriteDeadline(time.Time{})
	}
}

type streamDelta struct {
	Text         string
	Reasoning    string
	ToolIndex    int
	ToolStart    *ContentPart
	ToolArgDelta string
	FinishReason string
}

// streamTranslate performs live cross-protocol SSE stream translation from ch.Protocol -> req.InboundProtocol,
// translating text, thinking/reasoning, and incremental tool-call JSON deltas while extracting exact usage.
func streamTranslate(
	ctx context.Context,
	w http.ResponseWriter,
	resp *http.Response,
	reqID string,
	req CanonicalRequest,
	ch domain.Channel,
	ttftMs int,
	start time.Time,
	retried bool,
) ForwardResult {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	guard := newStreamGuard(w, time.Duration(req.Pipeline.SSEPingIntervalMs)*time.Millisecond)
	defer guard.Close()
	writeSSE := guard.writeSSE

	var (
		usage            billing.Usage
		finishReason     = "stop"
		anthStarted      = false
		anthBlockIdx     = 0
		anthActiveType   = ""
		nextToolIdx      = 0
		toolIdxByBlock   = map[int]int{}
		sawToolCall      = false
		stripReasoning   = req.InboundProtocol == domain.ProtocolOpenAIChat && req.Pipeline.StripReasoningLegacy
	)

	// Emit Anthropic message_start prelude immediately if target client expects Anthropic SSE
	if req.InboundProtocol == domain.ProtocolAnthropic {
		prelude, _ := json.Marshal(map[string]any{
			"type": "message_start",
			"message": map[string]any{
				"id": reqID, "type": "message", "role": "assistant", "model": req.Model,
				"content": []any{}, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
			},
		})
		_ = writeSSE("message_start", prelude)
		anthStarted = true
	}

	emitDelta := func(d streamDelta) error {
		if d.FinishReason != "" {
			finishReason = d.FinishReason
		}
		if stripReasoning {
			d.Reasoning = ""
		}

		switch req.InboundProtocol {
		case domain.ProtocolOpenAIChat:
			deltaObj := map[string]any{}
			if d.Reasoning != "" {
				deltaObj["reasoning_content"] = d.Reasoning
			}
			if d.Text != "" {
				deltaObj["content"] = d.Text
			}
			if d.ToolStart != nil {
				sawToolCall = true
				deltaObj["tool_calls"] = []map[string]any{{
					"index": d.ToolIndex,
					"id":    d.ToolStart.ToolCallID,
					"type":  "function",
					"function": map[string]any{
						"name":      d.ToolStart.ToolName,
						"arguments": d.ToolStart.ToolArguments,
					},
				}}
			} else if d.ToolArgDelta != "" {
				sawToolCall = true
				deltaObj["tool_calls"] = []map[string]any{{
					"index":    d.ToolIndex,
					"function": map[string]any{"arguments": d.ToolArgDelta},
				}}
			}
			if len(deltaObj) == 0 {
				return nil
			}
			chunk, _ := json.Marshal(map[string]any{
				"id":     reqID,
				"object": "chat.completion.chunk",
				"model":  req.Model,
				"choices": []map[string]any{{
					"index": 0, "delta": deltaObj, "finish_reason": nil,
				}},
			})
			return writeSSE("", chunk)

		case domain.ProtocolAnthropic:
			closePrev := func() error {
				if anthActiveType == "" {
					return nil
				}
				stopBlk, _ := json.Marshal(map[string]any{"type": "content_block_stop", "index": anthBlockIdx})
				anthBlockIdx++
				anthActiveType = ""
				return writeSSE("content_block_stop", stopBlk)
			}
			if d.Reasoning != "" {
				if anthActiveType != "thinking" {
					if err := closePrev(); err != nil {
						return err
					}
					startBlk, _ := json.Marshal(map[string]any{
						"type": "content_block_start", "index": anthBlockIdx,
						"content_block": map[string]any{"type": "thinking", "thinking": ""},
					})
					if err := writeSSE("content_block_start", startBlk); err != nil {
						return err
					}
					anthActiveType = "thinking"
				}
				ev, _ := json.Marshal(map[string]any{
					"type": "content_block_delta", "index": anthBlockIdx,
					"delta": map[string]any{"type": "thinking_delta", "thinking": d.Reasoning},
				})
				if err := writeSSE("content_block_delta", ev); err != nil {
					return err
				}
			}
			if d.Text != "" {
				if anthActiveType != "text" {
					if err := closePrev(); err != nil {
						return err
					}
					startBlk, _ := json.Marshal(map[string]any{
						"type": "content_block_start", "index": anthBlockIdx,
						"content_block": map[string]any{"type": "text", "text": ""},
					})
					if err := writeSSE("content_block_start", startBlk); err != nil {
						return err
					}
					anthActiveType = "text"
				}
				ev, _ := json.Marshal(map[string]any{
					"type": "content_block_delta", "index": anthBlockIdx,
					"delta": map[string]any{"type": "text_delta", "text": d.Text},
				})
				if err := writeSSE("content_block_delta", ev); err != nil {
					return err
				}
			}
			if d.ToolStart != nil {
				sawToolCall = true
				if err := closePrev(); err != nil {
					return err
				}
				startBlk, _ := json.Marshal(map[string]any{
					"type": "content_block_start", "index": anthBlockIdx,
					"content_block": map[string]any{"type": "tool_use", "id": d.ToolStart.ToolCallID, "name": d.ToolStart.ToolName, "input": map[string]any{}},
				})
				if err := writeSSE("content_block_start", startBlk); err != nil {
					return err
				}
				anthActiveType = "tool_use"
				if d.ToolStart.ToolArguments != "" {
					ev, _ := json.Marshal(map[string]any{
						"type": "content_block_delta", "index": anthBlockIdx,
						"delta": map[string]any{"type": "input_json_delta", "partial_json": d.ToolStart.ToolArguments},
					})
					return writeSSE("content_block_delta", ev)
				}
			} else if d.ToolArgDelta != "" {
				sawToolCall = true
				ev, _ := json.Marshal(map[string]any{
					"type": "content_block_delta", "index": anthBlockIdx,
					"delta": map[string]any{"type": "input_json_delta", "partial_json": d.ToolArgDelta},
				})
				return writeSSE("content_block_delta", ev)
			}
			return nil

		case domain.ProtocolOpenAIResponses:
			if d.Text != "" {
				ev, _ := json.Marshal(map[string]any{"type": "response.output_text.delta", "delta": d.Text})
				return writeSSE("response.output_text.delta", ev)
			}
			if d.Reasoning != "" {
				ev, _ := json.Marshal(map[string]any{"type": "response.reasoning_summary_text.delta", "delta": d.Reasoning})
				return writeSSE("response.reasoning_summary_text.delta", ev)
			}
			if d.ToolArgDelta != "" {
				sawToolCall = true
				ev, _ := json.Marshal(map[string]any{"type": "response.function_call_arguments.delta", "delta": d.ToolArgDelta})
				return writeSSE("response.function_call_arguments.delta", ev)
			}
			return nil

		case domain.ProtocolGemini:
			parts := make([]map[string]any, 0)
			if d.Reasoning != "" {
				parts = append(parts, map[string]any{"thought": true, "text": d.Reasoning})
			}
			if d.Text != "" {
				parts = append(parts, map[string]any{"text": d.Text})
			}
			if d.ToolStart != nil {
				sawToolCall = true
				var argsObj any = map[string]any{}
				if d.ToolStart.ToolArguments != "" {
					_ = json.Unmarshal([]byte(d.ToolStart.ToolArguments), &argsObj)
				}
				parts = append(parts, map[string]any{
					"functionCall": map[string]any{"id": d.ToolStart.ToolCallID, "name": d.ToolStart.ToolName, "args": argsObj},
				})
			}
			if len(parts) == 0 {
				return nil
			}
			ev, _ := json.Marshal(map[string]any{
				"modelVersion": req.Model,
				"candidates":   []map[string]any{{"content": map[string]any{"role": "model", "parts": parts}}},
			})
			return writeSSE("", ev)
		}
		return nil
	}

	reader := sseReaderPool.Get().(*bufio.Reader)
	reader.Reset(resp.Body)
	defer func() {
		reader.Reset(nil)
		sseReaderPool.Put(reader)
	}()
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if bytes.HasPrefix(trimmed, []byte("data:")) {
				payload := bytes.TrimSpace(bytes.TrimPrefix(trimmed, []byte("data:")))
				if len(payload) > 0 && !bytes.Equal(payload, []byte("[DONE]")) {
					ExtractSSEUsage(payload, &usage)
					deltas := parseUpstreamSSEData(ch.Protocol, payload, toolIdxByBlock, &nextToolIdx)
					for _, d := range deltas {
						if wErr := emitDelta(d); wErr != nil {
							return ForwardResult{
								Channel: ch, StatusCode: 499, Retried: retried, TTFTMs: ttftMs,
								DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
								ErrorSummary: "client stream write closed", Aborted: true,
							}
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			if ctx.Err() != nil {
				return ForwardResult{
					Channel: ch, StatusCode: 499, Retried: retried, TTFTMs: ttftMs,
					DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
					ErrorSummary: "client disconnected mid-stream", Aborted: true,
				}
			}
			_ = writeSSE("error", []byte(`{"error":{"message":"upstream stream interrupted"}}`))
			return ForwardResult{
				Channel: ch, StatusCode: http.StatusBadGateway, Retried: retried, TTFTMs: ttftMs,
				DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
				ErrorSummary: "upstream stream interrupted mid-flight", Aborted: true,
			}
		}
	}

	// Emit protocol-compliant terminal SSE frames
	if sawToolCall {
		finishReason = "tool_calls"
	}
	switch req.InboundProtocol {
	case domain.ProtocolOpenAIChat:
		finalChunk, _ := json.Marshal(map[string]any{
			"id": reqID, "object": "chat.completion.chunk", "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": finishReason}},
			"usage": map[string]any{
				"prompt_tokens":     usage.InputTokens,
				"completion_tokens": usage.OutputTokens,
				"total_tokens":      usage.InputTokens + usage.OutputTokens,
				"prompt_tokens_details": map[string]any{
					"cached_tokens": usage.CacheReadTokens,
				},
			},
		})
		_ = writeSSE("", finalChunk)
		_ = guard.writeAndFlush([]byte("data: [DONE]\n\n"))

	case domain.ProtocolAnthropic:
		if anthStarted {
			if anthActiveType != "" {
				stopBlk, _ := json.Marshal(map[string]any{"type": "content_block_stop", "index": anthBlockIdx})
				_ = writeSSE("content_block_stop", stopBlk)
			}
			sr := "end_turn"
			if sawToolCall || finishReason == "tool_calls" {
				sr = "tool_use"
			}
			md, _ := json.Marshal(map[string]any{
				"type":  "message_delta",
				"delta": map[string]any{"stop_reason": sr},
				"usage": map[string]any{"output_tokens": usage.OutputTokens},
			})
			_ = writeSSE("message_delta", md)
			_ = writeSSE("message_stop", []byte(`{"type":"message_stop"}`))
		}

	case domain.ProtocolOpenAIResponses:
		comp, _ := json.Marshal(map[string]any{
			"type": "response.completed",
			"response": map[string]any{
				"id": reqID, "status": "completed", "model": req.Model,
				"usage": map[string]any{
					"input_tokens": usage.InputTokens, "output_tokens": usage.OutputTokens,
					"input_tokens_details": map[string]any{"cached_tokens": usage.CacheReadTokens},
				},
			},
		})
		_ = writeSSE("response.completed", comp)
	}

	return ForwardResult{
		Channel: ch, StatusCode: http.StatusOK, Retried: retried, TTFTMs: ttftMs,
		DurationMs: int(time.Since(start).Milliseconds()), Usage: usage,
	}
}

func parseUpstreamSSEData(proto domain.Protocol, payload []byte, toolIdxByBlock map[int]int, nextToolIdx *int) []streamDelta {
	switch proto {
	case domain.ProtocolAnthropic:
		var ev struct {
			Type         string `json:"type"`
			Index        int    `json:"index"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
		}
		if json.Unmarshal(payload, &ev) != nil {
			return nil
		}
		switch ev.Type {
		case "content_block_start":
			if ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
				idx := *nextToolIdx
				*nextToolIdx++
				toolIdxByBlock[ev.Index] = idx
				return []streamDelta{{
					ToolIndex: idx,
					ToolStart: &ContentPart{Type: "tool_use", ToolCallID: ev.ContentBlock.ID, ToolName: ev.ContentBlock.Name},
				}}
			}
		case "content_block_delta":
			if ev.Delta == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				return []streamDelta{{Text: ev.Delta.Text}}
			case "thinking_delta":
				return []streamDelta{{Reasoning: ev.Delta.Thinking}}
			case "input_json_delta":
				idx := toolIdxByBlock[ev.Index]
				return []streamDelta{{ToolIndex: idx, ToolArgDelta: ev.Delta.PartialJSON}}
			}
		case "message_delta":
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				return []streamDelta{{FinishReason: mapAnthropicStopReason(ev.Delta.StopReason)}}
			}
		}

	case domain.ProtocolOpenAIChat:
		var ev struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal(payload, &ev) != nil || len(ev.Choices) == 0 {
			return nil
		}
		c := ev.Choices[0]
		out := make([]streamDelta, 0, 2)
		r := c.Delta.ReasoningContent
		if r == "" {
			r = c.Delta.Reasoning
		}
		if c.Delta.Content != "" || r != "" || c.FinishReason != "" {
			out = append(out, streamDelta{Text: c.Delta.Content, Reasoning: r, FinishReason: c.FinishReason})
		}
		for _, tc := range c.Delta.ToolCalls {
			if tc.ID != "" || tc.Function.Name != "" {
				out = append(out, streamDelta{
					ToolIndex: tc.Index,
					ToolStart: &ContentPart{
						Type: "tool_use", ToolCallID: tc.ID, ToolName: tc.Function.Name, ToolArguments: tc.Function.Arguments,
					},
				})
			} else if tc.Function.Arguments != "" {
				out = append(out, streamDelta{ToolIndex: tc.Index, ToolArgDelta: tc.Function.Arguments})
			}
		}
		return out

	case domain.ProtocolOpenAIResponses:
		var ev struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		}
		if json.Unmarshal(payload, &ev) != nil {
			return nil
		}
		switch ev.Type {
		case "response.output_text.delta":
			return []streamDelta{{Text: ev.Delta}}
		case "response.reasoning_summary_text.delta":
			return []streamDelta{{Reasoning: ev.Delta}}
		case "response.function_call_arguments.delta":
			return []streamDelta{{ToolIndex: 0, ToolArgDelta: ev.Delta}}
		}

	case domain.ProtocolGemini:
		var ev struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						FunctionCall *struct {
							ID   string          `json:"id"`
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if json.Unmarshal(payload, &ev) != nil || len(ev.Candidates) == 0 {
			return nil
		}
		out := make([]streamDelta, 0)
		for _, p := range ev.Candidates[0].Content.Parts {
			if p.FunctionCall != nil {
				idx := *nextToolIdx
				*nextToolIdx++
				cid := p.FunctionCall.ID
				if cid == "" {
					cid = fmt.Sprintf("call_gem_%d", idx)
				}
				args := "{}"
				if len(p.FunctionCall.Args) > 0 {
					args = string(p.FunctionCall.Args)
				}
				out = append(out, streamDelta{
					ToolIndex: idx,
					ToolStart: &ContentPart{Type: "tool_use", ToolCallID: cid, ToolName: p.FunctionCall.Name, ToolArguments: args},
				})
			} else if p.Thought && p.Text != "" {
				out = append(out, streamDelta{Reasoning: p.Text})
			} else if p.Text != "" {
				out = append(out, streamDelta{Text: p.Text})
			}
		}
		return out
	}
	return nil
}

// sanitizeSameProtoSSELine removes reasoning_content / reasoning from OpenAI Chat SSE lines when StripReasoningLegacy is active.
func sanitizeSameProtoSSELine(line []byte) []byte {
	trimmed := bytes.TrimSpace(line)
	if !bytes.HasPrefix(trimmed, []byte("data:")) {
		return line
	}
	payload := bytes.TrimSpace(bytes.TrimPrefix(trimmed, []byte("data:")))
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return line
	}
	if !strings.Contains(string(payload), "reasoning") {
		return line
	}
	stripped := StripReasoningFromOpenAIChatJSON(payload)
	return append(append([]byte("data: "), stripped...), '\n')
}
