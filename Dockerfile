# Stage 1: compile CGO-free static Go binary with embedded UI & pure-Go SQLite
FROM golang:1.27-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN mkdir -p /data && chown -R 65532:65532 /data
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /out/tslinks ./cmd/tslinks

# Stage 2: minimal non-root runtime
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go-builder /out/tslinks /tslinks
COPY --from=go-builder --chown=65532:65532 /data /data
USER 65532:65532
VOLUME ["/data"]
ENV TSLINKS_DATA_DIR=/data
ENTRYPOINT ["/tslinks"]
