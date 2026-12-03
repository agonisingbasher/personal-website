FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /setlist-api ./cmd/server
FROM alpine:3.20
COPY --from=build /setlist-api /setlist-api
EXPOSE 8080
CMD ["/setlist-api"]
