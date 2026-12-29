FROM --platform=$BUILDPLATFORM oven/bun:1.4.4@sha256:1d22548f177f4ff38e0c15baa3c2c46c6c2060ba2d1bc573bb4720b407548f1d AS builder

WORKDIR /build/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY ./web ./
COPY ./pkg/billingexpr/holiday-cn.json /build/pkg/billingexpr/holiday-cn.json
COPY ./VERSION /build/VERSION
RUN DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=$(cat /build/VERSION) bun run build

FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS builder2
ENV GO111MODULE=on CGO_ENABLED=0 GOWORK=off

WORKDIR /build
RUN apk add --no-cache bash ca-certificates coreutils curl
COPY scripts/install-astrlink-guard.sh ./scripts/
RUN scripts/install-astrlink-guard.sh --download
COPY scripts/install-ppocr.sh ./scripts/
RUN scripts/install-ppocr.sh --download

ARG TARGETOS
ARG TARGETARCH
ENV GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64}
ENV GOEXPERIMENT=greenteagc

ADD go.mod go.sum ./
# pluginkit, relaykit and tokenkit are local submodules referenced via replace; their
# go.mod files must be present for go mod download to resolve the main module graph.
ADD relaykit/go.mod ./relaykit/go.mod
ADD tokenkit/go.mod ./tokenkit/go.mod
ADD pluginkit/go.mod ./pluginkit/go.mod
RUN go mod download

COPY . .
COPY --from=builder /build/web/dist ./web/dist
RUN go build -pgo="$(go list -m -f '{{.Dir}}' github.com/MoeForge/moejs)/default.pgo" -ldflags "-s -w -X 'new-router/common.Version=$(cat VERSION)'" -o new-router

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libasan8 wget \
    && rm -rf /var/lib/apt/lists/* \
    && update-ca-certificates

ENV ASTRLINK_GUARD_DIR=/opt/new-router/astrlink-guard
ENV PPOCR_DIR=/opt/new-router/pp-ocr
COPY --from=builder2 /build/data/astrlink-guard/ ${ASTRLINK_GUARD_DIR}/
COPY --from=builder2 /build/data/pp-ocr/ ${PPOCR_DIR}/
COPY --from=builder2 /build/new-router /
COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /licenses/
EXPOSE 3000
WORKDIR /data
ENTRYPOINT ["/new-router"]
