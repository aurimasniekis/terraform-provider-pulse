data "pulse_state" "car" {
  name = "car.driving"
}

output "car_read_path" {
  value = data.pulse_state.car.read_path
}

output "car_is_driving" {
  value = data.pulse_state.car.active
}
