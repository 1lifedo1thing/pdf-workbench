#include <cerrno>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <string_view>
#include <vector>

#include <tesseract/baseapi.h>

namespace {
struct Model {
  const char *data = nullptr;
  size_t size = 0;
};
Model english, chinese;
tesseract::TessBaseAPI engine;
char *result = nullptr;

bool readModel(const char *path, std::vector<char> *data) {
  const auto name = std::string_view(path);
  const auto model = name.ends_with("/eng.traineddata") ? english :
    name.ends_with("/chi_sim.traineddata") ? chinese : Model{};
  if (!model.data || !model.size) return false;
  data->assign(model.data, model.data + model.size);
  return true;
}
}

extern "C" {

char *realpath(const char *, char *) {
  errno = ENOSYS;
  return nullptr;
}

int mkstemp(char *) {
  errno = ENOSYS;
  return -1;
}

int system(const char *) {
  errno = ENOSYS;
  return -1;
}

int ocr_init(int language, const char *eng, uint32_t engSize,
             const char *chi, uint32_t chiSize) {
  const char *name = language == 1 ? "eng" : language == 2 ? "chi_sim" : "chi_sim+eng";
  english = {eng, engSize};
  chinese = {chi, chiSize};
  const int status = engine.Init(".", 0, name, tesseract::OEM_LSTM_ONLY,
                                 nullptr, 0, nullptr, nullptr, false, readModel);
  english = {};
  chinese = {};
  engine.SetPageSegMode(tesseract::PSM_AUTO);
  return status;
}

uintptr_t ocr_recognize(const uint8_t *gray, int width, int height, int dpi) {
  delete[] result;
  result = nullptr;
  if (!gray || width < 1 || height < 1) return 0;
  engine.SetImage(gray, width, height, 1, width);
  engine.SetSourceResolution(dpi);
  if (engine.Recognize(nullptr) == 0) result = engine.GetTSVText(0);
  engine.Clear();
  return reinterpret_cast<uintptr_t>(result);
}

size_t ocr_result_size() {
  return result ? std::strlen(result) : 0;
}

}
