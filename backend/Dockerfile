# ─────────────────────────────────────────────────────────────────────────────
# RecoverX Backend — Multi-stage Docker build
# Stage 1: Build the Go binary
# Stage 2: Minimal runtime image
# ─────────────────────────────────────────────────────────────────────────────

# ── Stage 1: Builder ──────────────────────────────────────────────────────────
FROM golang:alpine AS builder

RUN apk add --no-cache git

WORKDIR /app

# Cache dependency downloads before copying full source
COPY go.mod go.sum ./
RUN go mod download

# Copy the full source
COPY . .

# Compile — static binary, stripped debug info
RUN CGO_ENABLED=0 GOOS=linux go build \
      -ldflags='-w -s' \
      -o /recoverx \
      ./cmd/recoverx

# ── Stage 2: Runtime ─────────────────────────────────────────────────────────
FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata wget docker-cli

WORKDIR /app

# Copy the compiled binary
COPY --from=builder /recoverx /recoverx

# Copy migrations so the binary can run them at startup
COPY --from=builder /app/migrations /migrations

EXPOSE 8080

CMD ["/recoverx"]
