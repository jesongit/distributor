FROM --platform=$BUILDPLATFORM golang:1.26.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY schemas ./schemas
COPY internal ./internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
 CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w -X main.version=$VERSION" -o /distributor ./cmd/distributor && mkdir /persist && touch /persist/.volume

FROM caddy:2-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0 AS repository
COPY --from=build /distributor /distributor
RUN chown 10001:10001 /data
ENV HOME=/data XDG_CONFIG_HOME=/data/.config XDG_DATA_HOME=/data/.tls DIST_CONFIG=/config/agent.yaml
LABEL org.opencontainers.image.source="https://github.com/jesongit/distributor" \
      org.opencontainers.image.description="Distributor repository agent with optional automatic HTTPS"
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=5s --start-period=10s CMD ["/distributor","health"]
ENTRYPOINT ["/distributor"]
CMD ["agent"]

FROM scratch AS standalone
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /distributor /distributor
COPY --from=build --chown=10001:10001 /persist /data
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=5s --start-period=10s CMD ["/distributor","health"]
ENTRYPOINT ["/distributor"]
CMD ["agent","--config","/config/agent.yaml"]
