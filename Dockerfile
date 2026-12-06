FROM --platform=$BUILDPLATFORM node:24 AS builder

WORKDIR /web
COPY ./VERSION .
COPY ./web .

RUN npm ci --legacy-peer-deps --prefix /web/admin
RUN npm ci --legacy-peer-deps --prefix /web/studio

RUN REACT_APP_VERSION=$(cat ./VERSION) npm run build --prefix /web/admin
RUN REACT_APP_VERSION=$(cat ./VERSION) npm run build --prefix /web/studio

FROM golang:1.27.1-alpine AS builder2

RUN apk add --no-cache \
    gcc \
    musl-dev \
    sqlite-dev \
    build-base

ENV GO111MODULE=on \
    CGO_ENABLED=1 \
    GOOS=linux

WORKDIR /build

ADD go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=builder /web/build ./web/build

RUN go build -trimpath -ldflags "-s -w -X 'github.com/InfinRatio/a1o-platform/common.Version=$(cat VERSION)' -linkmode external -extldflags '-static'" -o a1o-platform

FROM alpine:latest

RUN apk add --no-cache ca-certificates tzdata poppler-utils

COPY --from=builder2 /build/a1o-platform /

EXPOSE 3000
WORKDIR /data
ENTRYPOINT ["/a1o-platform"]
