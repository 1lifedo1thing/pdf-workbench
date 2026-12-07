"""Assemble the static site from the NSGo release and worker build."""

import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
from zipfile import ZIP_DEFLATED, ZIP_STORED, ZipFile


def hashed_name(name, data):
    path = Path(name)
    return f"{path.stem}.{hashlib.sha256(data).hexdigest()[:12]}{path.suffix}"


def write_hashed(directory, name, data):
    name = hashed_name(name, data)
    (directory / name).write_bytes(data)
    return name


def read_wasm_u32(data, offset):
    value = 0
    for shift in range(0, 32, 7):
        byte = data[offset]
        offset += 1
        value |= (byte & 0x7F) << shift
        if byte < 0x80:
            return value, offset
    raise ValueError("Invalid WASM section encoding")


def wasm_u32(value):
    data = bytearray()
    while value >= 0x80:
        data.append((value & 0x7F) | 0x80)
        value >>= 7
    data.append(value)
    return bytes(data)


def limit_pdfium_memory(data):
    # The browser enforces the module's declared maximum. Match the 256 MiB
    # limit applied by wazero in internal/preview.
    offset = 8
    while offset < len(data):
        section_id = data[offset]
        length, start = read_wasm_u32(data, offset + 1)
        end = start + length
        if section_id == 5:
            count, cursor = read_wasm_u32(data, start)
            if count != 1 or data[cursor] != 1:
                raise ValueError("Expected PDFium to define one bounded 32-bit WASM memory")
            initial, cursor = read_wasm_u32(data, cursor + 1)
            maximum, cursor = read_wasm_u32(data, cursor)
            maximum = min(maximum, 4096)
            if cursor != end or initial > maximum:
                raise ValueError("Invalid PDFium WASM memory limits")
            memory = b"\x01\x01" + wasm_u32(initial) + wasm_u32(maximum)
            return data[:offset + 1] + wasm_u32(len(memory)) + memory + data[end:]
        offset = end
    raise ValueError("PDFium WASM memory section is missing")


def worker_notices(modules):
    notices = [
        "PDF engine and preview third-party notices\n",
        "\nPDFium\n",
        Path("internal/preview/LICENSE-PDFIUM.txt").read_text(encoding="utf-8"),
        "\nPDF Workbench Sans SC (derived from Noto Sans CJK SC)\n",
        Path("internal/document/fonts/OFL-NotoSansSC.txt").read_text(encoding="utf-8"),
        "\nOCR engine and language models\n",
        Path("internal/ocr/assets/LICENSE-OCR.txt").read_text(encoding="utf-8"),
    ]
    for line in modules.read_text().splitlines():
        if not line:
            continue
        module, directory = line.split("\t", 1)
        licenses = (
            p for p in sorted(Path(directory).iterdir())
            if p.is_file() and p.name.upper().startswith(("LICENSE", "COPYING", "NOTICE", "PATENTS"))
        )
        for license_file in licenses:
            notices.append(f"\n{module} · {license_file.name}\n")
            notices.append(license_file.read_text(encoding="utf-8"))
    return "".join(notices)


def assemble(nsgo, staging, output):
    site = staging / "site"
    shutil.copytree("site", site)
    (site / ".nojekyll").touch()
    shutil.copyfile("LICENSE", site / "LICENSE.txt")
    shutil.copyfile("internal/catalog/tools.json", site / "docs/tools.json")
    shutil.copytree("testdata", site / "samples", ignore=shutil.ignore_patterns("*.md"))

    app = site / "app"
    shutil.copytree(nsgo, app, ignore=shutil.ignore_patterns("*.wasm.br", "*.wasm.gz"))
    config = json.loads((app / "nsgo.json").read_text())
    templates = Path("scripts/web")
    (site / "docs/engine-notices.txt").write_text(worker_notices(staging / "engine-modules"))

    def compress_wasm(name, quality):
        path = app / name
        subprocess.run(["brotli", "-q", str(quality), "-o", str(path) + ".br", str(path)], check=True)

    def package_wasm(target, data):
        name = write_hashed(app, target, data)
        compress_wasm(name, 6)
        return name

    # Spend more compression time on the UI module that blocks the first frame.
    compress_wasm(config["wasm"], 11)

    engine = package_wasm("pdf-engine.wasm", (staging / "engine.wasm").read_bytes())
    conversion = package_wasm("document-conversion.wasm", (staging / "conversion.wasm").read_bytes())
    preview = package_wasm("pdf-preview.wasm", (staging / "preview.wasm").read_bytes())
    pdfium = package_wasm("pdfium.wasm", limit_pdfium_memory((staging / "pdfium.wasm").read_bytes()))
    font = write_hashed(app, "document-font.ttf", Path("internal/document/fonts/WorkbenchSansSC-Regular.ttf").read_bytes())
    ocr_assets = Path("internal/ocr/assets")
    ocr = package_wasm("ocr.wasm", (ocr_assets / "ocr.wasm").read_bytes())
    eng = write_hashed(app, "ocr-eng.traineddata", (ocr_assets / "eng.traineddata").read_bytes())
    chi = write_hashed(app, "ocr-chi-sim.traineddata", (ocr_assets / "chi_sim.traineddata").read_bytes())
    resources_to_cache = (engine, conversion, preview, pdfium, font, ocr, eng, chi)
    resources = {
        "__WASM_EXEC__": config["exec"], "__ENGINE_WASM__": engine, "__CONVERSION_WASM__": conversion,
        "__PREVIEW_WASM__": preview, "__PDFIUM_WASM__": pdfium, "__DOCUMENT_FONT__": font,
        "__OCR_WASM__": ocr, "__OCR_ENG__": eng, "__OCR_CHI__": chi,
    }

    def render_script(name):
        data = (templates / name).read_text()
        for marker, value in resources.items():
            data = data.replace(marker, value)
        return write_hashed(app, name, data.encode())

    resources["__PDFIUM_HOST__"] = render_script("preview-pdfium.js")
    resources["__IMAGE_EXPORT__"] = render_script("image-export.js")
    resources["__OCR_HOST__"] = render_script("ocr-engine.js")
    resources["__PDF_WORKER__"] = render_script("pdf-worker.js")
    resources["__PREVIEW_WORKER__"] = render_script("preview-worker.js")
    boot = render_script("bootstrap.js")

    index = app / "index.html"
    html = index.read_text().replace("<html>", '<html lang="zh-CN">', 1)
    runtime = f'<script src="{config["exec"]}"></script>'
    if runtime not in html:
        raise ValueError("NSGo index has no WASM runtime script")
    # Match the NSGo loader's fetch mode so it can reuse the preload.
    html = html.replace(
        runtime,
        f'<link rel="preload" href="./{config["wasm"]}" as="fetch" type="application/wasm" crossorigin>\n'
        f'<link rel="modulepreload" href="./{config["loader"]}">\n'
        f'<script defer src="{config["exec"]}"></script>',
        1,
    )
    favicon = write_hashed(app, "brand-mark.png", (site / "brand-mark.png").read_bytes())
    html = html.replace(
        "</head>",
        f'<link rel="icon" type="image/png" sizes="16x16" href="./{favicon}">\n</head>',
        1,
    )
    marker = '<script type="module"'
    if marker not in html:
        raise ValueError("NSGo index has no module launcher")
    index.write_text(html.replace(marker, f'<script defer src="./{boot}"></script>\n{marker}', 1))

    shell = sorted(
        p.relative_to(app).as_posix() for p in app.rglob("*")
        if p.is_file() and p.name not in resources_to_cache and p.suffix not in (".br", ".gz")
    )
    offline = (templates / "offline.js").read_text().replace("__APP_SHELL__", json.dumps(shell))
    revision = hashlib.sha256(offline.encode())
    for name in shell:
        revision.update(hashlib.sha256((app / name).read_bytes()).digest())
    offline = offline.replace("__WORKER_WASM__", json.dumps(resources_to_cache))
    offline = offline.replace("__REVISION__", revision.hexdigest()[:12])
    (app / "offline.js").write_text(offline)

    ui_brotli = (app / (config["wasm"] + ".br")).stat().st_size
    # Measured baseline from the previous UI build.
    if ui_brotli > 4_656_233:
        raise ValueError(f"UI Brotli exceeds the previous 4.5 MiB build: {ui_brotli} bytes")
    for name in (config["wasm"], engine, conversion, preview, pdfium, ocr):
        raw, brotli = [(app / (name + suffix)).stat().st_size for suffix in ("", ".br")]
        print(f"{name}: {raw:,} B raw, {brotli:,} B Brotli")

    archive = staging / "pdf-workbench-web.zip"
    with ZipFile(archive, "w", ZIP_DEFLATED) as bundle:
        for path in sorted(site.rglob("*")):
            if path.is_file():
                codec = ZIP_STORED if path.suffix in (".br", ".gz") else ZIP_DEFLATED
                bundle.write(path, path.relative_to(site), compress_type=codec)

    published = output / "web"
    if published.exists():
        shutil.rmtree(published)
    shutil.move(site, published)
    shutil.move(archive, output / archive.name)


if __name__ == "__main__":
    assemble(*(Path(arg) for arg in sys.argv[1:]))
