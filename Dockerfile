FROM golang:1.24-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/todo .

FROM alpine:3.22

WORKDIR /app

COPY --from=builder /out/todo /usr/local/bin/todo

EXPOSE 8080

ENTRYPOINT ["todo"]
CMD ["serve"]
