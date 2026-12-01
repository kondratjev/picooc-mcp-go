package tools

import (
	"context"
	"strings"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerRaw(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_raw_collection",
		Description: "Read-only. Redacted raw roles, body or blood_pressure sync rows.",
		Annotations: readOnly(),
	}, bind(s, handleRaw))
}

type rawInput struct {
	Collection string `json:"collection" jsonschema:"Collection: roles, body or blood_pressure"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 50, max 1000"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleRaw(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in rawInput) (*mcp.CallToolResult, any, error) {
	collection := strings.ToLower(strings.TrimSpace(in.Collection))
	if collection != "roles" && collection != "body" && collection != "blood_pressure" {
		return api.ErrorResult("invalid_collection", "unknown collection "+in.Collection, "Use roles, body or blood_pressure.")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 1000 {
		limit = 1000
	}
	if in.Offset < 0 {
		in.Offset = 0
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	value := snapshot.Raw[collection]
	if collection == "roles" {
		value = snapshot.Roles
	}
	rows, ok := value.([]any)
	if !ok {
		if list, good := value.([]picooc.Role); good {
			rows = make([]any, len(list))
			for i := range list {
				rows[i] = list[i]
			}
			ok = true
		}
		if list, good := value.([]map[string]any); good {
			rows = make([]any, len(list))
			for i := range list {
				rows[i] = list[i]
			}
			ok = true
		}
	}
	if !ok {
		return api.ToolResult(map[string]any{"collection": collection, "data": value}, false)
	}
	total := len(rows)
	if in.Offset > len(rows) {
		rows = nil
	} else {
		rows = rows[in.Offset:]
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return api.ToolResult(map[string]any{"collection": collection, "rows": rows, "count": len(rows), "total": total}, false)
}
