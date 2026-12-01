# Stage 1: Build the React + TypeScript + Tailwind v4 frontend from web/ into api/dist
FROM node:22-alpine AS ui-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm install
COPY web/ ./
RUN npm run build

# Stage 2: Build the single Go binary embedding api/dist
FROM golang:1.24-alpine AS go-builder
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
COPY --from=ui-builder /src/api/dist ./api/dist
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/perfectOddsBot .

# Stage 3: Minimal runtime image with CA certs and IANA timezone data
FROM alpine:3.21
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=go-builder /out/perfectOddsBot /app/perfectOddsBot
EXPOSE 8080
ENTRYPOINT ["/app/perfectOddsBot"]
