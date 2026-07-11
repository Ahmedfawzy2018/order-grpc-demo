# syntax=docker/dockerfile:1

# Shared multi-stage build for all three services. The service to build is
# selected via the SERVICE build arg (a package path), so one Dockerfile
# produces the inventory, order, and gateway images. See docker-compose.yml.

# ---- build stage ----------------------------------------------------------
FROM golang:1.22-alpine AS build
WORKDIR /src

# Download dependencies first so this layer is cached across code changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG SERVICE
RUN test -n "$SERVICE" || (echo "SERVICE build arg is required" && exit 1)
# Static, stripped binary — no libc dependency, so it runs on a minimal base.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app ./${SERVICE}

# ---- runtime stage --------------------------------------------------------
# Alpine (not distroless) so busybox `wget` is available for container
# healthchecks against the HTTP /healthz endpoint.
FROM alpine:3.20
RUN apk add --no-cache ca-certificates \
	&& adduser -D -u 10001 appuser
USER appuser
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
