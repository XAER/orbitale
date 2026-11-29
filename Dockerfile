# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS gobase
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist

# CI runs this target first; layers and caches are reused between runs.
FROM gobase AS test
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && go test ./...

FROM gobase AS build
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/orbitale ./cmd/orbitale \
 && go build -trimpath -ldflags "-s -w -X github.com/XAER/orbitale/internal/agent.Version=${VERSION}" -o /out/orbitale-agent ./cmd/orbitale-agent \
 && mkdir -p /out/data

# One image, two binaries: the server is the default entrypoint, the agent
# runs with --entrypoint /orbitale-agent.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/orbitale /orbitale
COPY --from=build /out/orbitale-agent /orbitale-agent
# distroless has no /data: create it owned by nonroot so a fresh named volume
# inherits that ownership instead of root's.
COPY --from=build --chown=65532:65532 /out/data /data
ENV ORBITALE_DATA_DIR=/data ORBITALE_CONFIG=/data/orbitale.yaml
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/orbitale"]
