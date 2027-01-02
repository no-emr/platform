# Build stage
# Compiled for the target on the build machine's own platform: no emulation
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH

RUN apk add --no-cache git

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-w -s" -o migrate ./cmd/migrate

# Final stage
FROM alpine:3.20

RUN apk --no-cache add ca-certificates tzdata && \
    addgroup -g 1000 app && \
    adduser -D -u 1000 -G app app

WORKDIR /app

COPY --from=builder /build/migrate .
COPY --from=builder /build/migrations ./migrations
COPY --from=builder /build/ontology ./ontology

RUN chown -R app:app /app
USER app

ENTRYPOINT ["/app/migrate"]
