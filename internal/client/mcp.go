package client

import (
	"context"
	"net/http"
	"slices"
)

// MCPTool is one MCP tool of the server's catalog.
type MCPTool struct {
	Name  string `json:"name"`
	Does  string `json:"does"`
	Needs string `json:"needs"`
}

// MCPApp is an app that registered over OAuth. Tools is its MCP tool allowlist; nil is every tool.
type MCPApp struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ClientURI    string   `json:"client_uri"`
	RedirectURIs []string `json:"redirect_uris"`
	Tools        []string `json:"tools"`
}

// MCPToken is an active HTTP token with its MCP tool allowlist (nil is every tool).
type MCPToken struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Tools []string `json:"tools"`
}

// MCPSettings is the MCP page of the admin API (Pulse 0.2.0 and later).
type MCPSettings struct {
	MCPEnabled          bool       `json:"mcp_enabled"`
	OAuthEnabled        bool       `json:"oauth_enabled"`
	RegistrationEnabled bool       `json:"registration_enabled"`
	MCPURL              string     `json:"mcp_url"`
	Tools               []MCPTool  `json:"tools"`
	Apps                []MCPApp   `json:"apps"`
	Tokens              []MCPToken `json:"tokens"`
}

// GetMCPSettings returns whether MCP and OAuth are on, the tool catalog, the registered apps and the active tokens.
func (c *Client) GetMCPSettings(ctx context.Context) (*MCPSettings, error) {
	return get[MCPSettings](ctx, c, "/mcp/apps", nil)
}

// GetMCPApp returns the app with the given client ID.
func (c *Client) GetMCPApp(ctx context.Context, id string) (*MCPApp, error) {
	s, err := c.GetMCPSettings(ctx)
	if err != nil {
		return nil, err
	}
	for i := range s.Apps {
		if s.Apps[i].ID == id {
			return &s.Apps[i], nil
		}
	}
	return nil, notFound("/mcp/apps", "MCP app "+id)
}

// GetMCPToken returns the active HTTP token with the given ID. A revoked or deleted token is not found.
func (c *Client) GetMCPToken(ctx context.Context, id string) (*MCPToken, error) {
	s, err := c.GetMCPSettings(ctx)
	if err != nil {
		return nil, err
	}
	for i := range s.Tokens {
		if s.Tokens[i].ID == id {
			return &s.Tokens[i], nil
		}
	}
	return nil, notFound("/mcp/apps", "active HTTP token "+id)
}

type mcpToolAccess struct {
	All   bool     `json:"all"`
	Tools []string `json:"tools,omitempty"`
}

func toolAccess(tools []string) mcpToolAccess {
	if len(tools) == 0 {
		return mcpToolAccess{All: true}
	}
	t := slices.Clone(tools)
	slices.Sort(t)
	return mcpToolAccess{Tools: t}
}

// SetMCPAppTools sets the MCP tools an app may use; no tools means every tool.
func (c *Client) SetMCPAppTools(ctx context.Context, id string, tools []string) error {
	_, err := c.do(ctx, &request{method: http.MethodPut, path: "/mcp/apps/" + esc(id) + "/tools", body: toolAccess(tools)})
	return err
}

// SetMCPTokenTools sets the MCP tools an HTTP token may use; no tools means every tool.
func (c *Client) SetMCPTokenTools(ctx context.Context, id string, tools []string) error {
	_, err := c.do(ctx, &request{method: http.MethodPut, path: "/mcp/tokens/" + esc(id) + "/tools", body: toolAccess(tools)})
	return err
}
