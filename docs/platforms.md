# 平台验证记录

验证版本为 PDF工作台 0.1.0、Go 1.27.3、nsgo v0.4.0。服务端和客户端两个 Go 模块通过测试，服务端通过竞态检查。干净源码副本通过 `make build` 和 `make test`。

| 平台 | 构建 | 运行验证 |
|---|---|---|
| Web | 已生成 WASM 并嵌入 Linux x64 服务端 | Firefox 实际选择两个文件、调整顺序、调用私有服务并下载结果。 |
| Linux x64 | 已生成原生可执行包 | Ubuntu 24.04、GTK 4 和虚拟显示环境，仅启用回环网络。通过原生文件对话框选择文件、上移、合并并保存。 |
| Windows x64 | 已生成 EXE | 待 Windows 系统验证文件对话框与导出。 |
| Android arm64 | 已生成调试签名 APK | 待设备验证文档选择、应用沙盒和导出。商店发布需要正式签名。 |
| macOS arm64 | nsgo 打包到签名步骤，当前 Linux 环境缺少 codesign | 待 macOS 构建和运行。 |
| iOS | 已配置目标，当前环境缺少 Xcode 的 xcrun 与 iPhoneOS SDK | 待 macOS 构建、模拟器和设备验证。 |
| tvOS、watchOS、App Clips、HarmonyOS、小程序 | 后续评估 | 需分别验证宿主文件输入输出、内嵌引擎和包体限制。 |

Web 和 Linux 使用项目内 A、B 两份样本。选取 A、B 后把 B 上移，导出的两份文件分别经独立 PDF 阅读库提取文字，均得到两页，依次为 Page B、Page A。自动化测试同时用不同页面宽度验证排序，并覆盖受密码保护或损坏的输入、单文件、超限请求、并发占满和本地服务关闭。

Compose 配置已通过 `docker compose config --quiet`。Linux 原生验收使用断网测试容器；部署用镜像尚未做整镜像启动验收。
