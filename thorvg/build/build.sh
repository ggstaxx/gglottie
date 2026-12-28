#!/usr/bin/env bash
# Builds ThorVG for this package with zig, meson and ninja, which the
# flake's build shell has: nix develop .#build
#
#   build.sh                     ../thorvg.wasm, the module the package embeds
#   build.sh aarch64-linux-gnu.2.17 libthorvg.so
#                                a native library, for Options.Library, for a
#                                system zig names, such as x86_64-macos or
#                                x86_64-windows-gnu
set -euo pipefail

version=1.1.4
sha256=efd8162187992d2ab33851a6da1668f05e2b5e725b307b344d2c1bdff44d7b0d

here=$(cd "$(dirname "$0")" && pwd)
target=${1:-wasm32-wasi}
out=${2:-$here/../thorvg.wasm}
mkdir -p "$(dirname "$out")"
out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL -o "$work/thorvg.tar.gz" "https://github.com/thorvg/thorvg/archive/refs/tags/v$version.tar.gz"
echo "$sha256  $work/thorvg.tar.gz" | sha256sum -c --quiet -
tar -xzf "$work/thorvg.tar.gz" -C "$work"
cd "$work/thorvg-$version"

options=(
	-Dloaders=lottie,png,jpg,webp,ttf,otf -Dstatic=true -Dbindings=capi
	-Dextra=lottie_exp -Dfile=false -Dpartial=false -Dthreads=false
	-Ddefault_library=static
)
# Kept out of the output, where they would tell where it was built.
common=(-ffile-prefix-map="$work"=. -g0)

if [[ $target != wasm32-wasi ]]; then
	case $target in
	*-windows-*) system=windows ;;
	*-macos*) system=darwin ;;
	*) system=linux ;;
	esac
	cpu=${target%%-*}
	flags=(-target "$target")
	simd=true
	# The archive is linked into a shared library here, so the C API is to be
	# visible, which it is not made to be in an archive.
	sed -i 's/-DTVG_STATIC/-DTVG_BUILD/' src/meson.build
else
	system=wasi cpu=wasm32 simd=false
	flags=(
		-target "$target"
		-mcpu=generic+exception_handling+simd128+bulk_memory+sign_ext+nontrapping_fptoint
	)
	# JerryScript, which reads expressions, leaves its parser by longjmp.
	common+=(-mllvm -wasm-enable-sjlj -mllvm -wasm-use-legacy-eh=false)
fi

quoted() { printf "'%s', " "$@"; }
cat >"$work/cross.txt" <<EOF
[binaries]
c = ['zig', 'cc', $(quoted "${flags[@]}")]
cpp = ['zig', 'c++', $(quoted "${flags[@]}")]
ar = ['zig', 'ar']
ranlib = ['zig', 'ranlib']
strip = 'true'
[host_machine]
system = '$system'
cpu_family = '$cpu'
cpu = '$cpu'
endian = 'little'
[built-in options]
cpp_args = [$(quoted "${common[@]}")]
EOF
meson setup build --cross-file "$work/cross.txt" "${options[@]}" -Dsimd=$simd
ninja -C build

if [[ $target != wasm32-wasi ]]; then
	# The C API alone, which is marked as visible.
	whole=(-Wl,--whole-archive build/src/libthorvg-1.a -Wl,--no-whole-archive)
	[[ $system == darwin ]] && whole=(-Wl,-force_load,build/src/libthorvg-1.a)
	zig c++ "${flags[@]}" -O3 -s -shared -o "$out" "${whole[@]}"
	exit
fi

functions=(
	malloc free
	tvg_engine_init
	tvg_swcanvas_create tvg_swcanvas_set_target
	tvg_canvas_add tvg_canvas_update tvg_canvas_draw tvg_canvas_sync
	tvg_picture_load_data tvg_picture_set_size tvg_picture_get_size
	tvg_font_load_data
	tvg_lottie_animation_new tvg_animation_get_picture
	tvg_animation_set_frame tvg_animation_get_total_frame tvg_animation_get_duration
	tvg_lottie_animation_get_markers_cnt tvg_lottie_animation_get_marker_info
	tvg_lottie_animation_set_quality
)
zig cc "${flags[@]}" -O3 -c "$here/wasi.c" -o "$work/wasi.o"
# zig's stack is 16 MiB, which every animation would hold.
zig c++ "${flags[@]}" -O3 -s -mexec-model=reactor -o "$out" "$work/wasi.o" build/src/libthorvg-1.a \
	-Wl,--gc-sections -Wl,-z,stack-size=1048576 "${functions[@]/#/-Wl,--export=}"
