# Talos cloud image for the home server (linux/amd64).
#
# Two stages: the first compiles the Go server with cgo (it links libopus to decode
# the robot's voice), the second keeps only the binary plus the runtime libraries,
# so the image stays small on a nearly full disk.

FROM golang:1.26-bookworm AS build
RUN apt-get update \
 && apt-get install -y --no-install-recommends libopus-dev libopusfile-dev pkg-config \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src
# Dependencies first: this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o /out/talos .

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends libopus0 libopusfile0 ca-certificates \
 && rm -rf /var/lib/apt/lists/*
# The server reads setup/, dashboard/dist/, certs/ and audio/ by relative path.
WORKDIR /app
COPY --from=build /out/talos /app/talos
COPY setup /app/setup
COPY dashboard/dist /app/dashboard/dist
ENTRYPOINT ["/app/talos"]
