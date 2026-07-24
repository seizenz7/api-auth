# --- Builder Stage ---
FROM golang:1.25.7-alpine AS builder

# Install ca-certificates & git jika dibutuhkan oleh go mod download
RUN apk add --no-cache git ca-certificates

WORKDIR /app

# Copy file dependency terlebih dahulu untuk memanfaatkan caching layer Docker
COPY go.mod go.sum* ./
RUN go mod download

# Copy seluruh source code
COPY . .
RUN go mod tidy

# Build binary Go dengan statis tanpa dependency C library luar
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o api-auth .

# --- Production Stage ---
FROM alpine:3.18 AS runtime

# Install ca-certificates untuk koneksi HTTPS 
RUN apk add --no-cache ca-certificates \
    && addgroup -S authgroup \
    && adduser -S authuser -G authgroup

WORKDIR /app

# Copy binary dari stage builder dengan kepemilikan non-root user
COPY --from=builder --chown=authuser:authgroup /app/api-auth /app/api-auth

# Gunakan non-root user demi keamanan
USER authuser

# Expose port aplikasi 
EXPOSE 8101

# Healthcheck menggunakan endpoint /health bawaan aplikasi
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8101/health || exit 1

# Command saat container dijalankan
CMD ["./api-auth"]
