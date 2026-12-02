async function initializePDFOCR(wasm, language, eng, chi) {
  let core;
  const view = () => new DataView(core.memory.buffer);
  const missing = () => 8; // EBADF
  const wasi = {
    args_get: () => 0,
    args_sizes_get(count, bytes) {
      view().setUint32(count, 0, true);
      view().setUint32(bytes, 0, true);
      return 0;
    },
    environ_get: () => 0,
    environ_sizes_get(count, bytes) {
      view().setUint32(count, 0, true);
      view().setUint32(bytes, 0, true);
      return 0;
    },
    clock_time_get(clock, _precision, result) {
      if (clock !== 0 && clock !== 1) return 28;
      const ms = clock === 0 ? Date.now() : performance.now();
      view().setBigUint64(result, BigInt(Math.trunc(ms * 1000)) * 1000n, true);
      return 0;
    },
    fd_write(fd, iovs, count, written) {
      if (fd !== 1 && fd !== 2) return 8;
      let size = 0;
      const memory = view();
      for (let i = 0; i < count; i++) size += memory.getUint32(iovs + 8 * i + 4, true);
      memory.setUint32(written, size, true);
      return 0;
    },
    fd_fdstat_get(fd, result) {
      if (fd > 2) return 8;
      new Uint8Array(core.memory.buffer, result, 24).fill(0);
      view().setUint8(result, 2); // Character device.
      return 0;
    },
    fd_close: missing,
    fd_fdstat_set_flags: missing,
    fd_read: missing,
    fd_seek: missing,
    fd_prestat_get: missing,
    fd_prestat_dir_name: missing,
    fd_filestat_get: missing,
    path_open: missing,
    path_create_directory: missing,
    path_remove_directory: missing,
    path_unlink_file: missing,
    path_filestat_get: missing,
    proc_exit(code) { throw new Error(`OCR module exited (${code})`); },
  };
  const result = wasm.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
    ? await WebAssembly.instantiateStreaming(wasm, { wasi_snapshot_preview1: wasi })
    : await WebAssembly.instantiate(await wasm.arrayBuffer(), { wasi_snapshot_preview1: wasi });
  core = result.instance.exports;
  core._initialize();
  const allocate = (size) => {
    const ptr = core.malloc(size);
    if (!ptr) throw new Error("OCR memory limit exceeded");
    return ptr;
  };
  const input = (ptr, size) => new Uint8Array(core.memory.buffer, ptr, size);
  const store = (data) => {
    if (!data) return 0;
    const ptr = allocate(data.byteLength);
    input(ptr, data.byteLength).set(new Uint8Array(data));
    return ptr;
  };
  const engPtr = store(eng);
  const chiPtr = store(chi);
  try {
    const id = language === "eng" ? 1 : language === "chi_sim" ? 2 : 0;
    if (core.ocr_init(id, engPtr, eng?.byteLength ?? 0, chiPtr, chi?.byteLength ?? 0)) {
      throw new Error("OCR model could not be loaded");
    }
  } finally {
    if (engPtr) core.free(engPtr);
    if (chiPtr) core.free(chiPtr);
  }
  return {
    allocate, input, free: core.free,
    recognize(ptr, width, height, dpi) {
      const result = core.ocr_recognize(ptr, width, height, dpi);
      if (!result) throw new Error("OCR could not recognize the page");
      const size = core.ocr_result_size();
      if (size > 16 * 1024 * 1024) throw new Error("OCR page result is too large");
      return new TextDecoder().decode(input(result, size));
    },
  };
}
