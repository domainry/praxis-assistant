#!/usr/bin/env bash
# Append one test transport to the provider package in this test binary only.
# Never write to the module cache or reuse the production package build ID.
set -eu
tool=$1
shift
if [[ ${tool##*/} == compile ]]; then
  if [[ $1 == -V=full ]]; then
    printf '%s oidc-test-%s\n' "$("$tool" "$@")" "$(shasum -a 256 "$PRAXIS_OIDC_TEST_FILE" | cut -d' ' -f1)"
    exit 0
  fi
  if [[ ${TOOLEXEC_IMPORTPATH:-} == github.com/domainry/domainry-identity/internal/infrastructure/identityprovider ]]; then
    exec "$tool" "$@" "$PRAXIS_OIDC_TEST_FILE"
  fi
fi
exec "$tool" "$@"
