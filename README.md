# PDF工作台 · PDF Workbench

自托管、支持离线客户端的 Go PDF 工具集。首个工具是 PDF 合并：选择 2 至 32 个文件，按需要上移或移除文件，合并后保存为新 PDF。原文件保留。测试用的 A、B 两份单页 PDF 位于 [testdata](testdata)。

## 启动 Web 版

从源码构建需要 Go 1.27.3、Make 和首次下载依赖的网络连接。在仓库根目录执行：

```sh
make build
./dist/pdfworkbench serve
```

浏览器打开 <http://127.0.0.1:8080>。Web 客户端和 Go 合并引擎随服务发布，构建后可在内网运行。复制服务端二进制即可在相同操作系统和架构的机器上启动。通过 `-listen` 配置监听地址。服务面向受信任用户，跨机器部署时可通过现有反向代理提供 HTTPS 和访问认证。

使用容器时，在仓库根目录执行 `docker compose up --build -d`，访问同一地址。容器以非 root 用户运行，默认仅向宿主机回环地址发布端口。

## 本地客户端

Linux x64 可以用 `make native` 生成原生包，输出位于 `client/dist/`。Linux 图形运行需要支持 GtkFileDialog 的 GTK 4.10 或更高版本。桌面和移动客户端内置 Go 服务，打开应用即启动，文件由本机处理。其他目标在 `client` 目录执行：

```sh
go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 build -target windows_x64
```

将目标替换为 `macos_arm64`、`android_arm64` 或 `ios` 可构建相应平台，Apple 移动平台需要 macOS 和 Xcode。运行 `make test` 检查服务端和客户端两个 Go 模块。

## HTTP 接口

`GET /api/v1/tools` 返回中文工具目录，包含来源、分类和可用状态。合并接口以 multipart 字段的实际顺序排列页面。单次请求最多 64 MiB，单服务实例最多同时处理两个合并任务。

```sh
curl --fail-with-body http://127.0.0.1:8080/api/v1/tools/merge \
  -F files=@testdata/B.pdf -F files=@testdata/A.pdf -o merged.pdf
```

成功时响应为 PDF。输入无效、请求过大、文档无法处理或并发已满时，分别返回 400、413、422 或 429，并在 JSON 的 `error` 字段中提供说明。

[架构与扩展](docs/architecture.md) · [功能清单](internal/catalog/tools.json) · [平台验证](docs/platforms.md)

## 下载与发布

开发包随 `main` 更新，发布为滚动的 GitHub `dev` 预发行版。正式包使用独立的 `vX.Y.Z` 标签。两者都提供 Linux x64 私有部署包、Linux 和 Windows x64 客户端、macOS arm64 客户端、Android arm64 APK 和 iOS 模拟器包。Android 包使用调试签名，macOS 包使用临时签名。iOS 真机安装需要开发者签名与配置文件。[开发包](https://github.com/hanxi/pdf-workbench/releases/tag/dev) · [所有发布](https://github.com/hanxi/pdf-workbench/releases)

维护者在干净的 `main` 分支执行以下命令：

```sh
./scripts/release.sh 0.1.0 --dry-run
./scripts/release.sh 0.1.0
```

脚本以 `client/nsgo.yaml` 为版本来源。版本变化时提交更新，再将分支和版本标签一次推送。标签工作流验证版本一致性，通过测试并打齐所有包后发布正式版。

## 许可证

项目采用 [MIT 许可证](LICENSE)。依赖库各自适用其许可证，客户端包附带第三方声明。
