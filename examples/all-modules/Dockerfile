FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY . .
WORKDIR /src/examples/all-modules
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lattice-example .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/lattice-example /usr/local/bin/lattice-example
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/lattice-example"]
