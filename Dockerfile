FROM golang:1.27.4-bookworm AS build
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends brotli python3 \
    && find /var/lib/apt/lists -mindepth 1 -delete
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN make web

FROM caddy:2-alpine
COPY Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/dist/web/ /srv/
USER 65532:65532
EXPOSE 8080
