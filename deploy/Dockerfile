# Stage 1: Build TypeScript + React frontend
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
COPY web/ ./
RUN mkdir -p /src/internal/webembed/dist && npm run build

# Stage 2: Build single static Go binary with embedded frontend
FROM golang:alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum* ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/internal/webembed/dist ./internal/webembed/dist
RUN if [ -f go.sum ]; then go mod download; else go mod tidy; fi && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/subrosa ./cmd/subrosa

# Stage 3: Minimal read-only runtime image (zero shell, non-root)
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go-builder /out/subrosa /subrosa
EXPOSE 8080
USER nonroot:nonroot
ENV SUBROSA_ADDR=":8080"
ENTRYPOINT ["/subrosa"]
