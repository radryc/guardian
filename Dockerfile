FROM golang:1.26.12 AS build
ARG TARGETARCH=amd64

ARG BUILD_VERSION=dev
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown

WORKDIR /src/guardian

# Guardian's go.mod replaces github.com/radryc/monofs with ../monofs, and
# monofs/go.mod replaces github.com/radryc/kvs with ../kvs, so builds
# must provide both sibling repos as named build contexts.
COPY go.mod go.sum ./
COPY --from=monofs go.mod /src/monofs/go.mod
COPY --from=monofs go.sum /src/monofs/go.sum
COPY --from=kvs go.mod /src/kvs/go.mod
COPY --from=kvs go.sum /src/kvs/go.sum
RUN go mod download

# v1.0.1 fixes otelc pinning the pre-rename module path (see monofs/Dockerfile).
ARG OTELC_VERSION=v1.2.0
RUN GOBIN=/usr/local/bin go install go.opentelemetry.io/otelc/tool/cmd/otelc@${OTELC_VERSION}

COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY flags ./flags
COPY --from=monofs . /src/monofs
COPY --from=kvs . /src/kvs

# Keep -trimpath in GOFLAGS so otelc's nested instrumented builds use the
# same flag set as the top-level build; passing -trimpath only on the command
# line triggers a linker "fingerprint mismatch" for otelc/pkg/runtime.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath otelc go build \
	-ldflags "-s -w -X github.com/radryc/guardian/internal/buildinfo.Version=${BUILD_VERSION} -X github.com/radryc/guardian/internal/buildinfo.Commit=${BUILD_COMMIT} -X github.com/radryc/guardian/internal/buildinfo.BuildTime=${BUILD_TIME}" \
	-o /out/guardiand ./cmd/guardiand

RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath go build \
	-ldflags "-s -w -X github.com/radryc/guardian/internal/buildinfo.Version=${BUILD_VERSION} -X github.com/radryc/guardian/internal/buildinfo.Commit=${BUILD_COMMIT} -X github.com/radryc/guardian/internal/buildinfo.BuildTime=${BUILD_TIME}" \
	-o /out/audit-anchor ./cmd/audit-anchor

# CLI/worker binaries used by the P0 chaos and runbook sequences. They are
# plain Go builds (no otelc instrumentation): the workers are short-lived
# CronJob/Deployment commands that talk to the Guardian API.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath go build \
	-ldflags "-s -w -X github.com/radryc/guardian/internal/buildinfo.Version=${BUILD_VERSION} -X github.com/radryc/guardian/internal/buildinfo.Commit=${BUILD_COMMIT} -X github.com/radryc/guardian/internal/buildinfo.BuildTime=${BUILD_TIME}" \
	-o /out/guardianctl ./cmd/guardianctl
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath go build \
	-ldflags "-s -w -X github.com/radryc/guardian/internal/buildinfo.Version=${BUILD_VERSION} -X github.com/radryc/guardian/internal/buildinfo.Commit=${BUILD_COMMIT} -X github.com/radryc/guardian/internal/buildinfo.BuildTime=${BUILD_TIME}" \
	-o /out/guardian-chaos ./cmd/guardian-chaos
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath go build \
	-ldflags "-s -w -X github.com/radryc/guardian/internal/buildinfo.Version=${BUILD_VERSION} -X github.com/radryc/guardian/internal/buildinfo.Commit=${BUILD_COMMIT} -X github.com/radryc/guardian/internal/buildinfo.BuildTime=${BUILD_TIME}" \
	-o /out/guardian-runbook ./cmd/guardian-runbook
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOFLAGS=-trimpath go build \
	-ldflags "-s -w" -o /out/strata-flags ./cmd/strata-flags

FROM alpine:3.21 AS guardiand

ARG BUILD_VERSION=dev
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown

RUN apk add --no-cache ca-certificates
RUN addgroup -S guardian && adduser -S -G guardian guardian
# nethttp: guardiand instruments its own HTTP server with otelhttp.
# grpc:    guardiand instruments its MonoFS gRPC clients manually
#          (internal/store/monofs). otelc's gRPC client spans leak long-lived
#          streaming spans into goroutine-local storage, which makes every later
#          span inherit the stream's trace and produces one enormous
#          process-lifetime trace. Keep otelc for log<->trace correlation and
#          runtime metrics, but not for gRPC.
ENV OTEL_GO_DISABLED_INSTRUMENTATIONS=nethttp,grpc

LABEL org.opencontainers.image.version=${BUILD_VERSION}
LABEL org.opencontainers.image.revision=${BUILD_COMMIT}
LABEL org.opencontainers.image.created=${BUILD_TIME}

COPY --from=build /out/guardiand /usr/local/bin/guardiand
COPY --from=build /out/audit-anchor /usr/local/bin/audit-anchor
COPY --from=build /out/strata-flags /usr/local/bin/strata-flags
COPY docker/entrypoint.sh /usr/local/bin/guardian-entrypoint

RUN chmod +x /usr/local/bin/guardian-entrypoint
USER guardian

ENTRYPOINT ["/usr/local/bin/guardian-entrypoint"]

# Chaos worker image (P0-08). The worker drives Chaos Mesh through kubectl, so
# the image carries a pinned kubectl alongside guardian-chaos.
FROM alpine:3.21 AS chaos

ARG TARGETARCH=amd64
ARG KUBECTL_VERSION=v1.31.4

RUN apk add --no-cache ca-certificates curl \
 && curl -fsSL -o /usr/local/bin/kubectl \
      "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl" \
 && chmod +x /usr/local/bin/kubectl \
 && addgroup -S guardian && adduser -S -G guardian guardian

COPY --from=build /out/guardian-chaos /usr/local/bin/guardian-chaos

USER guardian
ENTRYPOINT ["guardian-chaos"]

# Runbook worker image (P0-06). Includes guardianctl (guardian actions) and
# kubectl (script sandbox).
FROM alpine:3.21 AS runbook

ARG TARGETARCH=amd64
ARG KUBECTL_VERSION=v1.31.4

RUN apk add --no-cache ca-certificates curl \
 && curl -fsSL -o /usr/local/bin/kubectl \
      "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl" \
 && chmod +x /usr/local/bin/kubectl \
 && addgroup -S guardian && adduser -S -G guardian guardian

COPY --from=build /out/guardian-runbook /usr/local/bin/guardian-runbook
COPY --from=build /out/guardianctl /usr/local/bin/guardianctl

USER guardian
ENTRYPOINT ["guardian-runbook"]

# Feature flag service (P1-11). Definitions live under /data/.flags in the
# local/MonoFS-compatible YAML layout with a hash-chained audit log.
FROM alpine:3.21 AS flags

RUN apk add --no-cache ca-certificates && \
    addgroup -S flags && adduser -S -G flags flags && \
    mkdir -p /data && chown flags:flags /data

COPY --from=build /out/strata-flags /usr/local/bin/strata-flags

USER flags
VOLUME ["/data"]
ENV STRATA_FLAGS_LISTEN=:8089
ENV STRATA_FLAGS_STORE_DIR=/data
EXPOSE 8089
ENTRYPOINT ["/usr/local/bin/strata-flags"]
