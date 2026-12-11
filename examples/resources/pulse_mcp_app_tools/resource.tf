# An MCP app registers itself over OAuth; look it up and limit what it may call.
data "pulse_mcp_app" "assistant" {
  name = "My assistant"
}

resource "pulse_mcp_app_tools" "assistant" {
  app_id = data.pulse_mcp_app.assistant.id
  tools  = ["whoami", "list_states", "read_state", "search_events"]
}
