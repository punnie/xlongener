FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /xlongener .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /xlongener /xlongener
VOLUME /data
EXPOSE 4242
ENV XLONGENER_FILENAME=/data/xlongener.txt
ENTRYPOINT ["/xlongener"]
