# Qrator exporter
[![Build Status](https://travis-ci.org/StupidScience/qrator-exporter.svg?branch=master)](https://travis-ci.org/StupidScience/qrator-exporter)
[![Coverage Status](https://coveralls.io/repos/github/StupidScience/qrator-exporter/badge.svg)](https://coveralls.io/github/StupidScience/qrator-exporter)
[![Go Report Card](https://goreportcard.com/badge/github.com/StupidScience/qrator-exporter)](https://goreportcard.com/report/github.com/StupidScience/qrator-exporter)

Get statistics for all domains connected to an account from the [Curator API](https://api.curator.pro/) and expose them in Prometheus format. The exporter uses the current `statistics_current_ip` and `statistics_current_http` methods. `statistics_billable` is queried separately for billable traffic, and an unavailable billable endpoint leaves that metric at zero while preserving the other domain metrics. It falls back to the deprecated `statistics_get` response when an older API instance does not provide the current methods.

## Configuration

The exporter is configured with environment variables:

|Env var|Description|
|---|---|
|QRATOR_CLIENT_ID|Your client ID for qrator. Only digits required.|
|QRATOR_X_QRATOR_AUTH|`X-Qrator-Auth` header for API access. It is optional when using IP authorization.|
|QRATOR_API_URL|API endpoint. Defaults to `https://api.curator.pro/request`.|
|QRATOR_ENV_FILE|Optional path to a dotenv file. Defaults to `.env` in the working directory or next to the executable.|
|LOG_LEVEL|Minimum log level. Accepts `debug`, `info`, `warn` and `error`. Defaults to `info`.|

The application also reads `.env` from the working directory. Use
`.env.example` as a template. Existing process environment variables have
priority over values from the file. Set `QRATOR_ENV_FILE` to use another file.

The exporter listens on TCP port **9502**. Metrics are available at `/metrics`.

When `qrator_exporter_failed_domain_stats_scrapes_total` increases, look for
`failed to retrieve domain statistics` on stderr. The error includes the domain
name and ID and the failures from both the current and legacy methods. To
trace each API method, HTTP status and duration, start the exporter with
`LOG_LEVEL=debug ./run-local.sh` and request `/metrics`.

## Local test run

Use the wrapper to start the exporter with a client ID and API token:

```sh
./run-local.sh 12345 'your-api-token'
```

The same values can be passed with named options:

```sh
./run-local.sh --client-id 12345 --auth 'your-api-token'
```

The API URL defaults to `https://api.curator.pro/request`. Override it with
`--api-url` or `QRATOR_API_URL`. The token can also be supplied through
`QRATOR_X_QRATOR_AUTH`.

The wrapper loads `.env` automatically, so this is enough when the file is in
the repository directory:

```sh
./run-local.sh
```

## Curator API methods and API-key permissions

The exporter uses only read-only Curator API methods. When creating an API key,
allow the following method names:

| API class | Method | When the exporter calls it | Permission |
|---|---|---|---|
| `client` | `ping` | Once during exporter startup to validate the API URL and credentials | Required |
| `client` | `domains_get` | On every Prometheus scrape to list the client's domains and services | Required |
| `domain` or `service` | `statistics_current_ip` | On every scrape for each domain or service, for traffic, packet and blocked-IP metrics | Required |
| `domain` or `service` | `statistics_current_http` | On every scrape for each domain or service, for request, latency and HTTP-error metrics | Required |
| `domain` or `service` | `statistics_billable` | On every scrape for the `billable_traffic` metric | Recommended. The scrape continues with a zero billable value when this method returns HTTP 451 or another unavailable response |
| `domain` or `service` | `statistics_get` | Only as a fallback when the current IP or HTTP statistics methods are unavailable or return an invalid response | Required for compatibility with older API behavior |

The complete allowlist is therefore:

```text
ping
domains_get
statistics_current_ip
statistics_current_http
statistics_billable
statistics_get
```

The requests use these paths:

```text
POST /request/client/<QRATOR_CLIENT_ID>
POST /request/domain/<DOMAIN_ID>
POST /request/service/<SERVICE_ID>
```

The exporter sends `X-Qrator-Auth` with the configured token. The client ID and
domain or service IDs remain part of the API URL because Curator uses them to
select the resource, while the token authenticates the request. The exporter
does not call methods that create, modify or delete Curator resources.

## GitHub Container Registry

The workflow in `.github/workflows/container.yml` builds and publishes
`ghcr.io/northpowered/qrator-exporter` on pushes to `master` and on version
tags such as `v1.0.0`. Pull requests build the image without publishing it.

The workflow uses GitHub's built-in `GITHUB_TOKEN`. No API token or manually
created repository secret is required. In the repository settings, enable
`Read and write permissions` under `Settings → Actions → General → Workflow
permissions`. The workflow grants only `contents: read` and `packages: write`.
It also requests `id-token: write` so Docker can sign the generated SBOM and
provenance attestations.

## Exposed metrics

The exporter exposes traffic, packet, request-rate, latency, HTTP-error, blocked-IP and billable-traffic metrics for each domain. Current API values are rates for the latest statistics snapshot. The API fields are documented at [api.curator.pro](https://api.curator.pro/#types-statisticscurrentip).

## Run via Docker

The latest release is automatically published to the [Docker registry](https://hub.docker.com/r/stupidscience/qrator-exporter).

You can run it like this:
```
$ docker run -d --name qrator-exporter \
            -e QRATOR_CLIENT_ID=12345 \
            -e QRATOR_X_QRATOR_AUTH=12345abcdef \
            -p 9502:9502 \
            stupidscience/qrator-exporter
```

For a local container run, pass the file explicitly with Docker's environment
file option:

```sh
docker run --rm --env-file .env -p 9502:9502 \
  ghcr.io/northpowered/qrator-exporter:latest
```

Alternatively, mount the file for the application's built-in dotenv loader:

```sh
docker run --rm -p 9502:9502 \
  -v "$(pwd)/.env:/app/.env:ro" \
  ghcr.io/northpowered/qrator-exporter:latest
```
