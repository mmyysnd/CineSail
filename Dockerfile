FROM --platform=$BUILDPLATFORM node:26-trixie-slim AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
ARG TARGETARCH
ARG JELLYFIN_FFMPEG_VERSION=8.1.3-2
RUN set -eu; case "$TARGETARCH" in \
      amd64) digest=82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b ;; \
      arm64) digest=21e7f67d3fe70b4c757f8c5064f1317e2580a08b3b84460b7a79af0a99c1095f ;; \
      *) exit 1 ;; esac; \
    package="jellyfin-ffmpeg8_${JELLYFIN_FFMPEG_VERSION}-trixie_${TARGETARCH}.deb"; \
    curl -fsSL --retry 4 -o /tmp/jellyfin.deb "https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v${JELLYFIN_FFMPEG_VERSION}/$package"; \
    echo "$digest  /tmp/jellyfin.deb" | sha256sum -c -
COPY cmd/ cmd/
COPY internal/ internal/
COPY scripts/collect-notices.sh scripts/
COPY tools/genpinyin/pinyin-data-LICENSE tools/genpinyin/
COPY LICENSE ./
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
ARG TARGETOS
ARG VERSION=0.0.0-dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    bash scripts/collect-notices.sh "$TARGETOS" "$TARGETARCH" && \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath \
      -ldflags "-s -w -X github.com/mmyysnd/CineSail/internal/app.Version=$VERSION" -o /out/cinesail ./cmd/cinesail

FROM debian:trixie-slim
RUN --mount=type=bind,from=build,source=/tmp/jellyfin.deb,target=/tmp/jellyfin.deb \
    apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates tzdata /tmp/jellyfin.deb \
    && rm -rf /var/lib/apt/lists/* && install -d -m 0755 /usr/share/doc/cinesail
COPY --from=build /out/cinesail /usr/local/bin/cinesail
COPY --chmod=0644 LICENSE /usr/share/doc/cinesail/copyright
COPY --from=build /src/internal/webui/dist/licenses/ /usr/share/doc/cinesail/licenses/
ARG VERSION=0.0.0-dev
LABEL org.opencontainers.image.source="https://github.com/mmyysnd/CineSail" \
      org.opencontainers.image.title="CineSail" \
      org.opencontainers.image.description="Lightweight self-hosted video streaming site" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.licenses="MIT"
ENV CINESAIL_DATA=/data CINESAIL_PORT=7245 NVIDIA_DRIVER_CAPABILITIES=compute,video,utility
EXPOSE 7245
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["cinesail", "health"]
ENTRYPOINT ["cinesail"]
CMD ["serve"]
