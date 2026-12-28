#!/bin/sh
# Writes .env from .env.example, with a random value for each
# "generate". Never touches an existing .env.
set -eu
umask 077
cd "$(dirname "$0")/.."

[ ! -e .env ] || exit 0

tmp=$(mktemp .env.XXXXXX)
trap 'rm -f "$tmp"' EXIT
while IFS= read -r line; do
	case $line in
	*=generate)
		secret=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
		printf '%s=%s\n' "${line%=generate}" "$secret"
		;;
	*)
		printf '%s\n' "$line"
		;;
	esac
done <.env.example >"$tmp"
mv "$tmp" .env
