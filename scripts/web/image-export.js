const maxImageArchive = 256 * 1024 * 1024;

function imageExportError(code) {
  return Object.assign(new Error(code), { code });
}

async function exportPDFImages(pdf, inputs, options) {
  if (inputs.length !== 1 || !options || !["png", "jpeg"].includes(options.Kind) || ![72, 150, 300].includes(options.DPI)) {
    throw imageExportError("invalidOptions");
  }
  const count = pdf.open(inputs[0]);
  if (count < 1) throw imageExportError("invalidPDF");
  if (count >= 65535) throw imageExportError("imageTooLarge");

  const kind = options.Kind;
  const suffix = kind === "jpeg" ? "jpg" : "png";
  const digits = Math.max(3, String(count).length);
  const nameFor = (page) => `page-${String(page).padStart(digits, "0")}.${suffix}`;
  const render = async (page) => (await pdf.render(page, { dpi: options.DPI, kind, quality: 0.90 })).image;
  let result, name, mime;
  if (count === 1) {
    result = await render(1);
    name = nameFor(1);
    mime = "image/" + kind;
  } else {
    const archive = new ImageArchive();
    for (let page = 1; page <= count; page++) {
      archive.add(nameFor(page), await render(page));
    }
    result = archive.finish();
    name = "pages.zip";
    mime = "application/zip";
  }
  return { result, name, mime, originalUsed: false, originalBytes: 0, outputBytes: 0 };
}

const crcTable = Uint32Array.from({ length: 256 }, (_, byte) => {
  for (let i = 0; i < 8; i++) byte = (byte >>> 1) ^ ((byte & 1) ? 0xedb88320 : 0);
  return byte;
});

function imageCRC32(data) {
  let value = 0xffffffff;
  for (let i = 0; i < data.length; i++) value = (value >>> 8) ^ crcTable[(value ^ data[i]) & 255];
  return (value ^ 0xffffffff) >>> 0;
}

// The images are already compressed. Use ZIP Store entries so each page can
// be encoded and released before PDFium renders the next one.
class ImageArchive {
  entries = [];
  offset = 0;
  names = new TextEncoder();

  add(name, data) {
    const filename = this.names.encode(name);
    const bytes = new Uint8Array(data);
    const entry = { filename, bytes, offset: this.offset, crc: imageCRC32(bytes) };
    this.offset += 30 + filename.length + bytes.length;
    if (this.offset > maxImageArchive) throw imageExportError("imageTooLarge");
    this.entries.push(entry);
  }

  finish() {
    const directorySize = this.entries.reduce((size, { filename }) => size + 46 + filename.length, 0);
    const output = new Uint8Array(this.offset + directorySize + 22);
    const view = new DataView(output.buffer);
    const u16 = (at, value) => view.setUint16(at, value, true);
    const u32 = (at, value) => view.setUint32(at, value, true);
    const writeFileInfo = (at, entry) => {
      // DOS date 1980-01-01, extended headers omitted.
      u16(at, 0x0021);
      u32(at + 2, entry.crc);
      u32(at + 6, entry.bytes.length);
      u32(at + 10, entry.bytes.length);
      u16(at + 14, entry.filename.length);
    };

    let directory = this.offset;
    for (const entry of this.entries) {
      const at = entry.offset;
      u32(at, 0x04034b50);
      u16(at + 4, 20);
      writeFileInfo(at + 12, entry);
      output.set(entry.filename, at + 30);
      output.set(entry.bytes, at + 30 + entry.filename.length);

      u32(directory, 0x02014b50);
      u16(directory + 4, 20);
      u16(directory + 6, 20);
      writeFileInfo(directory + 14, entry);
      u32(directory + 42, at);
      output.set(entry.filename, directory + 46);
      directory += 46 + entry.filename.length;
    }

    u32(directory, 0x06054b50);
    u16(directory + 8, this.entries.length);
    u16(directory + 10, this.entries.length);
    u32(directory + 12, directorySize);
    u32(directory + 16, this.offset);
    return output.buffer;
  }
}


function extractPDFText(pdf, inputs, index) {
  if (inputs.length !== 1) throw imageExportError("invalidOptions");
  const count = pdf.open(inputs[0]);
  if (count < 1) throw imageExportError("invalidPDF");
  const pages = [];
  let hasText = false;
  let length = 0;
  for (let page = 1; page <= count; page++) {
    const text = pdf.text(page);
    hasText ||= text.trim().length !== 0;
    pages.push(text);
    length += text.length;
    if (length > 16 * 1024 * 1024) throw imageExportError("imageTooLarge");
  }
  if (!hasText) throw imageExportError("noText");
  const content = index ? JSON.stringify(pages) : pages.join("\n\f\n");
  const result = new TextEncoder().encode(content).buffer;
  return { result, name: index ? "result.json" : "text.txt", mime: index ? "application/json" : "text/plain;charset=utf-8",
    originalUsed: false, originalBytes: 0, outputBytes: 0 };
}
