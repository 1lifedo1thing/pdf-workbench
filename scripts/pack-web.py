"""Assemble the static site from the NSGo release and worker build."""

import gzip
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


def worker_notices(modules):
    notices = [
        "PDF engine and preview third-party notices\n",
        "\nPDFium\n",
        Path("internal/preview/LICENSE-PDFIUM.txt").read_text(encoding="utf-8"),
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
    shutil.copytree(nsgo, app)
    config = json.loads((app / "nsgo.json").read_text())
    templates = Path("scripts/web")
    (site / "docs/engine-notices.txt").write_text(worker_notices(staging / "engine-modules"))

    def package_wasm(filename, target):
        data = (staging / filename).read_bytes()
        name = write_hashed(app, target, data)
        subprocess.run(["brotli", "-q", "6", "-o", str(app / (name + ".br")), str(app / name)], check=True)
        (app / (name + ".gz")).write_bytes(gzip.compress(data, compresslevel=6, mtime=0))
        return name

    engine = package_wasm("engine.wasm", "pdf-engine.wasm")
    preview = package_wasm("preview.wasm", "pdf-preview.wasm")
    resources = {"__WASM_EXEC__": config["exec"], "__ENGINE_WASM__": engine, "__PREVIEW_WASM__": preview}

    def render_script(name):
        data = (templates / name).read_text()
        for marker, value in resources.items():
            data = data.replace(marker, value)
        return write_hashed(app, name, data.encode())

    resources["__PDF_WORKER__"] = render_script("pdf-worker.js")
    resources["__PREVIEW_WORKER__"] = render_script("preview-worker.js")
    boot = render_script("bootstrap.js")

    index = app / "index.html"
    html = index.read_text().replace("<html>", '<html lang="zh-CN">', 1)
    favicon = write_hashed(app, "brand-mark.svg", (site / "brand-mark.svg").read_bytes())
    html = html.replace(
        "</head>",
        f'<link rel="icon" type="image/svg+xml" sizes="any" href="./{favicon}">\n</head>',
        1,
    )
    marker = '<script type="module"'
    if marker not in html:
        raise ValueError("NSGo index has no module launcher")
    index.write_text(html.replace(marker, f'<script src="./{boot}"></script>\n{marker}', 1))

    shell = sorted(
        p.relative_to(app).as_posix() for p in app.rglob("*")
        if p.is_file() and p.name not in (engine, preview) and p.suffix not in (".br", ".gz")
    )
    offline = (templates / "offline.js").read_text().replace("__APP_SHELL__", json.dumps(shell))
    revision = hashlib.sha256(offline.encode())
    for name in shell:
        revision.update(hashlib.sha256((app / name).read_bytes()).digest())
    offline = offline.replace("__WORKER_WASM__", json.dumps([engine, preview]))
    offline = offline.replace("__REVISION__", revision.hexdigest()[:12])
    (app / "offline.js").write_text(offline)

    ui_brotli = (app / (config["wasm"] + ".br")).stat().st_size
    # Measured baseline from the previous UI build.
    if ui_brotli > 4_656_233:
        raise ValueError(f"UI Brotli exceeds the previous 4.5 MiB build: {ui_brotli} bytes")
    for name in (config["wasm"], engine, preview):
        sizes = [(app / (name + suffix)).stat().st_size for suffix in ("", ".br", ".gz")]
        print(f"{name}: {sizes[0]:,} B raw, {sizes[1]:,} B Brotli, {sizes[2]:,} B gzip")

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
