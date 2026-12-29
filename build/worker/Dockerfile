FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0

# Apt still verifies the signature and package hashes on the frozen archive.
RUN printf '%s\n' 'deb [check-valid-until=no] https://snapshot.debian.org/archive/debian/20261220T000000Z/ bookworm main' > /etc/apt/sources.list \
 && rm /etc/apt/sources.list.d/debian.sources \
 && apt-get -o Acquire::Retries=3 update --error-on=any \
 && apt-get -o Acquire::Retries=3 install --no-install-recommends -y \
    gcc pkg-config libwayland-dev libx11-xcb-dev libxkbcommon-x11-dev \
    libgles2-mesa-dev libegl1-mesa-dev libffi-dev libvulkan-dev libxcursor-dev libxfixes-dev \
 && pkg-config --exists wayland-client wayland-egl xkbcommon xkbcommon-x11 egl glesv2 xcursor xfixes vulkan \
 && rm -rf /var/lib/apt/lists/*

# Use only the reviewed module manifests. No checkout or host cache enters this build.
WORKDIR /deps
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN sha256sum go.mod go.sum > /tmp/manifests \
 && GOPROXY=https://proxy.golang.org go mod download \
 && go mod verify && sha256sum -c /tmp/manifests

# Prime compilation of dependencies only. Every worker runs the full suite afresh.
ENV GOPROXY=off
RUN --network=none go build -p=2 testing gioui.org/app gioui.org/widget/material gioui.org/font/gofont \
    github.com/modelcontextprotocol/go-sdk/mcp modernc.org/sqlite github.com/yuin/goldmark gopkg.in/yaml.v3 \
    github.com/tree-sitter/go-tree-sitter github.com/tree-sitter/tree-sitter-c/bindings/go \
    github.com/tree-sitter/tree-sitter-elixir/bindings/go github.com/tree-sitter/tree-sitter-go/bindings/go \
    github.com/tree-sitter/tree-sitter-javascript/bindings/go github.com/tree-sitter/tree-sitter-python/bindings/go \
    github.com/tree-sitter/tree-sitter-rust/bindings/go github.com/tree-sitter/tree-sitter-typescript/bindings/go
