# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/orbitale ./cmd/orbitale \
 && go build -trimpath -ldflags "-s -w -X github.com/XAER/orbitale/internal/agent.Version=${VERSION}" -o /out/orbitale-agent ./cmd/orbitale-agent

# One image, two binaries: the server is the default entrypoint, the agent
# runs with --entrypoint /orbitale-agent.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go /out/orbitale /orbitale
COPY --from=go /out/orbitale-agent /orbitale-agent
ENV ORBITALE_DATA_DIR=/data ORBITALE_CONFIG=/data/orbitale.yaml
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/orbitale"]
