ARG IMAGE_REGISTRY=docker.m.daocloud.io
FROM ${IMAGE_REGISTRY}/library/node:24-alpine AS web
WORKDIR /build/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM ${IMAGE_REGISTRY}/library/golang:1.27-alpine AS api
WORKDIR /build
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /lakeview ./cmd/lakeview

FROM ${IMAGE_REGISTRY}/library/alpine:3.23
RUN apk add --no-cache ca-certificates podman && adduser -D -u 10001 lakeview
COPY --from=web /build/web/dist /opt/lakeview/web/dist
COPY --from=api /lakeview /usr/local/bin/lakeview
COPY deploy/container/podman-host.sh /usr/local/bin/podman-host
RUN chmod +x /usr/local/bin/podman-host
ENV UI_DIST=/opt/lakeview/web/dist LISTEN_ADDR=:8080 PODMAN_BIN=/usr/local/bin/podman-host
EXPOSE 8080
USER lakeview
ENTRYPOINT ["/usr/local/bin/lakeview"]
