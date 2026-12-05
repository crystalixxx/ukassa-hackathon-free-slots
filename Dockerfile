FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY contracts ./contracts
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -o /bin/freeslot/ ./cmd/...

FROM alpine:3.22
WORKDIR /app
COPY --from=build /bin/freeslot/ /usr/local/bin/
COPY demo/*.sql demo/
USER 65532:65532
CMD ["booking"]
