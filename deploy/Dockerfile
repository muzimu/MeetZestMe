ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1.27.5-alpine
ARG ALPINE_IMAGE=alpine:3.22

FROM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM ${GO_IMAGE} AS go-builder
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/meetzestme .

FROM ${ALPINE_IMAGE}
RUN apk add --no-cache ca-certificates \
    && addgroup -g 10001 -S app \
    && adduser -D -u 10001 -G app -h /app app \
    && mkdir -p /app/web /app/data \
    && chown -R 10001:10001 /app
WORKDIR /app
COPY --from=go-builder /out/meetzestme /app/meetzestme
COPY --from=web-builder /src/web/dist /app/web/dist
COPY deploy/config.example.yaml /app/config.example.yaml
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/app/meetzestme"]
