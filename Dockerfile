FROM golang:1.26.11-alpine3.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/qrator-exporter .

FROM alpine:3.24

WORKDIR /app

RUN apk add --no-cache ca-certificates=20261020-r0 \
	&& addgroup -S -g 10001 qrator \
	&& adduser -S -u 10001 -G qrator qrator

COPY --from=builder --chown=10001:10001 /out/qrator-exporter /usr/local/bin/qrator-exporter

USER 10001:10001
EXPOSE 9502

ENTRYPOINT ["/usr/local/bin/qrator-exporter"]
