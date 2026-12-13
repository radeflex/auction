FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY . .
RUN --mount=type=tmpfs,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/root/.cache/go-build \
    GOMAXPROCS=2 CGO_ENABLED=0 go build -p 2 -trimpath -ldflags="-s -w" -o /auction ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 auction
USER auction
COPY --from=build /auction /usr/local/bin/auction
EXPOSE 8080
ENTRYPOINT ["auction"]
