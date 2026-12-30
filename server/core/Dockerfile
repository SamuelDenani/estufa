# Cross-compiles on the build machine (for example the Mac with buildx) and
# ships a small static image for linux/amd64 or linux/arm64.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN GOARM=${TARGETVARIANT#v} CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/greenhouse-core .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 core \
    && mkdir -p /data /photos /run/homelab && chown core:core /data /photos /run/homelab
COPY --from=build /out/greenhouse-core /usr/local/bin/greenhouse-core
USER core
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/greenhouse-core"]
