package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setupInput struct {
	Email    string `json:"email" jsonschema:"Picooc account email"`
	Password string `json:"password" jsonschema:"Picooc account password"`
	Region   string `json:"region,omitempty" jsonschema:"Region: intl, ru or cn"`
	Profile  string `json:"profile,omitempty" jsonschema:"Profile name; defaults to X-MCP-User or default"`
}

func registerAuth(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "check_auth_status",
		Description: "Read-only. Reports local Picooc credentials, active role, cache age and configuration path without network access.",
		Annotations: readOnly(),
	}, bind(s, handleAuthStatus))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "setup_credentials",
		Description: "Validate Picooc email/password, discover family roles and save credentials to ~/.picooc-mcp/config.json.",
		Annotations: writeNonIdempotent(),
	}, bind(s, handleSetup))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "list_users",
		Description: "Read-only. List family roles/profiles with the active role marked.",
		Annotations: readOnly(),
	}, bind(s, handleListUsers))
}

func handleAuthStatus(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	return api.ToolResult(s.AuthStatus(ctx), false)
}

func handleSetup(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in setupInput) (*mcp.CallToolResult, any, error) {
	profile := strings.TrimSpace(in.Profile)
	if profile == "" {
		profile = api.UserID(ctx)
	}
	if profile == "" {
		profile = "default"
	}
	saved, err := s.Setup(ctx, api.SetupInput{Email: in.Email, Password: in.Password, Region: in.Region, Profile: profile})
	if err != nil {
		return api.ErrorResult("setup_failed", err.Error(), "Check the Picooc email/password and region, then retry once. Repeated failures can lock the account.")
	}
	return api.ToolResult(map[string]any{"profile": profile, "user_id": saved.UserID, "role_id": saved.RoleID, "roles": saved.Roles, "config_path": s.ConfigPath()}, false)
}

func handleListUsers(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	active := activeRole(snapshot)
	users := make([]map[string]any, 0, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		users = append(users, map[string]any{"suid": role.ID, "name": role.Name, "active": role.ID == active})
	}
	return api.ToolResult(map[string]any{"user_id": snapshot.UserID, "active_suid": active, "users": users, "count": len(users)}, false)
}

func activeRole(snapshot *picooc.Snapshot) string {
	for _, role := range snapshot.Roles {
		if role.Main {
			return role.ID
		}
	}
	if len(snapshot.Roles) > 0 {
		return snapshot.Roles[0].ID
	}
	return ""
}

func resolveRole(snapshot *picooc.Snapshot, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return activeRole(snapshot), nil
	}
	for _, role := range snapshot.Roles {
		if role.ID == requested || role.Name == requested {
			return role.ID, nil
		}
	}
	return "", fmt.Errorf("unknown role %q", requested)
}
