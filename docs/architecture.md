# PDF工作台架构

Web、桌面和移动端共用根目录 Go 模块。nsgo 提供共享界面、文件选择与保存体验，pdfcpu 负责在设备上处理文档。

| 目录 | 职责 |
|---|---|
| `app/` | nsgo 入口和版本清单。Go 构建标签选择 Web Worker 或原生执行方式。 |
| `internal/document/` | 接受有序的 `io.ReadSeeker` 和一个 `io.Writer`，在离线模式调用 pdfcpu `MergeRaw`，支持上下文取消。 |
| `internal/catalog/` | 内嵌功能目录。应用显示其中可用的工具，文档站提供同一份覆盖清单。 |
| `cmd/pdf-worker/` | Web 合并任务的 Go WASM 入口。 |
| `scripts/` | Web 打包与发布入口。 |
| `site/` | 落地页及用户文档。 |

## Web

落地页、文档和应用分别位于 `/`、`/docs/` 和 `/app/`，资源和导航地址均为相对路径。界面渲染后，Service Worker 缓存应用资源，并异步下载带内容哈希的引擎 WASM。点击合并时，应用创建独立 Worker，通过可转移的 ArrayBuffer 发送有序输入并接收输出。任务完成、失败或取消后，应用回收 Worker。文件选择和导出由 nsgo 提供，PDF 数据只在应用与其 Worker 间流转。

在 HTTPS 或 localhost 上，Service Worker 可从缓存提供 `/app/` 和引擎资源。更新后的 Service Worker 会等待旧页面关闭，然后启用新缓存。私有部署的 Caddy 和发布 ZIP 都使用同一套静态产物。

## 原生

应用直接打开用户选中的文件，将合并结果写入应用缓存。系统保存对话框从缓存复制导出文件。删除条目、开始新任务或关闭应用时，应用清理自己创建的临时副本和结果。桌面或移动客户端在进程内执行合并。

## 扩展路线

应用的简体中文和英文文案放在 `app/locales/`。修改文案后，在 `app/` 运行 `go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 i18n` 更新 Go 绑定。英文网站源文件位于 `site/en/`，通过相对链接与对应的简体中文页面互通。

功能目录取自 PDF24 中文工具页，按链接去重，保留同一入口所属的多个类别。`available` 表示已有可用入口，`planned` 表示规划中。[PDF24 工具目录](https://tools.pdf24.org/zh/all-tools)

新增工具时，在 document 层实现可测试的流式操作，再将共享用户流程接入应用与 Worker。OCR、Office 排版、签名验证、电子发票和 PDF/A 需要专用正确性样本。虚拟打印机需要逐平台接入打印系统。
