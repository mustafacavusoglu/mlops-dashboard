# Multi-arch: docker buildx build --platform linux/amd64,linux/arm64 ...
# Both build stages run on the build host's own arch; Go cross-compiles the binary.
#
# Base images are pinned by the digest of their multi-arch index, read from the
# registries on 2026-12-10; the tag before the @ is only a label. To update one,
# read the new digest and change it here in a reviewed commit:
#   docker buildx imagetools inspect <image>:<tag>
# In the closed network, point the three FROM lines at the internal mirror and
# keep the same digests.

# node:22-alpine
FROM --platform=$BUILDPLATFORM node:22-alpine@sha256:2dcba0c1231f6aeb65339ab6c76a46f4c1e5f697de5a48243abdcbf50edbc498 AS frontend
WORKDIR /web
COPY web/package.json web/package-lock.json ./
# --ignore-scripts: no package install script runs during the build.
RUN npm ci --ignore-scripts
COPY web/ ./
# Precompress hashed assets so the server sends them gzipped with zero CPU cost.
RUN npm run build && find dist/assets -type f \( -name '*.js' -o -name '*.css' \) -exec sh -c 'gzip -9c "$1" > "$1.gz"' _ {} \;

# golang:1.26.12-alpine: must not be older than the toolchain line in go.mod.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:e48d0fb2a2d1aa6959b08cc4424ac6ec0f166af3812b6beec13b56dfc401c674 AS backend
ARG TARGETOS TARGETARCH
# The compiler in this image builds the binary; never fetch another one.
ENV GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/monitor ./cmd/dashboard

# gcr.io/distroless/static-debian12:nonroot
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=backend /out/monitor /monitor
COPY --from=frontend /web/dist /app/web
EXPOSE 8080
ENTRYPOINT ["/monitor"]
