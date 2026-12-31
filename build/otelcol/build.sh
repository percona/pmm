#!/bin/bash

# Builds PMM's OpenTelemetry Collector from manifest.yaml into _build/otelcol at the repository root.
# It regenerates go.mod, go.sum and the Go files here: commit them with every change of the manifest.
# It also copies the package mask into the processor, because importing percona/pmm would add all its dependencies.

set -o errexit
set -o nounset
set -o pipefail

builder_version=v0.167.0

cd "$(dirname "$0")"
build_dir=$(cd ../.. && pwd -P)/_build

export CGO_ENABLED=0
export GOTOOLCHAIN=local

mkdir -p "${build_dir}"

rm -rf maskprocessor/mask
mkdir maskprocessor/mask
find ../../managed/services/otel/mask -maxdepth 1 -name '*.go' ! -name '*_test.go' -exec cp {} maskprocessor/mask/ \;

# The builder runs on this machine, also when GOOS and GOARCH ask for a collector for another one.
env -u GOOS -u GOARCH GOBIN="${build_dir}" go install "go.opentelemetry.io/collector/cmd/builder@${builder_version}"
env -u GOOS -u GOARCH "${build_dir}/builder" --config manifest.yaml --skip-compilation

go build -trimpath -ldflags='-s -w' -o "${build_dir}/otelcol" .
