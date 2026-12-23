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
# The screens link to the source code of this exact version (AGPL-3.0).
ARG VERSION=dev
ARG COMMIT=
RUN CGO_ENABLED=0 go build -trimpath -o /core-mkt -ldflags="-s -w \
  -X github.com/adrianofreires/core-mkt/internal/core/version.Name=${VERSION} \
  -X github.com/adrianofreires/core-mkt/internal/core/version.Commit=${COMMIT}" .

# No shell and no package manager. It runs as a user without privileges and writes nothing to disk.
FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.title="Core MKT" \
      org.opencontainers.image.source="https://github.com/adrianofreires/core-mkt" \
      org.opencontainers.image.licenses="AGPL-3.0-only"
WORKDIR /app
COPY --from=backend /core-mkt ./
COPY --from=frontend /src/public ./public
COPY LICENSE NOTICE ./
ENV APP_ENV=production \
    APP_DEBUG=false \
    LOG_FORMAT=json \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8000
EXPOSE 8000
ENTRYPOINT ["/app/core-mkt"]
CMD ["serve"]
