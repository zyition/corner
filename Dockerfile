# Build stage: the whole program is pure Go (modernc.org/sqlite has no cgo),
# so a static binary is produced and the builder is thrown away.
FROM golang:1.27-alpine AS build

WORKDIR /src

# Dependencies first, so a source change does not invalidate the module layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=0 → static binary (sqlite is pure Go). No test files, no VCS
# stamp needed. Build cache reuse across local builds.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath \
      -ldflags="-s -w" \
      -o /out/corner ./cmd/corner

# A marker file so the final stage can COPY-chown the /data directory itself
# (COPY cannot chown a directory it does not copy anything into).
RUN mkdir /out/.data-keep && touch /out/.data-keep/.keep

# Run stage: distroless static, non-root. No shell, no package manager — that
# is the point: there is nothing to break into or patch inside the container.
# Health checks therefore run from outside (curl /healthz), see DEPLOY.md.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/corner /corner

# Pre-create /data owned by the runtime user. Without this, a fresh named
# volume is created root-owned and the nonroot process cannot create its
# SQLite file there (store.Open fails with "unable to open database file").
# The layer is empty at build time, so this costs nothing in the image.
COPY --from=build --chown=nonroot:nonroot /out/.data-keep/. /data/

USER nonroot:nonroot
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/corner"]
