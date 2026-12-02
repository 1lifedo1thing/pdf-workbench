#pragma once
#include <filesystem>
#include <fstream>
#include <istream>
#include <string>

#if defined(_LIBCPP_HAS_NO_FILESYSTEM) || (defined(_LIBCPP_HAS_FILESYSTEM) && !_LIBCPP_HAS_FILESYSTEM)
// This host exposes neither directories nor regular files. These unavailable
// input-only APIs are referenced by upstream training and file-based helpers.
// OCR itself uses TessBaseAPI's in-memory FileReader and SetImage.
_LIBCPP_BEGIN_NAMESPACE_STD
template <class Char, class Traits>
class basic_ifstream : public basic_istream<Char, Traits> {
 public:
  template <class Path>
  explicit basic_ifstream(const Path &, ios_base::openmode = ios_base::in)
      : basic_istream<Char, Traits>(nullptr) {}
  bool is_open() const { return false; }
  void close() {}
};
_LIBCPP_END_NAMESPACE_STD
#endif
