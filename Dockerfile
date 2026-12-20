FROM node:25-alpine AS web-builder
WORKDIR /src
COPY . .
RUN if [ -f web/package.json ]; then \
      cd web && npm ci && npm run build && rm -rf node_modules; \
    fi

FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY --from=web-builder /src ./
RUN apk add --no-cache ca-certificates && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /birdnet-mcp ./cmd/birdnet-mcp

FROM scratch
LABEL io.modelcontextprotocol.server.name="io.github.zax0rz/birdnet-go-mcp"
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /birdnet-mcp /usr/local/bin/birdnet-mcp
USER 65534:65534
EXPOSE 8092
ENTRYPOINT ["birdnet-mcp", "serve"]
