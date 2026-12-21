#!/usr/bin/env bash
set -euo pipefail
docker buildx build \
  --platform linux/arm64 \
  -t codeberg.org/chirostam/stamhoofd-to-twizzit:latest \
  --push .
