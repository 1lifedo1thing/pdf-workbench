#ifndef PDFWORKBENCH_OCR_WASI_COMPAT_H
#define PDFWORKBENCH_OCR_WASI_COMPAT_H
#if defined(__wasi__)
// Leptonica's directory helper declares this POSIX function on other targets.
// The OCR reactor does not expose a filesystem.
char *realpath(const char *path, char *resolved);
int mkstemp(char *pattern);
#endif
#endif
