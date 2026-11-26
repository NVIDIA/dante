# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

[group("installer")]
install-go:
    curl -L https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz > /tmp/golang.tar.gz
    tar -xzf /tmp/golang.tar.gz -C ~/.local
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/go/bin"

[group("installer")]
install-gosec:
    curl -sfL https://raw.githubusercontent.com/securego/gosec/master/install.sh > /tmp/install-gosec.sh
    sh /tmp/install-gosec.sh -d -b ${HOME}/.local/bin  -- "v${GOSEC_VERSION}"

[group("installer")]
install-ngc:
    curl -L "https://api.ngc.nvidia.com/v2/resources/nvidia/ngc-apps/ngc_cli/versions/${NGC_CLI_VERSION}/files/ngccli_linux.zip" > /tmp/ngccli_linux.zip 
    unzip /tmp/ngccli_linux.zip -d ~/.local
    chmod u+x ~/.local/ngc-cli/ngc
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/ngc-cli"

[group("installer")]
install-kubectl:
    curl -L https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/amd64/kubectl > /tmp/kubectl
    install -m 0755 /tmp/kubectl ~/.local/bin/kubectl
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-helm:
    curl -fsSL -o /tmp/get_helm.sh https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3
    chmod 700 /tmp/get_helm.sh
    HELM_INSTALL_DIR=$HOME/.local/bin \
    /tmp/get_helm.sh -v ${HELM_VERSION} --no-sudo
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-certbot:
    python3 -m pip install --break-system-packages certbot certbot-dns-route53

[group("installer")]
install-nvm:
    curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/${NVM_VERSION}/install.sh | bash

[group("installer")]
install-protoc:
    curl -L https://github.com/protocolbuffers/protobuf/releases/download/v${PROTOC_VERSION}/protoc-${PROTOC_VERSION}-linux-x86_64.zip > /tmp/protoc.zip
    unzip /tmp/protoc.zip -d ~/.local
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-buf:
    curl -sSL https://github.com/bufbuild/buf/releases/download/v${BUF_VERSION}/buf-$(uname -s)-$(uname -m) > ~/.local/bin/buf 
    chmod +x ~/.local/bin/buf

[group("installer")]
install-protoc-gen-go:
    go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest


[group("installer")]
install-uv:
    #!/usr/bin/env bash
    set -eu
    if [ "-$(which uv)" != '-' ]; then
        exit 0
    fi
    curl -LsSf https://astral.sh/uv/install.sh | sh

[group("installer")]
install-staticcheck:
    go install honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}

[group("installer")]
install-regsync:
    curl -sSL https://github.com/regclient/regclient/releases/download/${REGSYNC_VERSION}/regsync-linux-amd64 -o /tmp/regsync
    chmod +x /tmp/regsync
    mv /tmp/regsync ~/.local/bin/regsync
    echo "✓ regsync installed to ~/.local/bin/regsync"
    echo "Add the following to your PATH:"
    echo "export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-mkdocs:
    python3 -m pip install --break-system-packages --user mkdocs mkdocs-material

[group("installer")]
install-websocat:
    curl -L https://github.com/vi/websocat/releases/download/v${WEBSOCAT_VERSION}/websocat.x86_64-unknown-linux-musl -o ~/.local/bin/websocat
    chmod +x ~/.local/bin/websocat
    echo "✓ websocat installed to ~/.local/bin/websocat"
    echo "Add to PATH: export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-tinygo:
    mkdir -p ~/.local
    curl -L https://github.com/tinygo-org/tinygo/releases/download/v${TINYGO_VERSION}/tinygo${TINYGO_VERSION}.linux-amd64.tar.gz -o /tmp/tinygo.tar.gz
    tar -xzf /tmp/tinygo.tar.gz -C ~/.local
    echo "✓ tinygo installed under ~/.local/tinygo"
    echo "Add to PATH: export PATH=\$PATH:\$HOME/.local/tinygo/bin"

[group("installer")]
install-envoy:
    mkdir -p ~/.local/bin
    curl -L https://github.com/envoyproxy/envoy/releases/download/v${ENVOY_VERSION}/envoy-${ENVOY_VERSION}-linux-x86_64 -o ~/.local/bin/envoy
    chmod +x ~/.local/bin/envoy
    echo "✓ envoy installed to ~/.local/bin/envoy"
    echo "Add to PATH: export PATH=\$PATH:\$HOME/.local/bin"

[group("installer")]
install-azure-cli:
    #!/usr/bin/env bash
    set -euo pipefail
    if command -v az >/dev/null 2>&1; then
        az version
        exit 0
    fi

    case "$(uname -s)" in
    Linux)
        if ! command -v apt-get >/dev/null 2>&1; then
            echo "Unsupported Linux distribution for install-azure-cli; expected apt-get."
            exit 1
        fi
        sudo apt-get update
        sudo apt-get install -y apt-transport-https ca-certificates curl gnupg lsb-release
        sudo mkdir -p /etc/apt/keyrings
        curl -sLS https://packages.microsoft.com/keys/microsoft.asc | gpg --dearmor | sudo tee /etc/apt/keyrings/microsoft.gpg > /dev/null
        sudo chmod go+r /etc/apt/keyrings/microsoft.gpg
        AZ_DIST=$(lsb_release -cs)
        printf "Types: deb\nURIs: https://packages.microsoft.com/repos/azure-cli/\nSuites: %s\nComponents: main\nArchitectures: %s\nSigned-by: /etc/apt/keyrings/microsoft.gpg\n" "$AZ_DIST" "$(dpkg --print-architecture)" | sudo tee /etc/apt/sources.list.d/azure-cli.sources > /dev/null
        sudo apt-get update
        sudo apt-get install -y azure-cli=${AZ_CLI_VERSION}-1~${AZ_DIST}
        ;;
    Darwin)
        if ! command -v brew >/dev/null 2>&1; then
            echo "Homebrew is required to install Azure CLI on macOS."
            exit 1
        fi
        brew install azure-cli
        ;;
    *)
        echo "Unsupported OS for install-azure-cli: $(uname -s)"
        exit 1
        ;;
    esac

    echo "✓ Azure CLI installed"
    az version

# Install teleport shell
[group("installer")]
install-tsh:
    #!/usr/bin/env bash
    set -euo pipefail

    mkdir -p "$HOME/.local/bin"

    case "$(uname -s)" in
    Linux)
        os="linux"
        ;;
    Darwin)
        os="darwin"
        ;;
    *)
        echo "Unsupported OS for install-tsh: $(uname -s)"
        exit 1
        ;;
    esac

    case "$(uname -m)" in
    x86_64|amd64)
        arch="amd64"
        ;;
    aarch64|arm64)
        arch="arm64"
        ;;
    *)
        echo "Unsupported architecture for install-tsh: $(uname -m)"
        exit 1
        ;;
    esac

    archive="teleport-v${TELEPORT_VERSION}-${os}-${arch}-bin.tar.gz"
    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT

    curl -fsSL "https://cdn.teleport.dev/${archive}" -o "$tmpdir/${archive}"
    tar -xzf "$tmpdir/${archive}" -C "$tmpdir"
    install -m 0755 "$tmpdir/teleport/tsh" "$HOME/.local/bin/tsh"

    echo "✓ tsh ${TELEPORT_VERSION} installed to ~/.local/bin/tsh"
    echo "Add to PATH: export PATH=\$PATH:\$HOME/.local/bin"
