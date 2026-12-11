# Every MCP tool name an allowlist may use.
data "pulse_mcp_tools" "all" {}

output "mcp_tools" {
  value = data.pulse_mcp_tools.all.names
}
