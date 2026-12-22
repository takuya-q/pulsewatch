FROM golang:1.27-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/pulsewatch ./cmd/pulsewatch

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 pulsewatch

WORKDIR /app
COPY --from=builder /out/pulsewatch /usr/local/bin/pulsewatch

USER pulsewatch
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/pulsewatch"]
