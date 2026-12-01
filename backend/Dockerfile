# Build stage
FROM golang:1.26-alpine AS builder
WORKDIR /app

# Install build deps
RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /server ./cmd/server

# Runtime stage
FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 appuser
COPY --from=builder /server /app/server
# Migrations are embedded; frontend not included in backend-only deploy.
ENV PORT=8080
EXPOSE 8080
USER appuser
CMD ["/app/server"]
