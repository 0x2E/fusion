#!/bin/sh

set -eu

test_backend() {
  echo "testing backend"
  (cd backend && go test -race ./...)
}

test_frontend() {
  echo "testing frontend"
  (
    cd frontend
    pnpm install --frozen-lockfile --prefer-offline
    pnpm run typecheck
    pnpm run test
    pnpm run check:i18n
  )
}

test_all() {
  test_backend
  test_frontend
}

test_e2e() {
  build_frontend
  build_backend

  echo "running e2e tests"
  (
    cd frontend
    pnpm run test:e2e
  )
}

build_frontend() {
  echo "building frontend"

  (
    cd frontend
    pnpm install --frozen-lockfile --prefer-offline
    pnpm run build
  )

  echo "syncing frontend build artifacts for backend embed"
  rm -rf backend/internal/web/dist
  mkdir -p backend/internal/web/dist
  cp -R frontend/dist/. backend/internal/web/dist/
  printf '%s\n' "This file keeps the embedded dist directory in version control." > backend/internal/web/dist/.keep
}

build_backend() {
  target_os=${1:-$(go env GOOS)}
  target_arch=${2:-$(go env GOARCH)}
  root=$(pwd)
  output_path=${3:-"${root}/build/fusion"}

  case "$output_path" in
  /*) ;;
  *) output_path="${root}/${output_path#./}" ;;
  esac

  if [ ! -f backend/internal/web/dist/index.html ]; then
    echo "frontend build artifacts not found for embed"
    echo "run ./scripts.sh build-frontend before building backend"
    exit 1
  fi

  backend_version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)

  echo "building backend for OS: ${target_os}, Arch: ${target_arch}, Output: ${output_path}, Version: ${backend_version}"

  mkdir -p "$(dirname "$output_path")"
  (
    cd backend
    CGO_ENABLED=0 GOOS=${target_os} GOARCH=${target_arch} go build \
      -trimpath \
      -ldflags "-X main.version=${backend_version} -extldflags \"-static\"" \
      -o "$output_path" \
      ./cmd/fusion
  )
}

release() {
  echo "building release artifacts"
  rm -rf ./dist
  mkdir -p ./dist

  build_frontend

  platforms="linux/amd64 linux/arm64 linux/arm darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"

  for platform in $platforms; do
    os=${platform%/*}
    arch=${platform#*/}
    echo "--- building ${os}/${arch} ---"

    bin_name="fusion"
    if [ "$os" = "windows" ]; then
      bin_name="fusion.exe"
    fi

    build_backend "$os" "$arch" "./dist/${bin_name}"

    if [ "$os" = "linux" ]; then
      cp "./dist/${bin_name}" "./dist/fusion-linux-${arch}"
    fi

    archive="fusion_${os}_${arch}.zip"
    zip -j "./dist/${archive}" "./dist/${bin_name}" LICENSE* README* || \
      zip -j "./dist/${archive}" "./dist/${bin_name}"
    rm "./dist/${bin_name}"
  done

  (
    cd ./dist
    sha256sum ./*.zip ./fusion-linux-* > checksums.txt
  )

  echo "release artifacts:"
  ls -lh ./dist/
}

build() {
  test_backend
  build_frontend
  build_backend
}

usage() {
  cat <<'EOF'
Usage: ./scripts.sh <command>

Commands:
  test                     Run backend and frontend tests
  test-backend             Run backend tests
  test-frontend            Run frontend typecheck, tests, and i18n check
  test-e2e                 Build frontend and backend, then run browser e2e tests
  build-frontend           Build frontend bundle
  build-backend [os] [arch] [output]
                           Build backend binary
  build                    Run backend tests and build all
  release                  Build release archives and checksums
  dev-env <command>        Start or stop a manual test environment
                           (run ./scripts.sh dev-env for details)
EOF
}

case "${1:-}" in
"test")
  test_all
  ;;
"test-backend")
  test_backend
  ;;
"test-frontend")
  test_frontend
  ;;
"test-e2e")
  test_e2e
  ;;
"build-frontend")
  build_frontend
  ;;
"build-backend")
  build_backend "${2:-}" "${3:-}" "${4:-}"
  ;;
"build")
  build
  ;;
"release")
  release
  ;;
"dev-env")
  shift
  exec sh scripts/dev-env.sh "$@"
  ;;
*)
  usage
  exit 1
  ;;
esac
