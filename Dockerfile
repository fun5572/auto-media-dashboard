# Stage 1: Build lightweight React + Vite frontend
FROM node:22-alpine AS web-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# Stage 2: Build zero-dependency Go backend with embedded static UI
FROM golang:1.25-alpine AS go-builder
WORKDIR /src/backend
COPY backend/go.mod ./
COPY backend/ ./
COPY --from=web-builder /src/backend/internal/web/dist ./internal/web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/dashboard .

# Stage 3: Minimal ~15MB production runtime
FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/dashboard /app/dashboard
EXPOSE 3000 9999
ENTRYPOINT ["/app/dashboard"]
