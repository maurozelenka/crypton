package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Streamable HTTP client for the MCP tools capability. No ambient credentials.
type mcpClient struct {
	endpoint, session, version string
	seq                        int
}
type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"inputSchema"`
}
type rpcReply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

var mcpHTTP = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c *mcpClient) rpc(ctx context.Context, method string, params any, dest any) error {
	payload := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if dest != nil {
		c.seq++
		payload["id"] = c.seq
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := doRequestWithRetry(ctx, mcpHTTP, func() (*http.Request, error) {
		req, rerr := http.NewRequestWithContext(ctx, "POST", c.endpoint, bytes.NewReader(raw))
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		if c.session != "" {
			req.Header.Set("Mcp-Session-Id", c.session)
		}
		if method != "initialize" {
			req.Header.Set("MCP-Protocol-Version", c.version)
		}
		return req, nil
	}, 2)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("MCP %s: %s", method, resp.Status)
	}
	if method == "initialize" {
		c.session = resp.Header.Get("Mcp-Session-Id")
	}
	if dest == nil {
		return nil
	}
	var result rpcReply
	body := io.LimitReader(resp.Body, 2<<20)
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 4096), 2<<20)
		var frame strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				frame.WriteString(strings.TrimPrefix(line, "data:"))
				frame.WriteByte('\n')
			}
			if line != "" || frame.Len() == 0 {
				continue
			}
			var reply rpcReply
			if json.Unmarshal([]byte(frame.String()), &reply) == nil && reply.ID == c.seq {
				result = reply
				break
			}
			frame.Reset()
		}
		if err := scanner.Err(); err != nil {
			return err
		}
	} else if err := json.NewDecoder(body).Decode(&result); err != nil {
		return err
	}
	if result.ID != c.seq {
		return fmt.Errorf("MCP response missing request ID %d", c.seq)
	}
	if result.Error != nil {
		return fmt.Errorf("MCP: %s", result.Error.Message)
	}
	return json.Unmarshal(result.Result, dest)
}

func (c *mcpClient) close() {
	if c.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "DELETE", c.endpoint, nil)
	if err != nil {
		return
	}
	req.Header.Set("Mcp-Session-Id", c.session)
	req.Header.Set("MCP-Protocol-Version", c.version)
	if resp, err := mcpHTTP.Do(req); err == nil {
		resp.Body.Close()
	}
}

func connectMCP(ctx context.Context, endpoint string) (*mcpClient, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, fmt.Errorf("use HTTPS or local HTTP without embedded credentials or query parameters")
	}
	client := &mcpClient{endpoint: endpoint, version: "2025-06-18"}
	var handshake struct {
		ProtocolVersion string
		Capabilities    struct{ Tools json.RawMessage }
	}
	err = client.rpc(ctx, "initialize", map[string]any{"protocolVersion": client.version, "clientInfo": map[string]string{"name": "Crypton", "version": "1.0"}, "capabilities": map[string]any{}}, &handshake)
	if err != nil {
		return nil, err
	}
	switch handshake.ProtocolVersion {
	case "2025-03-26", "2025-06-18", "2025-11-25":
		client.version = handshake.ProtocolVersion
	default:
		client.close()
		return nil, fmt.Errorf("unsupported MCP protocol %s", handshake.ProtocolVersion)
	}
	if len(handshake.Capabilities.Tools) == 0 {
		client.close()
		return nil, fmt.Errorf("server has no tools capability")
	}
	if err = client.rpc(ctx, "notifications/initialized", map[string]any{}, nil); err != nil {
		client.close()
		return nil, err
	}
	return client, nil
}

func listMCP(ctx context.Context, endpoint string) ([]mcpTool, error) {
	c, err := connectMCP(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	defer c.close()
	tools := []mcpTool{}
	params := map[string]string{}
	for page := 0; page < 10; page++ {
		var reply struct {
			Tools      []mcpTool
			NextCursor string
		}
		if err = c.rpc(ctx, "tools/list", params, &reply); err != nil {
			return nil, err
		}
		tools = append(tools, reply.Tools...)
		if reply.NextCursor == "" {
			return tools, nil
		}
		params["cursor"] = reply.NextCursor
	}
	return nil, fmt.Errorf("too many MCP tool pages")
}

func callMCP(ctx context.Context, endpoint, name string, args map[string]any) (string, error) {
	c, err := connectMCP(ctx, endpoint)
	if err != nil {
		return "", err
	}
	defer c.close()
	var result struct {
		IsError           bool
		Content           []struct{ Type, Text string }
		StructuredContent json.RawMessage
	}
	if args == nil {
		args = map[string]any{}
	}
	if err = c.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &result); err != nil {
		return "", err
	}
	var text []string
	for _, item := range result.Content {
		if item.Type == "text" {
			text = append(text, item.Text)
		}
	}
	if len(result.StructuredContent) > 0 {
		text = append(text, string(result.StructuredContent))
	}
	value := strings.Join(text, "\n")
	if len(value) > 12000 {
		value = headTailTrim(value, 4000, 7800)
	}
	if result.IsError {
		return "", fmt.Errorf("MCP tool failed: %s", value)
	}
	if value == "" {
		value = "MCP call completed with no text output"
	}
	return value, nil
}
