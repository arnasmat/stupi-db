FROM golang:1.27.1 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/stupi-cli ./cmd/stupi-cli \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/stupi-node ./cmd/stupi-node \
    && mkdir /out/data

FROM scratch AS stupi-cli
COPY --from=build /out/stupi-cli /stupi-cli
USER 65532:65532
ENTRYPOINT ["/stupi-cli"]

FROM scratch AS stupi-node
COPY --from=build /out/stupi-node /stupi-node
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
WORKDIR /data
VOLUME ["/data"]
EXPOSE 5001
ENTRYPOINT ["/stupi-node"]
CMD ["--dir=/data", "--listen=0.0.0.0:5001", "--advertise=stupi-node:5001"]
