FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.mod ./
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 go build -o north-star .

FROM alpine:3.20
WORKDIR /app
RUN adduser -D -u 10001 app
COPY --from=builder /app/north-star .
USER app
EXPOSE 8080
CMD ["./north-star"]
