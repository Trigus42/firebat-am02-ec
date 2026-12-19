FROM --platform=$BUILDPLATFORM golang:1.27.1-alpine@sha256:8a5910f31396cd4d89662f56c68b3ae31d374308270a1c3bd96672ee5ed43414 AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-s -w" -o /firebat-ec ./cmd/firebat-ec

FROM scratch
COPY --from=build /firebat-ec /firebat-ec
USER 0:0
ENTRYPOINT ["/firebat-ec"]
CMD ["daemon"]
