FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/api ./cmd/bootstrap

FROM alpine:3.22
COPY --from=build /out/api /usr/local/bin/midr-api
COPY --from=build /out/bootstrap /usr/local/bin/midr-bootstrap
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["midr-api"]
