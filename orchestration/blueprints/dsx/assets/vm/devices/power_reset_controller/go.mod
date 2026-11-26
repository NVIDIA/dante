module github.com/nvidia/dante/src/vm/devices/power_reset_controller

go 1.26.0

require github.com/nvidia/dante/src/vm v0.0.0

// Checkout builds and tests use this repository; vm builds use its embedded SDK.
replace github.com/nvidia/dante/src/vm => ../..
