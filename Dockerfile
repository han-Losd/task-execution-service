FROM golang:1.24-alpine AS builder

WORKDIR /src

ARG HTTP_PROXY
ARG HTTPS_PROXY
ARG NO_PROXY
ARG GOPROXY=https://goproxy.cn,direct

ENV HTTP_PROXY=${HTTP_PROXY}
ENV HTTPS_PROXY=${HTTPS_PROXY}
ENV NO_PROXY=${NO_PROXY}
ENV GOPROXY=${GOPROXY}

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
