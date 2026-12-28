FROM golang:1.26 AS dependencies
WORKDIR /app
COPY backend/go.mod backend/go.sum ./
RUN go mod download

FROM dependencies AS builder
COPY backend/ .
RUN CGO_ENABLED=0 go build -trimpath -o /app/main ./cmd/app

FROM alpine:3.23
WORKDIR /app
RUN apk --no-cache add ca-certificates && mkdir -p /app/storage/books && chown 1000:1000 /app/storage/books
COPY --from=builder /app/main .
COPY frontentd /frontentd
USER 1000:1000
EXPOSE 8080
CMD ["./main"]
