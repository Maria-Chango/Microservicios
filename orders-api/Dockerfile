FROM golang:1.22-bookworm AS build
WORKDIR /app
COPY go.mod .
COPY main.go .
RUN go mod tidy
RUN CGO_ENABLED=1 GOOS=linux go build -o orders-api .

FROM debian:bookworm-slim
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=build /app/orders-api .
ENV DB_PATH=/app/data/orders.db

EXPOSE 8002
CMD ["./orders-api"]