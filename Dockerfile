FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gleisgeist ./cmd/gleisgeist

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/gleisgeist /usr/local/bin/gleisgeist
COPY config /etc/gleisgeist
ENV GLEISGEIST_CONFIG=/etc/gleisgeist/gleisgeist.yaml
ENTRYPOINT ["/usr/local/bin/gleisgeist"]
