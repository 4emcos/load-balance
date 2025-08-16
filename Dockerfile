FROM golang:1.24.6 as base

WORKDIR /app
COPY . /app

RUN go mod download
RUN CGO_ENABLED=0 GOOS=linux go build main.go

FROM alpine
COPY go.mod ./
COPY --from=base /app/main ./

EXPOSE 9999

CMD ["./main"]