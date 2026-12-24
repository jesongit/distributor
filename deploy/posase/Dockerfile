# Build with deploy/posase as the context. Only the public profile is embedded.
FROM posase/distributor:v0.1.0@sha256:099a02cd3181f8926aed8c2abc93a1c1cca8baf4abb13b1177c0df2cda433035 AS agent
FROM caddy:2-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
LABEL org.opencontainers.image.source="https://github.com/jesongit/distributor" \
      org.opencontainers.image.description="Posase Distributor node with optional automatic HTTPS"
COPY --from=agent /distributor /distributor
COPY agent.config.yaml /config/agent.yaml
COPY Caddyfile /etc/caddy/Caddyfile
COPY --chmod=0555 entrypoint.sh /entrypoint.sh
RUN chown 10001:10001 /data
ENV HOME=/data XDG_CONFIG_HOME=/data/.config XDG_DATA_HOME=/data/.tls DISTRIBUTOR_UPSTREAM=127.0.0.1:8080
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=5s --start-period=10s CMD ["/distributor","health"]
ENTRYPOINT ["/entrypoint.sh"]
CMD ["agent", "--config", "/config/agent.yaml"]
