FROM golang:1.27-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/root/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/root/go/pkg/mod \
    CGO_ENABLED=0 GOOS=linux go build -o /card-vault ./cmd/server

FROM alpine:3.24
RUN apk add --no-cache curl
COPY --from=build /card-vault /card-vault
EXPOSE 8083
ENTRYPOINT ["/card-vault"]
