FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/picooc-mcp ./cmd/picooc-mcp

FROM alpine:3.25
# Required by the MCP registry: proves this image is the published server.
LABEL io.modelcontextprotocol.server.name="io.github.kondratjev/picooc-mcp-go"
RUN apk add --no-cache ca-certificates tzdata && addgroup -g 10001 app && adduser -D -u 10001 -G app -h /home/app app \
    && mkdir -p /home/app/.picooc-mcp \
    && chown -R app:app /home/app
COPY --from=build /out/picooc-mcp /usr/local/bin/picooc-mcp
USER app
ENV HOME=/home/app
WORKDIR /home/app
VOLUME ["/home/app/.picooc-mcp"]
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/picooc-mcp"]
