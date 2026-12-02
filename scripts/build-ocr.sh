#!/usr/bin/env bash
# Build the single-threaded OCR reactor from Tesseract 5.5.1 and Leptonica 1.82.0.
set -euo pipefail
if [[ $# != 4 ]]; then
  echo "Usage: $0 LEPTONICA_SOURCE TESSERACT_SOURCE BUILD_DIRECTORY OUTPUT_WASM" >&2
  exit 2
fi
lept=$(realpath "$1")
tess=$(realpath "$2")
mkdir -p "$3"
build=$(realpath "$3")
output=$(realpath -m "$4")
bridge=$(dirname "$(realpath "$0")")/ocr/bridge.cc
jobs=${OCR_BUILD_JOBS:-4}
toolchain=${OCR_CMAKE_TOOLCHAIN:-"${WASI_SDK_PATH:-/opt/wasi-sdk}/share/cmake/wasi-sdk.cmake"}
cxx=${OCR_CXX:-"${WASI_SDK_PATH:-/opt/wasi-sdk}/bin/clang++"}

cmake -S "$lept" -B "$build/leptonica" -DCMAKE_TOOLCHAIN_FILE="$toolchain" \
  -DCMAKE_INSTALL_PREFIX="$build/install" -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_C_FLAGS="-D_WASI_EMULATED_PROCESS_CLOCKS -include $(dirname "$bridge")/wasi_compat.h" \
  -DBUILD_SHARED_LIBS=OFF -DBUILD_PROG=OFF -DSW_BUILD=OFF \
  -DCMAKE_DISABLE_FIND_PACKAGE_PkgConfig=ON -DCMAKE_DISABLE_FIND_PACKAGE_ZLIB=ON \
  -DCMAKE_DISABLE_FIND_PACKAGE_PNG=ON -DCMAKE_DISABLE_FIND_PACKAGE_GIF=ON \
  -DCMAKE_DISABLE_FIND_PACKAGE_JPEG=ON -DCMAKE_DISABLE_FIND_PACKAGE_TIFF=ON
cmake --build "$build/leptonica" --parallel "$jobs"
cmake --install "$build/leptonica"

python3 -B "$(dirname "$bridge")/prepare.py" "$tess" "$build/tesseract-source"
tess="$build/tesseract-source"
cmake -S "$tess" -B "$build/tesseract-reactor" -DCMAKE_TOOLCHAIN_FILE="$toolchain" \
  -DCMAKE_PREFIX_PATH="$build/install" -DCMAKE_INSTALL_PREFIX="$build/install" \
  -DCMAKE_BUILD_TYPE=Release -DCMAKE_CXX_FLAGS="-fno-exceptions -D_WASI_EMULATED_PROCESS_CLOCKS -I$(dirname "$bridge")/wasi -include $(dirname "$bridge")/wasi/single_thread.h -include $(dirname "$bridge")/wasi/no_filesystem.h" \
  -DBUILD_SHARED_LIBS=OFF -DBUILD_TRAINING_TOOLS=OFF -DBUILD_TESTS=OFF \
  -DGRAPHICS_DISABLED=ON -DDISABLED_LEGACY_ENGINE=ON -DOPENMP_BUILD=OFF -DSW_BUILD=OFF \
  -DDISABLE_TIFF=ON -DDISABLE_ARCHIVE=ON -DDISABLE_CURL=ON -DENABLE_NATIVE=OFF \
  -DLEPT_TIFF_RESULT=1
cmake --build "$build/tesseract-reactor" --target libtesseract --parallel "$jobs"

leptlib=$(find "$build/install" -name libleptonica.a -print -quit)
tesslib=$(find "$build/tesseract-reactor" -name libtesseract.a -print -quit)
test -n "$leptlib" && test -n "$tesslib"
"$cxx" -O3 -std=c++20 -fno-exceptions -mexec-model=reactor \
  -I "$tess/include" -I "$build/tesseract-reactor/include" "$bridge" "$tesslib" "$leptlib" \
  -lwasi-emulated-process-clocks \
  -Wl,--export=ocr_init,--export=ocr_recognize,--export=ocr_result_size \
  -Wl,--export=malloc,--export=free,--strip-all,--max-memory=268435456 -o "$output"
