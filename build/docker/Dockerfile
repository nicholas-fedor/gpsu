# Build arguments provided by Docker Buildx and GoReleaser dockers_v2
ARG BUILDPLATFORM
ARG TARGETPLATFORM

# Pinned base image used only to extract CA certificates and timezone data
ARG BASE_IMAGE=alpine:3.25.0@sha256:c0842bd71f735671dfed8716632d34c9774e108e836aaae37b7109f30ad238e1

# Builder stage
FROM --platform=$BUILDPLATFORM ${BASE_IMAGE} AS builder
RUN apk add --no-cache ca-certificates tzdata

# Final minimal scratch image
FROM scratch

# Re-declare TARGETPLATFORM for this stage
ARG TARGETPLATFORM

# Copy supporting files from builder stage
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo

# Copy the Go binary (placed by GoReleaser under $TARGETPLATFORM/)
COPY --chmod=0755 ${TARGETPLATFORM}/gpsu /gpsu

# Copy the license and the notices of the bundled themes
COPY LICENSE.md THIRD_PARTY_NOTICES.md /usr/share/doc/gpsu/

# The web UI and API, then metrics and health checks
EXPOSE 8080 9465

# Run as a non-root user
USER 65534:65534

# Run the daemon by default
ENTRYPOINT ["/gpsu"]
CMD ["serve"]
