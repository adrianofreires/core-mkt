# One image for every role (ADR-05): the command chooses between serve (default), queue:work,
# schedule:work, and erp:migrate.

FROM node:22-alpine AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM golang:1.27-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The screens show it.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -o /core-mkt -ldflags="-s -w \
  -X github.com/adrianofreires/core-mkt/internal/core/version.Name=${VERSION}" .

# docker build --target operator: what deploy/stack.yaml uses to prepare the database, back it up, and
# restore it. It has the tools of PostgreSQL, and holds the passwords that the image below never sees.
FROM postgres:16-alpine AS operator
LABEL org.opencontainers.image.title="Core MKT operator" \
      org.opencontainers.image.source="https://github.com/adrianofreires/core-mkt" \
      org.opencontainers.image.licenses="LicenseRef-Core-MKT"
ARG COMMIT=unknown
ENV APP_ENV=production APP_DEBUG=false LOG_FORMAT=json CORE_MKT_COMMIT=${COMMIT}
WORKDIR /app
COPY --from=backend /core-mkt ./
COPY LICENSE NOTICE database/init/01-bootstrap.sql deploy/postgres/02-passwords.sql ./
COPY deploy/operator/core-mkt /usr/local/bin/core-mkt
RUN mkdir /backups && chown postgres:postgres /backups && chmod 700 /backups
USER postgres
ENTRYPOINT ["/usr/local/bin/core-mkt"]
CMD ["supervise"]

# No shell and no package manager. It runs as a user without privileges and writes nothing to disk.
FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.title="Core MKT" \
      org.opencontainers.image.source="https://github.com/adrianofreires/core-mkt" \
      org.opencontainers.image.licenses="LicenseRef-Core-MKT"
WORKDIR /app
COPY --from=backend /core-mkt ./
COPY --from=frontend /src/public ./public
COPY LICENSE NOTICE ./
# An upload passes through a temporary file. The disk is read-only (deploy/), and /dev/shm is the memory that
# Docker keeps writable in every container, up to 64 MB.
ENV TMPDIR=/dev/shm \
    APP_ENV=production \
    APP_DEBUG=false \
    LOG_FORMAT=json \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8000
EXPOSE 8000
ENTRYPOINT ["/app/core-mkt"]
CMD ["serve"]
