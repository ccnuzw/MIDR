FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /out/midr-api ./cmd/api

FROM alpine:3.22
COPY --from=build /out/midr-api /usr/local/bin/midr-api
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["midr-api"]
