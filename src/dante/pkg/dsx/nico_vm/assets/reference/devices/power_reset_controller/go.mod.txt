module github.com/nvidia-dev/vmctl/devices/power_reset_controller

go 1.26.0

require github.com/nvidia-dev/vmctl v0.0.0

// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.
// Switch to a tagged vmctl dependency after the first Core release.
// Device package builds through vm use its embedded SDK.
replace github.com/nvidia-dev/vmctl => ../../deps/vmctl
