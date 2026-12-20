# Changelog

All notable changes to this provider are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

## [0.1.4] - 2026-12-20

Republishes 0.1.3 with no code changes. Version 0.1.3 did not reach the Terraform Registry, so its changes, listed under
[0.1.3] below, are published again as 0.1.4.

## [0.1.3] - 2026-12-11

Needs pulsed 0.2.0 or later for the new resources and data sources below.

### Added
- `pulse_state_action` resource: a webhook or alert action of a state, fired when the state is set, cleared or changes, or
  has held its value for `held_seconds`, with an optional `condition`, `cooldown_seconds` and `include_value`. Import with
  `<state id>/<action id>`.
- `pulse_mcp_app_tools` and `pulse_mcp_token_tools` resources: the allowlist of MCP tools of an app that registered over
  OAuth, or of an HTTP token used as an MCP bearer token. They only set the allowlist of something that exists, and destroying
  one leaves the allowlist as it is.
- `pulse_mcp_app` data source (an MCP app by client ID or name) and `pulse_mcp_tools` data source (every MCP tool name).
- Acceptance tests run against Pulse 0.2.0 with the public listener, MCP and OAuth app registration on.

### Changed
- The module now requires Go 1.27.5, which Pulse 0.2.0 needs to build for the acceptance tests.

### Fixed
- Release workflow: draft releases had an empty body. `changelog.disable: true` in `.goreleaser.yml` made GoReleaser skip
  the step that loads `--release-notes`; the setting is gone, and the CHANGELOG section is now the release body.

## [0.1.2] - 2026-12-01

Needs pulsed 0.1.9 or later for the `pulse_state` resource and data source, the `state` HTTP token grant and
`pulse_client` grants above 64: older pulsed refuses them.

### Added
- `pulse_state` resource and data source: states, named values that Pulse keeps up to date from matching events and
  serves over HTTP, with `window` blocks (sliding aggregates), `backfill` and `backfill_seconds`, `visibility`
  (a public state is readable without a token), `public_times`, `change_events` and `ttl_seconds`. `initial` is
  compared as JSON. Import by ID or name. Needs pulsed 0.1.9 or later (the admin API for states).
- `pulse_http_token` accepts the `state` grant (a state name or a wildcard pattern, read over the HTTP API) and
  `never_expires`, a token without expiry that may hold only narrow `publish` and `state` grants. Its `expires_at` is
  null and it takes no `expires_in_days`. `never_expires` needs Pulse 0.1.8 or later; the `state` grant needs
  Pulse 0.1.9 or later.
- Grants on `state` and `_sys` subjects are checked at plan time with Pulse's own rules: `pulse_client` and
  `pulse_http_token` accept `subscribe` on `_sys.alert.>` (alerts) and `_sys.state.>` (state change notifications), and refuse `publish`, `request`
  and `reply` under `_sys.alert.>`, `_sys.state.>` and `evt.pulse.state.>`. A never-expiring token's `state` grant may not
  start with `pulse`.

### Security
- Go 1.27.4 (from 1.27.3) fixes GO-2026-6859 (CVE-2026-97054) in `net/http`.
- `golang.org/x/net` v0.62.0 (from v0.52.0) fixes GO-2026-6617 (CVE-2026-97032), GO-2026-6612 (CVE-2026-78663),
  GO-2026-6611 (CVE-2026-78669), GO-2026-6603 (CVE-2026-78659), GO-2026-5026 (CVE-2026-39821) and CVE-2026-78661
  (GO-2026-6860).
- `golang.org/x/text` v0.43.0 (from v0.36.0) fixes GO-2026-5970 (CVE-2026-56852).
- `google.golang.org/grpc` v1.83.2 (from v1.79.3) fixes GO-2026-6443 (CVE-2026-84445), GO-2026-6348 (CVE-2026-84304)
  and GO-2026-6061 (GHSA-hrxh-6v49-42gf).

### Changed
- `pulse_client` accepts up to 256 grants (from 64). This needs pulsed 0.1.9 or later: older pulsed refuses more than 64
  grants with 422. All clients share one account-wide limit of roughly 1,400 durable grants in total.
- The module now requires Go 1.27.4 (`go` directive in `go.mod`), which CI and release builds use.

## [0.1.1] - 2026-10-26

### Changed
- Docs and the 401 error now explain that Pulse 0.1.3 and later can accept a personal access token on the public
  dashboard host, from the networks the token was created with, when the server sets `PULSE_ADMIN_PUBLIC_TOKENS=true`.
  Point `admin_url` at `https://<dashboard host>` to run Terraform from CI without an SSH tunnel. The `groups_claim`
  description notes that it accepts a dotted path such as `porch.groups` (Pulse 0.1.1 and later).

## [0.1.0] - 2026-10-25

First release, for [Pulse 0.1.0](https://github.com/aurimasniekis/go-pulse/releases/tag/v0.1.0).

- Resources: `pulse_client` (grants, `.creds`, rotation), `pulse_http_token`, `pulse_consumer`, `pulse_stream`,
  `pulse_kv_bucket`, `pulse_kv_entry`, `pulse_object_bucket`, `pulse_inbound_webhook`, `pulse_outbound_webhook`,
  `pulse_alert_rule`, `pulse_builtin_alert_rule`, `pulse_allowlist_entry`, `pulse_ban`, `pulse_user`,
  `pulse_user_identity`, `pulse_sso_provider`, `pulse_sso_mapping` and `pulse_auth_settings`.
- Data sources: `pulse_system_info`, `pulse_stream`, `pulse_client` and `pulse_user`.
- Every resource supports import. Credentials, tokens and generated webhook secrets are returned once and kept in
  state as sensitive values; destroying a client or HTTP token revokes it and removes its record.
- Authenticates with a Pulse personal access token with the `administrator` role on the loopback admin listener.

[Unreleased]: https://github.com/aurimasniekis/terraform-provider-pulse/compare/v0.1.4...HEAD
[0.1.4]: https://github.com/aurimasniekis/terraform-provider-pulse/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/aurimasniekis/terraform-provider-pulse/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/aurimasniekis/terraform-provider-pulse/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/aurimasniekis/terraform-provider-pulse/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/aurimasniekis/terraform-provider-pulse/releases/tag/v0.1.0
