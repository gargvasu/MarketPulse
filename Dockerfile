# syntax=docker/dockerfile:1

# ── build stage ──────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY *.go ./
COPY static/ ./static/
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o stock-api .

# ── final stage ──────────────────────────────────────────────────────────────
FROM alpine:3.19
# ca-certificates is required for outbound TLS calls to Yahoo Finance.
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/stock-api .
EXPOSE 8787
CMD ["./stock-api"]
