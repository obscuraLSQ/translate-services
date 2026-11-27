FROM golang:1.25-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
ENV GOPROXY=https://goproxy.cn,direct
RUN go mod download
COPY main.go ./
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/translate-services .

FROM alpine:3.22

RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/translate-services /app/translate-services
USER 65532:65532
ENV CONFIG_FILE=/app/config.yaml PORT=60024
EXPOSE 60024
ENTRYPOINT ["/app/translate-services"]
