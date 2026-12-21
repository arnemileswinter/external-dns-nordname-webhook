# Image built by GoReleaser from the release binary; see .goreleaser.yaml.
# distroless/static has no shell and runs as nonroot (65532).
FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETPLATFORM
COPY --chmod=0555 ${TARGETPLATFORM}/external-dns-nordname-webhook /usr/local/bin/external-dns-nordname-webhook
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/external-dns-nordname-webhook"]
