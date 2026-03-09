FROM golang:1.23-alpine AS build

WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /mcproxy ./cmd/mcproxy

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
    && mkdir -p /var/lib/mcproxy /etc/mcproxy

COPY --from=build /mcproxy /usr/local/bin/mcproxy

ENTRYPOINT ["mcproxy"]
CMD ["-config", "/etc/mcproxy/config.json"]
