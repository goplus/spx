#!/bin/bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
. ../internal/macos_go_toolchain.sh
configure_macos_go_toolchain

buildctl() {
    go run -buildvcs=false ../../internal/cmd/buildctl "$@"
}

install_web=0
reuse_bridge=0
embed_runtime="${SPX_EMBED_RUNTIME:-1}"
for arg in "$@"; do
    case "$arg" in
        --web) install_web=1 ;;
        --reuse-bridge) reuse_bridge=1 ;;
        --embed-runtime) embed_runtime=1 ;;
        --no-embed-runtime) embed_runtime=0 ;;
        *) echo "Warning: ignoring unknown install.sh flag: $arg" >&2 ;;
    esac
done

SPX_BIN="$(buildctl env bin-dir | tr -d '\r')"
export SPX_BIN
mkdir -p "$SPX_BIN"

# go build -o treats an existing directory as a request to write inside it.
check_destination() {
    if [[ -L "$1" || ( -e "$1" && ! -f "$1" ) ]]; then
        echo "Refusing to replace non-regular file: $1" >&2
        exit 1
    fi
}

assets=internal/runtimeasset/assets
clean_assets() {
    find "$assets" -maxdepth 1 -type f ! -name placeholder.txt -delete
}

stage_runtime() {
    local version engine pack
    version="$(go run -buildvcs=false ../../.github/cmd/runtime-version | tr -d '\r')"
    engine="gdspxrt$version$goexe"
    pack="gdspxrt$version.pck"
    if [ ! -s "$SPX_BIN/$pack" ]; then
        buildctl engine download --runtime
    elif [ ! -s "$SPX_BIN/$engine" ]; then
        # Keep an existing pack, including one exported from local sources.
        buildctl engine download --runtime --skip-runtime-pack
    fi

    # Hash exactly the files that go:embed will read.
    cp "$SPX_BIN/$engine" "$SPX_BIN/$pack" "$bridge_src" "$assets/"
    go run -buildvcs=false ../../.github/cmd/runtime-manifest \
        "$engine=$assets/$engine" "$pack=$assets/$pack" "$bridge=$assets/$bridge" > "$assets/manifest.json"
}

goexe="$(go env GOEXE | tr -d '\r')"
cli="$SPX_BIN/$(cat appname.txt)$goexe"
check_destination "$cli"
if [ "$reuse_bridge" -eq 1 ]; then
    bridge="$(cd ../ispxnative && ./build.sh --name)"
    bridge_src="$SPX_BIN/$bridge"
else
    bridge="$(cd ../ispxnative && ./build.sh)"
    bridge_src="../ispxnative/$bridge"
fi
check_destination "$SPX_BIN/$bridge"
if [ "$install_web" -eq 1 ]; then
    buildctl runtime build-wasm
fi

clean_assets
case "$embed_runtime" in
    1|true|TRUE|yes|YES|on|ON)
        trap clean_assets EXIT
        stage_runtime
        ;;
esac

build_flags=(-o "$cli")
if [ "$goexe" = .exe ]; then
    build_flags+=("-ldflags=-extldflags=-Wl,--allow-multiple-definition")
fi
go build "${build_flags[@]}" .
if [ "$reuse_bridge" -eq 0 ]; then
    cp "$bridge_src" "$SPX_BIN/"
fi
