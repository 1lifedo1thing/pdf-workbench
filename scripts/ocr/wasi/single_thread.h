#pragma once
#include <mutex>
#include <thread>
#include <utility>

// The reactor runs one invocation on one host thread. Tesseract's synchronous
// recognition also compiles utility code with thread and mutex members.
#if defined(_LIBCPP_HAS_NO_THREADS) || (defined(_LIBCPP_HAS_THREADS) && !_LIBCPP_HAS_THREADS)
_LIBCPP_BEGIN_NAMESPACE_STD
class mutex {
 public:
  void lock() {}
  void unlock() {}
  bool try_lock() { return true; }
};
class thread {
 public:
  thread() = default;
  template <class Function, class... Args>
  explicit thread(Function &&function, Args &&...args) {
    std::forward<Function>(function)(std::forward<Args>(args)...);
  }
  bool joinable() const { return false; }
  void join() {}
};
namespace this_thread {
inline void yield() {}
}
_LIBCPP_END_NAMESPACE_STD
#endif
