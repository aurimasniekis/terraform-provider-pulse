# A CI job publishes deployment events over HTTPS, only from the runner's network.
resource "pulse_http_token" "ci" {
  name        = "ci-deploys"
  description = "GitHub Actions deploy notifications"
  grants = [
    { action = "publish", subject = "evt.ci.deploy.>" },
  ]
  cidrs           = ["198.51.100.0/24"]
  expires_in_days = 90
}

# A device token that never expires (Pulse 0.1.8+): only narrow grants qualify, here one publish subject and one
# state read grant (the state action needs Pulse 0.1.9+).
resource "pulse_http_token" "sensor" {
  name          = "garage-sensor"
  never_expires = true
  grants = [
    { action = "publish", subject = "evt.home.garage.reading" },
    { action = "state", subject = "home.garage" },
  ]
}

output "ci_token" {
  value     = pulse_http_token.ci.secret
  sensitive = true
}
