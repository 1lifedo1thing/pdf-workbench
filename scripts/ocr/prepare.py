"""Remove filesystem discovery from the sandboxed Tesseract reactor."""

from pathlib import Path
import shutil
import sys


source, destination = map(Path, sys.argv[1:])
shutil.copytree(source, destination, dirs_exist_ok=True)
patches = [
    ("src/ccutil/ccutil.cpp", "  // Ignore TESSDATA_PREFIX", "\n  if (!argv0.empty())"),
    ("src/api/baseapi.cpp", "  for (const auto& entry :", "\n}\n\nTessBaseAPI::TessBaseAPI()"),
]
for relative, start, end in patches:
    path = destination / relative
    text = path.read_text()
    first = text.index(start)
    last = text.index(end, first)
    path.write_text(text[:first] + "#ifndef __wasi__\n" + text[first:last].rstrip() + "\n#endif\n" + text[last:])

build_file = destination / "CMakeLists.txt"
text = build_file.read_text()
line = "  src/viewer/*.cpp\n"
if text.count(line) != 1:
    raise ValueError("Unexpected Tesseract source list")
build_file.write_text(text.replace(line, ""))
