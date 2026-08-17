package release

import "testing"

func TestApplyBuildImageDefaults(t *testing.T) {
	values := ApplyBuildImageDefaults(map[string]any{"global.image.tag": "explicit"}, "nvcr.io/example/nico", "sha")
	if got := values["global.image.repository"]; got != "nvcr.io/example/nico" {
		t.Fatalf("repository = %v", got)
	}
	if got := values["global.image.tag"]; got != "explicit" {
		t.Fatalf("tag = %v", got)
	}
}
