#!/usr/bin/env bash

set -euo pipefail

usage() {
	cat <<'EOF'
Usage:
  ./run-local.sh
  ./run-local.sh <client-id> [auth-token] [api-url]
  ./run-local.sh --client-id <id> [--auth <token>] [--api-url <url>]

Values are read from .env when command-line values and environment variables
are not supplied. The token may also be supplied through QRATOR_X_QRATOR_AUTH.
The API URL defaults to https://api.curator.pro/request.
EOF
}

client_id="${QRATOR_CLIENT_ID-}"
auth_token="${QRATOR_X_QRATOR_AUTH-}"
api_url="${QRATOR_API_URL-}"
client_id_override=false
auth_override=false
api_url_override=false

if [[ ${QRATOR_CLIENT_ID+x} ]]; then client_id_override=true; fi
if [[ ${QRATOR_X_QRATOR_AUTH+x} ]]; then auth_override=true; fi
if [[ ${QRATOR_API_URL+x} ]]; then api_url_override=true; fi

if [[ $# -gt 0 && "$1" != -* ]]; then
	client_id="$1"
	client_id_override=true
	shift
	if [[ $# -gt 0 ]]; then
		auth_token="$1"
		auth_override=true
		shift
	fi
	if [[ $# -gt 0 ]]; then
		api_url="$1"
		api_url_override=true
		shift
	fi
fi

while [[ $# -gt 0 ]]; do
	case "$1" in
		-c|--client-id)
			if [[ $# -lt 2 ]]; then
				printf 'Missing value for %s\n' "$1" >&2
				usage >&2
				exit 2
			fi
			client_id="$2"
			client_id_override=true
			shift 2
			;;
		-a|--auth)
			if [[ $# -lt 2 ]]; then
				printf 'Missing value for %s\n' "$1" >&2
				usage >&2
				exit 2
			fi
			auth_token="$2"
			auth_override=true
			shift 2
			;;
		-u|--api-url)
			if [[ $# -lt 2 ]]; then
				printf 'Missing value for %s\n' "$1" >&2
				usage >&2
				exit 2
			fi
			api_url="$2"
			api_url_override=true
			shift 2
			;;
		-h|--help)
			usage
			exit 0
			;;
		*)
			printf 'Unknown argument: %s\n' "$1" >&2
			usage >&2
			exit 2
			;;
	esac
done

repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$repo_dir"

if [[ "$client_id_override" == true ]]; then
	export QRATOR_CLIENT_ID="$client_id"
fi
if [[ "$auth_override" == true ]]; then
	export QRATOR_X_QRATOR_AUTH="$auth_token"
fi
if [[ "$api_url_override" == true ]]; then
	export QRATOR_API_URL="$api_url"
fi

exec go run .
