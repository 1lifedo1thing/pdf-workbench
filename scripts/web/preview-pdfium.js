// Host for the PDFium WASI module shipped by go-pdfium. Serve random-access
// reads from the transferred file buffer without exposing a filesystem.
async function browserPDFium(module, { useCanvas = true } = {}) {
  let canvas, context;
  if (useCanvas) {
    canvas = new OffscreenCanvas(1, 1);
    context = canvas.getContext("2d");
    if (!context || typeof canvas.convertToBlob !== "function") throw new Error("Missing Worker canvas");
    if ((await canvas.convertToBlob({ type: "image/jpeg" })).type !== "image/jpeg") {
      throw new Error("Missing Worker JPEG encoder");
    }
  }

  let pdf;
  let source;
  let access;
  let document;
  let needsForm;
  let form;
  let formInfo;
  let pages;

  const memory = () => new DataView(pdf.memory.buffer);
  const noFile = () => 8; // WASI EBADF
  const inactive = () => 0;
  const wasi = {
    fd_close: noFile,
    fd_fdstat_get: noFile,
    fd_fdstat_set_flags: noFile,
    fd_filestat_get: noFile,
    fd_filestat_set_size: noFile,
    fd_prestat_dir_name: noFile,
    fd_prestat_get: noFile,
    fd_read: noFile,
    fd_readdir: noFile,
    fd_seek: noFile,
    fd_sync: noFile,
    fd_write: noFile,
    path_filestat_get: noFile,
    path_open: noFile,
    path_remove_directory: noFile,
    path_unlink_file: noFile,
    environ_get: inactive,
    environ_sizes_get(count, size) {
      const view = memory();
      view.setUint32(count, 0, true);
      view.setUint32(size, 0, true);
      return 0;
    },
    clock_time_get(clock, _precision, result) {
      if (clock !== 0 && clock !== 1) return 28; // WASI EINVAL
      const milliseconds = clock === 0 ? Date.now() : performance.now();
      memory().setBigUint64(result, BigInt(Math.trunc(milliseconds * 1000)) * 1000n, true);
      return 0;
    },
    proc_exit(code) { throw new Error(`PDFium exited (${code})`); },
  };
  const env = {
    emscripten_notify_memory_growth: inactive,
    FPDF_FILEACCESS_CB(_param, position, destination, size) {
      position >>>= 0;
      destination >>>= 0;
      size >>>= 0;
      if (position + size > source.byteLength || destination + size > pdf.memory.buffer.byteLength) return 0;
      new Uint8Array(pdf.memory.buffer, destination, size).set(source.subarray(position, position + size));
      return 1;
    },
    // Static preview needs neither interactive form events nor file writes.
    FPDF_FILEWRITE_CB: inactive,
    FPDF_FORMFILLINFO_Release_CB: inactive,
    FPDF_FORMFILLINFO_FFI_Invalidate_CB: inactive,
    FPDF_FORMFILLINFO_FFI_OutputSelectedRect_CB: inactive,
    FPDF_FORMFILLINFO_FFI_SetCursor_CB: inactive,
    FPDF_FORMFILLINFO_FFI_SetTimer_CB: inactive,
    FPDF_FORMFILLINFO_FFI_KillTimer_CB: inactive,
    FPDF_FORMFILLINFO_FFI_GetLocalTime_CB: inactive,
    FPDF_FORMFILLINFO_FFI_OnChange_CB: inactive,
    FPDF_FORMFILLINFO_FFI_GetPage_CB: inactive,
    FPDF_FORMFILLINFO_FFI_GetCurrentPage_CB: inactive,
    FPDF_FORMFILLINFO_FFI_GetRotation_CB: inactive,
    FPDF_FORMFILLINFO_FFI_ExecuteNamedAction_CB: inactive,
    FPDF_FORMFILLINFO_FFI_SetTextFieldFocus_CB: inactive,
    FPDF_FORMFILLINFO_FFI_DoURIAction_CB: inactive,
    FPDF_FORMFILLINFO_FFI_DoGoToAction_CB: inactive,
    FSDK_SetTimeFunction_CB: () => BigInt(Math.floor(Date.now() / 1000)),
    FSDK_SetLocaltimeFunction_CB: inactive,
    IFSDK_PAUSE_NeedToPauseNow_CB: inactive,
    UNSUPPORT_INFO_HANDLER_CB: inactive,
    FX_DOWNLOADHINTS_ADD_SEGMENT_CB: inactive,
    FX_FILEAVAIL_IS_DATA_AVAILABLE_CB: inactive,
  };

  pdf = (await WebAssembly.instantiate(module, { wasi_snapshot_preview1: wasi, env })).exports;
  pdf._initialize();
  pdf.FPDF_InitLibrary();

  function renderBitmap(number, { side, dpi }, consume) {
    if (!Number.isInteger(number) || number < 1 || number > pages) throw new Error("Page out of range");
    const page = pdf.FPDF_LoadPage(document, number - 1);
    if (!page) throw new Error("Could not open PDF page");
    let bitmap, pageWidth, pageHeight;
    try {
      pageWidth = pdf.FPDF_GetPageWidth(page);
      pageHeight = pdf.FPDF_GetPageHeight(page);
      if (!(pageWidth > 0 && pageHeight > 0 && Number.isFinite(pageWidth + pageHeight))) {
        throw new Error("Invalid PDF page dimensions");
      }
      const scale = dpi ? dpi / 72 : Math.min(Math.max(1, side), 1280) / Math.max(pageWidth, pageHeight);
      const width = Math.max(1, Math.ceil(scale * pageWidth));
      const height = Math.max(1, Math.ceil(scale * pageHeight));
      if (width > 12000 || height > 12000 || width * height > 24000000) {
        throw Object.assign(new Error("Image exceeds the render limit"), { code: "imageTooLarge" });
      }
      if (needsForm && !form) {
        formInfo = pdf.FPDF_FORMFILLINFO_Create();
        if (!formInfo) throw new Error("Could not allocate PDF form info");
        form = pdf.FPDFDOC_InitFormFillEnvironment(document, formInfo);
        if (!form) {
          pdf.free(formInfo);
          formInfo = undefined;
          throw new Error("Could not open PDF form");
        }
      }
      const transparent = pdf.FPDFPage_HasTransparency(page);
      bitmap = pdf.FPDFBitmap_Create(width, height, 1);
      if (!bitmap) throw new Error("Could not allocate PDF bitmap");
      const flags = 0x01 | 0x10; // Annotations and RGBA byte order.
      pdf.FPDFBitmap_FillRect(bitmap, 0, 0, width, height, transparent ? 0 : 0xffffffff);
      pdf.FPDF_RenderPageBitmap(bitmap, page, 0, 0, width, height, 0, flags);
      if (form) {
        pdf.FORM_OnAfterLoadPage(page, form);
        try {
          pdf.FPDF_FFLDraw(form, bitmap, page, 0, 0, width, height, 0, flags);
        } finally {
          pdf.FORM_OnBeforeClosePage(page, form);
        }
      }
      const pointer = pdf.FPDFBitmap_GetBuffer(bitmap);
      const pixels = new Uint8ClampedArray(pdf.memory.buffer, pointer, 4 * width * height);
      return consume(pixels, width, height, transparent, pageWidth, pageHeight);
    } finally {
      if (bitmap) pdf.FPDFBitmap_Destroy(bitmap);
      pdf.FPDF_ClosePage(page);
    }
  }

  function close() {
    if (form) pdf.FPDFDOC_ExitFormFillEnvironment(form);
    if (formInfo) pdf.free(formInfo);
    if (document) pdf.FPDF_CloseDocument(document);
    if (access) pdf.free(access);
    source = access = document = form = formInfo = undefined;
    pages = 0;
    needsForm = false;
  }

  return {
    open(input) {
      close();
      if (input.byteLength === 0 || input.byteLength > 0xffffffff) return 0;
      source = new Uint8Array(input);
      access = pdf.FPDF_FILEACCESS_Create(source.byteLength, 0);
      if (!access) throw new Error("Could not allocate PDF file access");
      document = pdf.FPDF_LoadCustomDocument(access, 0);
      if (!document || pdf.FPDF_GetSecurityHandlerRevision(document) !== -1) {
        close();
        return 0;
      }
      pages = pdf.FPDF_GetPageCount(document);
      needsForm = pages > 0 && pdf.FPDF_GetFormType(document) !== 0;
      return pages;
    },
    close,

    text(number) {
      const page = pdf.FPDF_LoadPage(document, number - 1);
      if (!page) throw new Error("Could not open PDF page");
      let textPage, ptr;
      try {
        textPage = pdf.FPDFText_LoadPage(page);
        if (!textPage) throw new Error("Could not open page text");
        const count = pdf.FPDFText_CountChars(textPage);
        if (count <= 0) return "";
        if (count > 2000000) throw Object.assign(new Error("Page text is too large"), { code: "imageTooLarge" });
        ptr = pdf.malloc((count + 1) * 2);
        if (!ptr) throw new Error("Could not allocate page text");
        const written = pdf.FPDFText_GetText(textPage, 0, count, ptr);
        return new TextDecoder("utf-16le").decode(new Uint8Array(pdf.memory.buffer, ptr, Math.max(0, written - 1) * 2)).replaceAll("\r\n", "\n");
      } finally {
        if (ptr) pdf.free(ptr);
        if (textPage) pdf.FPDFText_ClosePage(textPage);
        pdf.FPDF_ClosePage(page);
      }
    },

    textBoxes(number) {
      const page = pdf.FPDF_LoadPage(document, number - 1);
      if (!page) throw new Error("Could not open PDF page");
      let textPage, ptr;
      try {
        textPage = pdf.FPDFText_LoadPage(page);
        if (!textPage) throw new Error("Could not open page text");
        const count = pdf.FPDFText_CountChars(textPage);
        if (count <= 0) return "[]";
        if (count > 200000) throw Object.assign(new Error("Page text is too large"), { code: "documentTooLarge" });
        ptr = pdf.malloc(32);
        if (!ptr) throw new Error("Could not allocate text geometry");
        const device = 1000000, sample = 256;
        function point(x, y) {
          if (!pdf.FPDF_PageToDevice(page, 0, 0, device, device, 0, x, y, ptr, ptr + 4)) {
            throw new Error("Could not map PDF coordinates");
          }
          const view = memory();
          return [view.getInt32(ptr, true) / device, view.getInt32(ptr + 4, true) / device];
        }
        const [x0, y0] = point(0, 0), [xx, xy] = point(sample, 0), [yx, yy] = point(0, sample);
        const xAt = (x, y) => x0 + (x * (xx - x0) + y * (yx - x0)) / sample;
        const yAt = (x, y) => y0 + (x * (xy - y0) + y * (yy - y0)) / sample;
        const boxes = [];
        let WordStart = false;
        for (let i = 0; i < count; i++) {
          const code = pdf.FPDFText_GetUnicode(textPage, i);
          if (!code || code === 0xfffd || code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff)) continue;
          const Text = String.fromCodePoint(code);
          if (/\p{White_Space}/u.test(Text)) {
            WordStart = true;
            continue;
          }
          if (/\p{Cc}/u.test(Text)) continue;
          if (!pdf.FPDFText_GetCharBox(textPage, i, ptr, ptr + 8, ptr + 16, ptr + 24)) continue;
          const view = memory();
          const left = view.getFloat64(ptr, true), right = view.getFloat64(ptr + 8, true);
          const bottom = view.getFloat64(ptr + 16, true), top = view.getFloat64(ptr + 24, true);
          const x1 = xAt(left, top), x2 = xAt(right, bottom), y1 = yAt(left, top), y2 = yAt(right, bottom);
          if (x1 !== x2 && y1 !== y2) {
            boxes.push({ Text, Left: Math.min(x1, x2), Top: Math.min(y1, y2), Right: Math.max(x1, x2), Bottom: Math.max(y1, y2), WordStart });
            WordStart = false;
          }
        }
        return JSON.stringify(boxes);
      } finally {
        if (ptr) pdf.free(ptr);
        if (textPage) pdf.FPDFText_ClosePage(textPage);
        pdf.FPDF_ClosePage(page);
      }
    },

    pageSize(number) {
      const page = pdf.FPDF_LoadPage(document, number - 1);
      if (!page) throw new Error("Could not open PDF page");
      try {
        return { width: pdf.FPDF_GetPageWidth(page), height: pdf.FPDF_GetPageHeight(page) };
      } finally {
        pdf.FPDF_ClosePage(page);
      }
    },

    pixels(number, dpi, receive) {
      renderBitmap(number, { dpi }, receive);
    },

    async render(number, { side, dpi, kind = "jpeg", quality = 0.82 }) {
      const geometry = renderBitmap(number, { side, dpi }, (pixels, width, height, transparent, pageWidth, pageHeight) => {
        canvas.width = width;
        canvas.height = height;
        context.putImageData(new ImageData(pixels, width, height), 0, 0);
        if (transparent) {
          context.globalCompositeOperation = "destination-over";
          context.fillStyle = "#fff";
          context.fillRect(0, 0, width, height);
        }
        return { width: pageWidth, height: pageHeight };
      });
      const mime = "image/" + kind;
      const blob = await canvas.convertToBlob({ type: mime, quality });
      if (blob.type !== mime) throw new Error("Worker canvas did not encode " + mime);
      return { image: await blob.arrayBuffer(), ...geometry };
    },
  };
}
