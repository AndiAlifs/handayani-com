# NYAMPE core service (Go) — the API gateway. Multi-stage: build a static binary, run on alpine.
FROM golang:1.24-alpine AS build

WORKDIR /src

# Modules resolve via the Go proxy (HTTPS), so no git/apk packages are needed.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/server .

FROM alpine:3.20
WORKDIR /app
# CA certs copied from the build stage (no network apk fetch needed); the static
# binary needs no other runtime packages, and embeds its own tzdata.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/server .

# Run unprivileged. /data/uploads is where pre-read files go (UPLOAD_DIR); it
# is created here owned by the app user so a fresh named volume (compose) or
# an fsGroup-owned PVC (Kubernetes) is writable.
RUN adduser -D -H -u 10001 app && mkdir -p /data/uploads && chown -R 10001:10001 /data
USER 10001

EXPOSE 8080
# ENTRYPOINT, not CMD, so arguments append: `server migrate` is what the
# Kubernetes init container runs (args: ["migrate"]).
ENTRYPOINT ["/app/server"]
