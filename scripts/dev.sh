#!/usr/bin/env bash
set -euo pipefail

echo "=== Kizuna Environment Check ==="

command -v go >/dev/null 2>&1 || { echo "Go is required but not installed."; exit 1; }
command -v node >/dev/null 2>&1 || { echo "Node.js is required but not installed."; exit 1; }
command -v npm >/dev/null 2>&1 || { echo "npm is required but not installed."; exit 1; }
command -v docker >/dev/null 2>&1 || { echo "Docker is recommended but not installed."; }

echo "Go version: $(go version)"
echo "Node version: $(node -v)"
echo "npm version: $(npm -v)"
echo "All baseline prerequisites met."

