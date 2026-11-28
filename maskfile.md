# Tasks

## generate

> Generate per-API Go model packages from PayPal OpenAPI specs

```bash
set -euo pipefail
python3 scripts/generate_openapi.py
```

## download

> Refresh PayPal OpenAPI specs from upstream (override ref with PAYPAL_SPEC_REF=<commit-sha>)

```bash
set -euo pipefail
mkdir -p openapi

ref="${PAYPAL_SPEC_REF:-90e8041ffe02d80c452d2b476bedd59a8d219bdc}"
base="https://raw.githubusercontent.com/paypal/paypal-rest-api-specifications/${ref}/openapi"

while IFS= read -r spec; do
    echo "refreshing ${spec} (ref=${ref})"
    tmp=$(mktemp)
    trap 'rm -f "$tmp"' EXIT
    curl -fsSL "${base}/${spec}" -o "$tmp"
    python3 -m json.tool "$tmp" >/dev/null
    mv "$tmp" "openapi/${spec}"
    trap - EXIT
done < <(python3 scripts/generate_openapi.py --list-specs)

echo "done"
```

## check

> Verify generated code and SDK build, vet, lint, and pass tests with race detector

```bash
set -euo pipefail
go build ./...
go vet ./...
go tool -modfile=tools.mod staticcheck ./...
go tool -modfile=tools.mod unparam ./...
go test -race ./...
```

## openapi

> Download specs, regenerate types, and verify build/tests

```bash
set -euo pipefail
mask download
mask generate
mask check
```
