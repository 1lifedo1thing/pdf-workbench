# OCR distribution

The reactor is built with `scripts/build-ocr.sh` from Tesseract 5.5.1 and Leptonica 1.82.0. It accepts raw grayscale pixels and returns TSV word bounds. The English and Simplified Chinese models come from the `tessdata_fast` revision `923915d4ced2a7235221788285785a29c4a42d4a`.

Native builds embed the reactor and both models. Web builds place them beside the other offline resources and load the selected models only inside an OCR job.

Build with a wasm32 WASI Clang/LLVM toolchain and libc++. The binary in this directory was built with Clang 19 and the Debian wasm32 WASI sysroot. The build script takes the upstream source directories, a disposable build directory, and the output path. Its `OCR_CMAKE_TOOLCHAIN` and `OCR_CXX` overrides support toolchains installed outside a standard WASI SDK directory.

| Asset | SHA-256 |
| --- | --- |
| `ocr.wasm` | `bd7b7dea36ad8b2c0acf7de9b3a53ed6127cf95187775ac7fff3ff1e0da2fb0f` |
| `eng.traineddata` | `7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2` |
| `chi_sim.traineddata` | `486251aa9fd3e972b6b99ae100a0df3eba0fc54b5f8ab5acb696252fb773026a` |
