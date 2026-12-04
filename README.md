# Qrator exporter
[![Build Status](https://travis-ci.org/StupidScience/qrator-exporter.svg?branch=master)](https://travis-ci.org/StupidScience/qrator-exporter)
[![Coverage Status](https://coveralls.io/repos/github/StupidScience/qrator-exporter/badge.svg)](https://coveralls.io/github/StupidScience/qrator-exporter)
[![Go Report Card](https://goreportcard.com/badge/github.com/StupidScience/qrator-exporter)](https://goreportcard.com/report/github.com/StupidScience/qrator-exporter)

Get statistics for all domains connected to an account from the [Curator API](https://api.curator.pro/) and expose them in Prometheus format. The exporter uses the current `statistics_current_ip`, `statistics_current_http` and `statistics_billable` methods. It falls back to the deprecated `statistics_get` response when an older API instance does not provide the current methods.

## Configuration

The exporter is configured with environment variables:

|Env var|Description|
|---|---|
|QRATOR_CLIENT_ID|Your client ID for qrator. Only digits required.|
|QRATOR_X_QRATOR_AUTH|`X-Qrator-Auth` header for API access. It is optional when using IP authorization.|
|QRATOR_API_URL|API endpoint. Defaults to `https://api.curator.pro/request`.|

The exporter listens on TCP port **9502**. Metrics are available at `/metrics`.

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
