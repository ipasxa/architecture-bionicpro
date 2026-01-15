FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy go mod and sum files
COPY go.mod ./

# Download all dependencies
RUN go mod download

# Copy the source code
COPY . .

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o reports .

# Use a smaller image for the final application
FROM alpine:3.23.2

RUN apk --no-cache add ca-certificates

WORKDIR /root/

# Copy the binary from builder
COPY --from=builder /app/reports .

ENV APP_PORT=8080

# Expose the application port
EXPOSE ${APP_PORT}

# Command to run the executable
CMD ["./reports"]