#!/usr/bin/env bash

set -euo pipefail

usage() {
	cat <<'EOF'
Usage:
  ./run-local.sh <client-id> [auth-token] [api-url]
  ./run-local.sh --client-id <id> [--auth <token>] [--api-url <url>]

The token may also be supplied through QRATOR_X_QRATOR_AUTH. The API URL
defaults to https://api.curator.pro/request.
EOF
}

client_id="${QRATOR_CLIENT_ID:-}"
auth_token="${QRATOR_X_QRATOR_AUTH:-}"
api_url="${QRATOR_API_URL:-https://api.curator.pro/request}"

if [[ $# -gt 0 && "$1" != -* ]]; then
	client_id="$1"
	shift
	if [[ $# -gt 0 ]]; then
		auth_token="$1"
		shift
	fi
	if [[ $# -gt 0 ]]; then
		api_url="$1"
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
			shift 2
			;;
		-a|--auth)
			if [[ $# -lt 2 ]]; then
				printf 'Missing value for %s\n' "$1" >&2
				usage >&2
				exit 2
			fi
			auth_token="$2"
			shift 2
			;;
		-u|--api-url)
			if [[ $# -lt 2 ]]; then
				printf 'Missing value for %s\n' "$1" >&2
				usage >&2
				exit 2
			fi
			api_url="$2"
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

if [[ -z "$client_id" ]]; then
	printf 'Client ID is required.\n' >&2
	usage >&2
	exit 2
fi

repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$repo_dir"

export QRATOR_CLIENT_ID="$client_id"
export QRATOR_X_QRATOR_AUTH="$auth_token"
export QRATOR_API_URL="$api_url"

exec go run .
