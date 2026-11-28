FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/nativeports-ao-rss .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/nativeports-ao-rss /nativeports-ao-rss
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/nativeports-ao-rss"]
CMD ["-config", "/config/config.yaml"]
