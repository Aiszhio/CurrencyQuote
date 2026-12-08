FROM golang:1.27.0-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /quotes ./cmd/quotes

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /quotes /quotes
EXPOSE 8080
ENTRYPOINT ["/quotes"]
