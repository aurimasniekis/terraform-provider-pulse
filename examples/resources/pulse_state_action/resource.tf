# Call an outbound webhook when the car starts driving.
resource "pulse_state" "car_driving" {
  name    = "car.driving"
  filters = ["evt.car.driving.started", "evt.car.driving.stopped"]
  set     = "subject == 'evt.car.driving.started'"
  clear   = "subject == 'evt.car.driving.stopped'"
}

resource "pulse_outbound_webhook" "phone" {
  name   = "phone"
  url    = "https://hooks.example.com/pulse"
  filter = "evt.phone.>"
}

resource "pulse_state_action" "driving_started" {
  state_id = pulse_state.car_driving.id
  name     = "driving-started"
  trigger  = "set"
  target   = "webhook"
  hook_id  = pulse_outbound_webhook.phone.id
}

# Raise an alert when a state has kept its value for an hour, at most once a day.
resource "pulse_state_action" "driving_long" {
  state_id         = pulse_state.car_driving.id
  name             = "driving-long"
  trigger          = "held"
  held_seconds     = 3600
  target           = "alert"
  severity         = "warning"
  include_value    = false
  cooldown_seconds = 86400
}
