FROM golang:1.23-alpine AS builder
WORKDIR /app
# Copy all sources first so go mod tidy can resolve deps from .go files
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o study .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /app/study .
EXPOSE 8080
CMD ["./study"]
