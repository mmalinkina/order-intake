FROM golang:1.24-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /order-intake ./cmd/order-intake

FROM debian:bookworm-slim
COPY --from=build /order-intake /usr/local/bin/order-intake
WORKDIR /app
COPY demo ./demo
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["order-intake"]
CMD ["serve"]
