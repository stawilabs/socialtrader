ARG TARGETOS
ARG TARGETARCH

# ---------- Builder ----------
FROM --platform=$BUILDPLATFORM golang:1.26.10 AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /app

# Inject version info from build args
ARG REPOSITORY
ARG VERSION=dev
ARG REVISION=none
ARG BUILDTIME

# Cache dependencies first. The generated Connect/protobuf modules are
# vendored under gen/go and reached through replace directives, so they are
# copied before the download.
COPY go.mod go.sum ./
COPY ./gen ./gen
RUN go mod download

# Copy the actual source
COPY ./pkg ./pkg
COPY ./apps/default ./apps/default

# Build static binary for target platform
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOWORK=off \
    go build -trimpath \
     -ldflags="-s -w \
         -X github.com/pitabwire/frame/v3/version.Repository=${REPOSITORY} \
         -X github.com/pitabwire/frame/v3/version.Version=${VERSION} \
         -X github.com/pitabwire/frame/v3/version.Commit=${REVISION} \
         -X github.com/pitabwire/frame/v3/version.Date=${BUILDTIME}" \
    -o /drone ./apps/default/cmd/main.go

# ---------- Final ----------
FROM cgr.dev/chainguard/static:latest@sha256:fc42af33e643f20d08baf03cddcc1c02ba57052dfb02edb0d79f3fc47bcea8d9
# Add Maintainer Info
LABEL maintainer="Bwire Peter <bwire517@gmail.com>"

# Use non-root user
USER 65532:65532

# Expose your app ports
EXPOSE 80

# Add OCI metadata labels
ARG REPOSITORY
ARG VERSION
ARG REVISION
ARG BUILDTIME
LABEL org.opencontainers.image.title="SocialTrader Service"
LABEL org.opencontainers.image.version=$VERSION
LABEL org.opencontainers.image.revision=$REVISION
LABEL org.opencontainers.image.created=$BUILDTIME
LABEL org.opencontainers.image.source=$REPOSITORY

WORKDIR /
# Copy binary from builder
COPY --from=builder /drone /drone
# Required for the setup Job: frame defaults MIGRATION_PATH to ./migrations/0001.
COPY --from=builder /app/apps/default/migrations /migrations

# Set entrypoint; `setup` as argv runs the one-shot setup plan.
ENTRYPOINT ["/drone"]
