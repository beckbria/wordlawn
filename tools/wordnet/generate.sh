#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
cd "${REPO_ROOT}"

START_MARKER="$(mktemp)"
trap 'rm -f "${START_MARKER}"' EXIT

if [[ $# -gt 0 ]]; then
  bazel run //tools/wordnet -- "$@"
else
  bazel run //tools/wordnet
fi

BAZEL_BIN="$(bazel info bazel-bin)"
WORDNET_OUT_DIR="${BAZEL_BIN}/tools/wordnet"

if [[ ! -d "${WORDNET_OUT_DIR}" ]]; then
  echo "Error: Bazel output directory not found: ${WORDNET_OUT_DIR}" >&2
  exit 1
fi

GENERATED_WLD=""
while IFS= read -r -d '' candidate; do
  if [[ -z "${GENERATED_WLD}" || "${candidate}" -nt "${GENERATED_WLD}" ]]; then
    GENERATED_WLD="${candidate}"
  fi
done < <(find "${WORDNET_OUT_DIR}" -type f -name '*.wld' -newer "${START_MARKER}" -print0)

if [[ -z "${GENERATED_WLD}" ]]; then
  echo "Error: no newly generated .wld dictionary found in ${WORDNET_OUT_DIR}" >&2
  exit 1
fi

FILENAME="$(basename "${GENERATED_WLD}")"
if [[ "${FILENAME}" =~ (^|[^0-9])([0-9]{4}(\.[0-9]+)*)([^0-9]|$) ]]; then
  VERSION="${BASH_REMATCH[2]}"
else
  echo "Error: could not extract version from '${FILENAME}'" >&2
  exit 1
fi

RELEASE_DIR="${REPO_ROOT}/release"
mkdir -p "${RELEASE_DIR}"

DEST="${RELEASE_DIR}/English Wordnet ${VERSION}.wld"
mv "${GENERATED_WLD}" "${DEST}"

echo "Moved ${GENERATED_WLD} -> ${DEST}"
