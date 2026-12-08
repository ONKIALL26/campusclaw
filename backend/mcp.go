package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const mcpVersion = "2025-03-26"
const hintTool = "knowledge_hint"
const reviewTool = "my_review_summary"

type toolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"inputSchema"`
}

var mcpTools = []toolInfo{
	{hintTool, "按当前学生所属班级提供讲义中的知识点提示。", map[string]any{"type": "object", "properties": map[string]any{"query": map[string]string{"type": "string"}}, "required": []string{"query"}, "additionalProperties": false}},
	{reviewTool, "汇总当前学生自己的待复习知识点和数量。", map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}},
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type rpcMessage struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}
type toolPayload struct {
	Text string `json:"text"`
	Type string `json:"type"`
}
type toolResult struct {
	Content []toolPayload `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func (a *app) mcpRoutes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", a.health)
	m.HandleFunc("POST /mcp", a.mcpEndpoint)
	m.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Allow", "POST"); w.WriteHeader(405) })
	return m
}

func (a *app) mcpEndpoint(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || a.cfg.mcpToken == "" || subtle.ConstantTimeCompare([]byte(token(r)), []byte(a.cfg.mcpToken)) != 1 {
		fail(w, 401, "MCP authentication required")
		return
	}
	var message rpcMessage
	if !decode(w, r, &message) {
		return
	}
	if message.Version != "2.0" {
		ok(w, 400, rpcMessage{Version: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32600, "Invalid JSON-RPC version"}})
		return
	}
	if len(message.ID) == 0 {
		w.WriteHeader(202)
		return
	}
	response := rpcMessage{Version: "2.0", ID: message.ID}
	switch message.Method {
	case "initialize":
		response.Result = map[string]any{"protocolVersion": mcpVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "campusclaw-classroom", "version": "1.0.0"}}
	case "ping":
		response.Result = map[string]any{}
	case "tools/list":
		response.Result = map[string]any{"tools": mcpTools}
	case "tools/call":
		var call struct {
			Name      string `json:"name"`
			Arguments struct {
				Query string `json:"query"`
			} `json:"arguments"`
		}
		if json.Unmarshal(message.Params, &call) != nil {
			response.Error = &rpcError{-32602, "Invalid tool parameters"}
			break
		}
		content, err := a.toolContent(r.Context(), r.Header.Get("X-CampusClaw-Actor"), call.Name, call.Arguments.Query)
		if err != nil {
			response.Result = toolResult{[]toolPayload{{err.Error(), "text"}}, true}
			break
		}
		response.Result = toolResult{Content: []toolPayload{{content, "text"}}}
	default:
		response.Error = &rpcError{-32601, "Method not found"}
	}
	ok(w, 200, response)
}

func (a *app) toolContent(ctx context.Context, actor, name, query string) (string, error) {
	var classID, role string
	if err := a.db.QueryRowContext(ctx, "SELECT class_id,role FROM users WHERE id=?", actor).Scan(&classID, &role); err != nil || role != "student" {
		return "", errors.New("当前用户不能使用该学情工具")
	}
	switch name {
	case hintTool:
		if !bounded(query, 2, 240) {
			return "", errors.New("查询长度不符合要求")
		}
		hits, err := a.retrieve(ctx, classID, query, true)
		if err != nil {
			return "", errors.New("讲义暂时不可检索")
		}
		if len(hits) == 0 {
			return "没有匹配的本班讲义。", nil
		}
		return fmt.Sprintf("可以从本班讲义《%s》的片段 %d 开始复习。", hits[0].Title, hits[0].Part), nil
	case reviewTool:
		rows, err := a.db.QueryContext(ctx, `SELECT x.topic,COUNT(*) FROM reviews r JOIN submissions s ON s.id=r.submission_id
			JOIN assignments x ON x.id=s.assignment_id WHERE x.class_id=? AND s.student_id=? AND r.active=1
			AND r.status<>'done' GROUP BY x.topic ORDER BY COUNT(*) DESC,x.topic LIMIT 8`, classID, actor)
		if err != nil {
			return "", errors.New("暂时无法读取复习摘要")
		}
		defer rows.Close()
		parts := []string{}
		for rows.Next() {
			var topic string
			var n int
			if err = rows.Scan(&topic, &n); err != nil {
				return "", errors.New("暂时无法读取复习摘要")
			}
			parts = append(parts, fmt.Sprintf("%s %d 题", topic, n))
		}
		if rows.Err() != nil {
			return "", errors.New("暂时无法读取复习摘要")
		}
		if len(parts) == 0 {
			return "你目前没有待复习的错题。", nil
		}
		return "你的待复习知识点为：" + strings.Join(parts, "、") + "。", nil
	default:
		return "", errors.New("工具不在允许列表中")
	}
}

func (a *app) mcpRequest(ctx context.Context, actor, method string, params any, notify bool, out any) error {
	data := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if !notify {
		data["id"] = 1
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", a.cfg.mcpURL, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+a.cfg.mcpToken)
	req.Header.Set("MCP-Protocol-Version", mcpVersion)
	if actor != "" {
		req.Header.Set("X-CampusClaw-Actor", actor)
	}
	response, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return errors.New("MCP 服务暂时不可用")
	}
	if notify {
		return nil
	}
	var result struct {
		Result json.RawMessage
		Error  *rpcError
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return err
	}
	if result.Error != nil || len(result.Result) == 0 {
		return errors.New("MCP 返回错误")
	}
	return json.Unmarshal(result.Result, out)
}

func (a *app) initializeMCP(ctx context.Context) error {
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	err := a.mcpRequest(ctx, "", "initialize", map[string]any{"protocolVersion": mcpVersion, "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "campusclaw-assistant", "version": "1.0.0"}}, false, &result)
	if err != nil {
		return err
	}
	if result.ProtocolVersion != mcpVersion {
		return errors.New("MCP 服务版本不兼容")
	}
	return a.mcpRequest(ctx, "", "notifications/initialized", map[string]any{}, true, nil)
}

func (a *app) findTools(ctx context.Context) ([]toolInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := a.initializeMCP(ctx); err != nil {
		return nil, err
	}
	var result struct {
		Tools []toolInfo `json:"tools"`
	}
	err := a.mcpRequest(ctx, "", "tools/list", map[string]any{}, false, &result)
	return result.Tools, err
}

func (a *app) discover(w http.ResponseWriter, r *http.Request, u identity) {
	t, err := a.findTools(r.Context())
	if err != nil {
		fail(w, 502, "未能连接项目的 MCP 服务")
		return
	}
	ok(w, 200, t)
}

func (a *app) callTool(ctx context.Context, actor, name, q string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := a.initializeMCP(ctx); err != nil {
		return "", err
	}
	var result toolResult
	args := map[string]string{}
	if name == hintTool {
		args["query"] = q
	}
	if err := a.mcpRequest(ctx, actor, "tools/call", map[string]any{"name": name, "arguments": args}, false, &result); err != nil {
		return "", err
	}
	if result.IsError || len(result.Content) == 0 {
		return "", errors.New("工具执行失败")
	}
	return result.Content[0].Text, nil
}
