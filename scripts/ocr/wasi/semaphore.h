#pragma once
#ifndef __wasi__
#error These headers are only for the single-threaded OCR reactor.
#endif
// Tesseract's common header includes this even when its thread users are omitted.
