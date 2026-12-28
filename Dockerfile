# syntax=docker/dockerfile:1

# Both build stages run on the builder's own CPU; Go cross-compiles for the target.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY server/ ./
COPY --from=web /web/dist ./cmd/gamedb/frontend
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /gamedb ./cmd/gamedb

FROM gcr.io/distroless/static-debian12
COPY --from=build /gamedb /gamedb
ENV DATA_DIR=/data
ENV HTTP_ADDR=:8080
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/gamedb"]
