FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY server/ .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /wagent-server ./cmd/server/

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /wagent-server /usr/local/bin/wagent-server
RUN mkdir -p /data/documents /data/media
EXPOSE 8080
ENTRYPOINT ["wagent-server"]
