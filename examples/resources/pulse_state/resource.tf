# Is the car moving? Fed by two events from a phone automation. The value copies chosen fields only: a public state
# never returns the event payload wholesale. A public state is an exposure decision: anyone can read it without a token.
resource "pulse_state" "car_driving" {
  name        = "car.driving"
  description = "Is the car moving?"
  filters     = ["evt.car.driving.started", "evt.car.driving.stopped"]
  set         = "subject == 'evt.car.driving.started'"
  clear       = "subject == 'evt.car.driving.stopped'"
  value       = "{'driving': true, 'trip': payload?.trip ?? ''}"
  initial     = jsonencode({ driving = false })
  ttl_seconds = 21600 # a lost "stopped" event cannot leave it set forever
  visibility  = "public"
}

# Count of door openings in the last ten minutes; it decays without new events.
resource "pulse_state" "door_opens_10m" {
  name    = "home.door.opens_10m"
  filters = ["evt.home.door.>"]
  value   = "window.opens.count"
  initial = jsonencode(0)

  window {
    name             = "opens"
    duration_seconds = 600
    where            = "payload?.state == 'open'"
  }
}

# A counter rebuilt from the last seven days of events when the state is created.
resource "pulse_state" "spaces_active" {
  name             = "spaces.active"
  filters          = ["evt.office.room.started", "evt.office.room.stopped"]
  value            = "max(0, (state.value ?? 0) + (tokens[3] == 'started' ? 1 : -1))"
  initial          = jsonencode(0)
  backfill         = "replay"
  backfill_seconds = 604800
}
