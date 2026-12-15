# Build the UI, build a static Go binary with the UI embedded, ship it on a small base.

FROM --platform=$BUILDPLATFORM node:20-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS go
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/symod ./cmd/symod

FROM alpine:3.20
RUN adduser -D -H -u 10001 symod && mkdir /data && chown symod /data
USER symod
COPY --from=go /out/symod /usr/local/bin/symod
ENV SYMOD_HOST=0.0.0.0 SYMOD_PORT=8338 SYMOD_DB=/data/symod.db
VOLUME /data
EXPOSE 8338
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8338/api/health || exit 1
ENTRYPOINT ["symod"]
