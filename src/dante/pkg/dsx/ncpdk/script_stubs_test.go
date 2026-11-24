// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// stubHost stubs sudo, systemctl and kubectl. FAIL_STOPS makes every
// stop and delete fail, as a busy or broken host would.
type stubHost struct {
	dir, bin, state, units string
}

func newStubHost(t *testing.T) *stubHost {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	h := &stubHost{dir: t.TempDir()}
	h.bin, h.state, h.units = filepath.Join(h.dir, "bin"), filepath.Join(h.dir, "state"), filepath.Join(h.dir, "units")
	for _, d := range []string{h.bin, h.state, h.units} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stubs := map[string]string{
		"sudo": "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"systemctl": `#!/usr/bin/env bash
echo "systemctl $*" >> "$STUB_STATE/systemctl.log"
case $1 in
  disable) [ -z "${FAIL_STOPS:-}" ] || exit 1; rm -f "$STUB_STATE/active" ;;
  is-active) [ -e "$STUB_STATE/active" ] ;;
  daemon-reload) ;;
esac
`,
		"kubectl": `#!/usr/bin/env bash
args=(); skip=0; for a in "$@"; do if [ $skip = 1 ]; then skip=0; continue; fi
  case $a in --kubeconfig) skip=1 ;; --request-timeout=*) ;; *) args+=("$a") ;; esac; done
set -- "${args[@]}"
echo "kubectl $*" >> "$STUB_STATE/kubectl.log"
[ "$1" = -n ] && shift 2
case "$1 $2" in
  "version "*) [ -e "$STUB_STATE/cluster-up" ] ;;
  "delete secret") [ -z "${FAIL_STOPS:-}" ] || exit 1; rm -f "$STUB_STATE"/secret-* ;;
  "delete -f") [ -z "${FAIL_STOPS:-}" ] || exit 1; rm -f "$STUB_STATE/object-$(basename "$3")" ;;
  "get secret") ls "$STUB_STATE" | grep '^secret-' | sed 's#^#secret/#' || true ;;
  "get -f") [ -e "$STUB_STATE/object-$(basename "$3")" ] && echo customresourcedefinition/widgets.example.com || true ;;
esac
`,
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(h.bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return h
}
