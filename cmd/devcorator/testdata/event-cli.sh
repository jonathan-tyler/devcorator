#!/bin/sh
set -eu

if [ "$1" = --version ]; then
  printf '%s\n' "${TEST_CLI_VERSION:?Set the fixture CLI version}"
  exit 0
fi

while [ "$#" -gt 0 ]; do
  if [ "$1" = --docker-path ]; then
    engine=$2
    break
  fi

  shift
done

case "$QUERY" in
  start) set -- events --format json --filter event=start --filter 'label=owner=with space' ;;
  since) set -- events --filter=event=start --since 2020-01-01T00:00:00Z ;;
  until) set -- events -f event=start --until=2020-01-01T00:00:00Z ;;
  history) set -- events --filter event=start --stream=false ;;
  other) set -- events --filter label=event=start --format --filter=event=start ;;
  *) exit 99 ;;
esac

exec "$engine" "$@"
