# 平台验证记录

本次验证使用 PDF工作台 0.1.0、Go 1.27.3、nsgo v0.4.0 和 pdfcpu v0.16.4。干净源码副本通过 `make test` 与 `make web`。Go 竞态检查、`go vet`、发布工作流语法检查、ZIP 完整性检查和发布脚本预演均通过。

| 平台 | 构建 | 运行验证 |
|---|---|---|
| Firefox ESR 153.6 | Web ZIP | 在本地 `/pdf-workbench/` 子路径选择文件、上移 B、合并及下载。覆盖损坏、密码保护、大小和数量限制，以及失败后重试。关闭静态服务器后重新打开应用并再次合并。 |
| Chromium 150.0 | Web ZIP | 在本地子路径与 Compose 根路径验证合并、导出、损坏与加密输入、超限提示、取消和重试。断网后重新打开应用并成功合并。 |
| Linux x64 | nsgo 原生包已生成 | 在 Ubuntu 26.04、GTK 4.22 和 Xvfb 环境中，使用系统对话框选择文件并导出。容器使用 `--network none`，`ss -lntup` 未显示监听端口。 |
| Windows x64 | nsgo EXE 已生成 | 待 Windows 系统验证文件对话框和导出。 |
| Android arm64 | nsgo 调试签名 APK 已生成 | 待在设备上验证文件选择和导出。 |
| macOS arm64 | 保留 GitHub Actions 打包目标 | 待 macOS CI 打包和系统运行验证。 |
| iOS 模拟器 | 保留 GitHub Actions 打包目标 | 待 macOS CI 打包和模拟器运行验证。 |

浏览器和 Linux 使用仓库中的 A、B 样本。B 上移后，验证导出页宽依次为 400、300，Linux 导出另经 Poppler 提取出 Page B、Page A。Linux 的原始文件内容保持一致，移除选择项后应用缓存中的合并结果已清理。

## Web 传输量

使用预先构建的最终静态产物启动 Compose 中的 Caddy 2.6.2。下列数字是首次 GET 请求响应体的实测字节数。

| WASM | Brotli | gzip | 无压缩 |
|---|---:|---:|---:|
| nsgo 界面 | 3,347,977 | 4,175,746 | 16,333,990 |
| PDF 引擎 | 4,133,169 | 5,035,559 | 21,194,745 |

界面 Brotli 约 3.19 MiB，低于迁移前的 4,656,233 字节。浏览器网络检查只观察到静态 GET 请求。界面可见后才请求引擎，点击合并后才创建任务 Worker。引擎在缓存就绪后可直接离线读取。

Compose 已验证根路径加载、压缩协商和合并。测试镜像复用了本地 `make web` 产物，仓库 Dockerfile 的完整镜像构建等待基础镜像下载时中止。GitHub Pages 项目路径在本地以 `/pdf-workbench/` 验证，仓库启用 Pages 并首次部署后可验证线上加载和实际传输量。
