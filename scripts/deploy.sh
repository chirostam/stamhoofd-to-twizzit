#!/usr/bin/env bash
set -euo pipefail
docker buildx build \
  --platform linux/arm64 \
  -t ghcr.io/chirostam/stamhoofd-to-twizzit:latest \
  --push .
