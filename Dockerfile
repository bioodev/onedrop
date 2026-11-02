# Etapa de compilación
FROM golang:1.27.3-alpine3.24 AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/onedrop .

# Etapa final
FROM alpine:3.24

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 onedrop \
    && mkdir -p /data \
    && chown onedrop /data

COPY --from=build /out/onedrop /usr/local/bin/onedrop

USER onedrop
WORKDIR /data
ENV ONEDROP_DATA=/data

EXPOSE 8080
ENTRYPOINT ["onedrop"]
CMD ["serve"]
