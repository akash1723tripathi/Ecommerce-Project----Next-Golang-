FROM golang:1.26-alpine AS build
RUN apk --no-cache add ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
COPY events events
COPY notification notification
RUN go build -o /go/bin/consumer ./notification/cmd/consumer && go build -o /go/bin/emailworker ./notification/cmd/emailworker

FROM alpine:3.22
RUN apk --no-cache add ca-certificates
COPY --from=build /go/bin/consumer /go/bin/emailworker /usr/bin/
# The same image runs either program; compose picks one with `command`.
CMD ["consumer"]
