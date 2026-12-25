FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/fcm-service ./cmd/fcm-service

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/fcm-service /fcm-service
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/fcm-service"]
