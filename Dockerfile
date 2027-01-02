# SPDX-FileCopyrightText: 2027 Noschvie
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

FROM golang:1.27-alpine AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /reikos ./cmd/reikos
RUN CGO_ENABLED=0 sh licenses.sh /licenses

FROM scratch
COPY --from=bau /reikos /reikos
COPY LICENSE COMMERCIAL-LICENSE.md /
COPY --from=bau /licenses /licenses
# Zum Prüfen von Zertifikaten, für Wechselkurse und einen Mailserver mit TLS
COPY --from=bau /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
ENV ADRESSE=:8080
EXPOSE 8080
USER 1000:1000
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/reikos", "-gesund", "http://127.0.0.1:8080/gesund"]
ENTRYPOINT ["/reikos"]
