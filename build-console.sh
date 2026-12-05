#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
mkdir -p bin
CGO_ENABLED=0 go build -tags console -trimpath -buildvcs=false -ldflags="-s -w" -o bin/Photon-Console ./cmd/photon-console
echo "Built bin/Photon-Console"
