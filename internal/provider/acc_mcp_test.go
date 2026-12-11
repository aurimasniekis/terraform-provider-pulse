package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// registerMCPApp registers an MCP app the way a real one does (OAuth dynamic client registration on the public
// listener) and returns its client ID. Apps cannot be created through the admin API.
func registerMCPApp(t *testing.T, name string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"client_name": name, "redirect_uris": []string{"http://localhost:9/callback"},
		"grant_types": []string{"authorization_code"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none"})
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, acc.PublicURL+"/oauth/register", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusCreated || out.ClientID == "" {
		t.Fatalf("register MCP app: status %d, %v", resp.StatusCode, err)
	}
	return out.ClientID
}
