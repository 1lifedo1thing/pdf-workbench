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
    notices = ["PDF engine third-party notices\n"]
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

    engine_data = (staging / "engine.wasm").read_bytes()
    engine = write_hashed(app, "pdf-engine.wasm", engine_data)
    subprocess.run(["brotli", "-q", "6", "-o", str(app / (engine + ".br")), str(app / engine)], check=True)
    (app / (engine + ".gz")).write_bytes(gzip.compress(engine_data, compresslevel=6, mtime=0))

    worker_data = (templates / "pdf-worker.js").read_text().replace("__WASM_EXEC__", config["exec"])
    worker = write_hashed(app, "pdf-worker.js", worker_data.replace("__ENGINE_WASM__", engine).encode())
    boot_data = (templates / "bootstrap.js").read_text().replace("__PDF_WORKER__", worker)
    boot = write_hashed(app, "pdf-app.js", boot_data.replace("__ENGINE_WASM__", engine).encode())

    index = app / "index.html"
    html = index.read_text().replace("<html>", '<html lang="zh-CN">', 1)
    marker = '<script type="module"'
    if marker not in html:
        raise ValueError("NSGo index has no module launcher")
    index.write_text(html.replace(marker, f'<script src="./{boot}"></script>\n{marker}', 1))

    shell = sorted(
        p.relative_to(app).as_posix() for p in app.rglob("*")
        if p.is_file() and p.name != engine and p.suffix not in (".br", ".gz")
    )
    offline = (templates / "offline.js").read_text().replace("__APP_SHELL__", json.dumps(shell))
    revision = hashlib.sha256(offline.encode())
    for name in shell:
        revision.update(hashlib.sha256((app / name).read_bytes()).digest())
    offline = offline.replace("__ENGINE_WASM__", engine).replace("__REVISION__", revision.hexdigest()[:12])
    (app / "offline.js").write_text(offline)

    ui_brotli = (app / (config["wasm"] + ".br")).stat().st_size
    # Measured baseline from the previous UI build.
    if ui_brotli > 4_656_233:
        raise ValueError(f"UI Brotli exceeds the previous 4.5 MiB build: {ui_brotli} bytes")
    for name in (config["wasm"], engine):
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
