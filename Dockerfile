FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /registry ./cmd/registry

FROM python:3.12-alpine AS runtime
RUN pip install --no-cache-dir --disable-pip-version-check xlrd==2.0.2 \
    && addgroup -S app && adduser -S -G app app \
    && mkdir -p /data/files && chown app:app /data/files
COPY --from=build /registry /usr/local/bin/registry
USER app
ENTRYPOINT ["registry"]
CMD ["api"]

FROM runtime AS tests
USER root
COPY --from=build /usr/local/go /usr/local/go
COPY --from=build /go/pkg/mod /go/pkg/mod
COPY --from=build /src /src
WORKDIR /src
ENV PATH="/usr/local/go/bin:${PATH}" GOMODCACHE=/go/pkg/mod CGO_ENABLED=0
ENTRYPOINT ["go", "test", "-count=1", "-v", "./..."]
CMD []

FROM runtime AS release
