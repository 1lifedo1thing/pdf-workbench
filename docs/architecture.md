# PDF工作台架构

Web、桌面和移动端共用根目录 Go 模块。nsgo 提供共享界面、文件选择与保存体验，pdfcpu 负责在设备上导出文档，go-pdfium 的 PDFium WASM 后端负责渲染缩略图。

| 目录 | 职责 |
|---|---|
| `app/` | nsgo 入口和版本清单。Go 构建标签选择 Web Worker 或原生执行方式。 |
| `internal/document/request/` | 定义工具、输入、页面选项和输出格式。页面标识使用原始页码。 |
| `internal/document/` | 通过 pdfcpu 执行合并和页面操作，支持上下文取消。拆分只解析源 PDF 一次，逐段写入 ZIP。 |
| `internal/preview/` | 按请求渲染 PDF 页面，关闭源文档时释放 PDFium 实例及 WASM 内存。 |
| `internal/catalog/` | 内嵌功能目录。应用显示其中可用的工具，文档站提供同一份覆盖清单。 |
| `cmd/pdf-worker/` | Web 导出任务的 Go WASM 入口。 |
| `cmd/pdf-preview/` | Web 缩略图 Worker 的 Go WASM 入口。 |
| `scripts/` | Web 打包与发布入口。 |
| `site/` | 落地页及用户文档。 |

## Web

落地页、文档和应用分别位于 `/`、`/docs/` 和 `/app/`，资源和导航地址均为相对路径。界面渲染后，Service Worker 缓存应用资源，并异步下载带内容哈希的导出引擎、预览引擎和水印字体。采用文字水印时，导出 Worker 才读取字体。导出时，应用创建任务 Worker，通过可转移的 ArrayBuffer 发送有序输入并接收输出。任务完成、失败或取消后，应用回收任务 Worker。

应用在读取文件时并行启动预览 Worker。支持所需 WASM 和 Worker Canvas 特性的浏览器直接运行 go-pdfium 提供的 PDFium WASM，从转移来的文件缓冲区按需读取，并用 Canvas 编码 JPEG。兼容路径使用 wazero 解释执行同一份 PDFium 模块，再由 Go 编码 JPEG。PDF 转图片复用浏览器 Worker 中的 PDFium 和 Canvas 逐页渲染、编码，多页输出使用 ZIP Store。兼容路径通过 PDFium WASM 和 Go 编码。更换文件或退出工具时，应用结束预览 Worker。文件选择和保存由 nsgo 提供，PDF 数据只在应用与其 Worker 间流转。

在 HTTPS 或 localhost 上，Service Worker 可从缓存提供 `/app/` 和引擎资源。更新后的 Service Worker 会等待旧页面关闭，然后启用新缓存。私有部署的 Caddy 和发布 ZIP 都使用同一套静态产物。

## 原生

应用直接打开用户选中的文件，在后台执行预览和导出。导出结果写入应用缓存，由系统保存对话框复制到用户选择的目标。更改文件、页选项或顺序时，应用清除旧结果。取消或失败时清除部分输出，保留当前选择。

共享编辑器按窗口宽度切换布局。文件、页选项和页序独立于布局，缩略图列表只请求可见的页面，每份文件最多缓存 48 张缩略图。

## 扩展路线

应用的简体中文和英文文案放在 `app/locales/`。修改文案后，在 `app/` 运行 `go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 i18n` 更新 Go 绑定。英文网站源文件位于 `site/en/`，通过相对链接与对应的简体中文页面互通。

功能目录取自 PDF24 中文工具页，按链接去重，保留同一入口所属的多个类别。`available` 表示已有可用入口，`planned` 表示规划中。[PDF24 工具目录](https://tools.pdf24.org/zh/all-tools)

文本和文档信息通过任务 Worker 返回结构化结果，索引只在当前编辑器的生命周期内保留。浏览器通过 PDFium Worker 快速提取文字，并为 OCR 和涂黑逐页提供像素。涂黑仅将处理过的像素写入新文档。

OCR 使用 `internal/ocr/assets/` 的单线程 Tesseract 模块及中英文模型。Web Worker 直接运行同一模块，原生通过 wazero 运行。模型随三个发布包提供。工程内的构建入口和依赖版本见该目录的 README。

新增工具时，在 document 层实现可测试的流式操作，再将共享用户流程接入应用与 Worker。Office 排版、签名验证、电子发票和 PDF/A 需要专用正确性样本。虚拟打印机需要逐平台接入打印系统。
