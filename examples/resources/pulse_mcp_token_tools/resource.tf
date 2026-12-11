# An HTTP token that is also used as an MCP bearer token may only read events.
resource "pulse_http_token" "reader" {
  name   = "mcp-reader"
  grants = [{ action = "subscribe", subject = "evt.home.>" }]
}

resource "pulse_mcp_token_tools" "reader" {
  token_id = pulse_http_token.reader.id
  tools    = ["read_events", "search_events"]
}
