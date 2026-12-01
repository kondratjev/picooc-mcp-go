package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type emptyInput struct{}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
}

func writeNonIdempotent() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: false}
}

func bind[In, Out any](s *api.Server, fn func(*api.Server, context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		return fn(s, ctx, req, in)
	}
}

func RegisterAll(s *api.Server) {
	registerAuth(s)
	registerMeasurements(s)
	registerGirth(s)
	registerAnalytics(s)
	registerPressure(s)
	registerRaw(s)
	registerExport(s)
}
func parseWindow(sinceRaw, untilRaw string) (time.Time, time.Time, error) {
	var since, until time.Time
	if strings.TrimSpace(sinceRaw) != "" {
		value, ok := picooc.ParseTime(sinceRaw)
		if !ok {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid since")
		}
		since = value
	}
	if strings.TrimSpace(untilRaw) != "" {
		value, ok := parseEndTime(untilRaw, false)
		if !ok {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid until")
		}
		until = value
	}
	return since, until, nil
}

func parseCompareTime(raw string) (time.Time, bool) {
	return parseEndTime(raw, true)
}

func parseEndTime(raw string, forceDateEnd bool) (time.Time, bool) {
	value, ok := picooc.ParseTime(raw)
	if !ok {
		return time.Time{}, false
	}
	trimmed := strings.TrimSpace(raw)
	if forceDateEnd || len(trimmed) == len("2006-01-02") {
		if _, err := time.Parse("2006-01-02", trimmed); err == nil {
			value = value.Add(24*time.Hour - time.Nanosecond)
		}
	}
	return value, true
}

func snapshotError(err error) (*mcp.CallToolResult, any, error) {
	message := err.Error()
	code := "sync_failed"
	if strings.Contains(message, "not configured") {
		code = "profile_missing"
	}
	return api.ErrorResult(code, message, "Call check_auth_status, then setup_credentials if needed. If login repeatedly fails, wait before retrying to avoid a lock.")
}
