# syntax=docker/dockerfile:1

# Base images are pinned by digest for reproducible, tamper-evident builds; keep the tag for
# readability and bump tag + digest together (e.g. via Dependabot/Renovate). The Go version
# must match go-version in .github/workflows/release.yaml and ci.yaml.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/tdx-mcp ./cmd/tdx-mcp

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

LABEL org.opencontainers.image.title="go-tdx-mcp" \
      org.opencontainers.image.description="Taiwan TDX transport data MCP server" \
      org.opencontainers.image.source="https://github.com/minchao/go-tdx-mcp"

COPY --from=builder /out/tdx-mcp /usr/local/bin/tdx-mcp

# Numeric UID/GID so Kubernetes runAsNonRoot can verify the user without /etc/passwd lookups.
USER 65532:65532

# The default transport is stdio (for `docker run -i` and MCP registries). For Kubernetes or other
# long-running deployments set TDX_MCP_TRANSPORT=http (or --transport=http); in stdio mode the
# process exits as soon as stdin closes.
ENV TDX_MCP_ADDR=0.0.0.0:8080

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/tdx-mcp"]
