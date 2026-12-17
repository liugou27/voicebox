FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -o /out/voicebox ./cmd/voicebox

FROM alpine:3
RUN apk add --no-cache ca-certificates \
 && adduser -D -u 10001 voicebox \
 && mkdir -p /var/lib/voicebox \
 && chown voicebox /var/lib/voicebox
USER voicebox
COPY --from=build /out/voicebox /usr/local/bin/voicebox
EXPOSE 80 443 8443/udp
ENTRYPOINT ["voicebox"]
