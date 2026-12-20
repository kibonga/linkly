# Build stage: full Go toolchain, discarded after the build.
FROM golang:1.26-alpine AS build
WORKDIR /src
# Dependencies first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Static binary (no libc), so it runs on a distroless base.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/shortener .

# Runtime stage: no shell, no package manager, runs as non-root (UID 65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/shortener /shortener
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/shortener"]
