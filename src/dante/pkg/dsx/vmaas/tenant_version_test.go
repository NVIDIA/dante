package vmaas

import "testing"

func TestKubernetesVersionFromKamajiImage(t *testing.T) {
	cases := map[string]string{
		"ghcr.io/nvidia/kamaji:v1.34.0-25.9.3\n": "v1.34.0",
		"clastix/kamaji:v1.36.0":                 "v1.36.0",
		"":                                       "",
		"ghcr.io/nvidia/kamaji:latest":           "",
	}
	for image, want := range cases {
		if got := kubernetesVersionFromKamajiImage(image); got != want {
			t.Errorf("%q: got %q want %q", image, got, want)
		}
	}
}

func TestSemverLess(t *testing.T) {
	if !semverLess("v1.34.0", "v1.36.0") || semverLess("v1.36.0", "v1.36.0") || semverLess("v1.36.1", "v1.36.0") {
		t.Fatal("ordering wrong")
	}
	if semverLess("", "v1.36.0") || semverLess("v1.36.0", "latest") {
		t.Fatal("unparsable versions must not compare as less")
	}
}
