# Builds the MCP server as a small static image that serves streamable HTTP.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /recipe-mcp ./cmd/recipe-mcp

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /recipe-mcp /recipe-mcp
EXPOSE 8080
ENTRYPOINT ["/recipe-mcp"]
CMD ["-http", ":8080"]
