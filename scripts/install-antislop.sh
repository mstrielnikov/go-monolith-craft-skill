#!/usr/bin/env bash
set -euo pipefail

# Safely vendor antislop-go (and optional .golangci.yml) into the current Go repository.
# Refuses to overwrite an existing installation so local team customizations are preserved.

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
ASSET_DIR="${SKILL_DIR}/assets/antislop-go"
GOLANGCI_TEMPLATE="${SKILL_DIR}/templates/.golangci.yml"

DEST_REL="${1:-tools/antislop-go}"
TARGET_ROOT="$(pwd)"
DEST_ABS="${TARGET_ROOT}/${DEST_REL}"

if [[ ! -d "${ASSET_DIR}" ]]; then
  echo "error: bundled antislop-go assets not found at ${ASSET_DIR}" >&2
  exit 1
fi

if [[ -e "${DEST_ABS}" ]]; then
  echo "error: destination already exists: ${DEST_ABS}" >&2
  echo "Refusing to overwrite an existing vendored antislop-go installation." >&2
  echo "Stage into a temp directory and merge manually to preserve local policy." >&2
  exit 1
fi

mkdir -p "$(dirname -- "${DEST_ABS}")"
cp -R "${ASSET_DIR}" "${DEST_ABS}"

INSTALLED_AT="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
cat > "${DEST_ABS}/UPSTREAM.md" <<EOF
# Vendored antislop-go Provenance

- **Source skill**: \`go-monolith-craft\`
- **Source path**: \`${ASSET_DIR}\`
- **Installed path**: \`${DEST_REL}\`
- **Installed at (UTC)**: \`${INSTALLED_AT}\`
- **Local deviations**: none recorded yet
EOF

echo "Installed vendored antislop-go to: ${DEST_REL}"
echo "Recorded provenance in: ${DEST_REL}/UPSTREAM.md"

if [[ ! -e "${TARGET_ROOT}/.golangci.yml" ]] && [[ -f "${GOLANGCI_TEMPLATE}" ]]; then
  cp "${GOLANGCI_TEMPLATE}" "${TARGET_ROOT}/.golangci.yml"
  echo "Copied starter .golangci.yml to repository root (review depguard module rules)."
else
  echo "Skipped .golangci.yml (already exists at repository root; merge rules manually from ${GOLANGCI_TEMPLATE})."
fi

cat <<EOF

Next steps:
  1. Verify vendored analyzer tests:
     (cd ${DEST_REL} && go test -race ./...)
  2. Build and run against your Go module:
     (cd ${DEST_REL} && go build -o "${TARGET_ROOT}/bin/antislop" ./cmd/antislop)
     go vet -vettool=./bin/antislop ./...
EOF
