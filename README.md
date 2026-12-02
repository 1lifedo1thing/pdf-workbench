# PDF工作台 · PDF Workbench

在浏览器或原生客户端中合并 PDF。每次可选择 2 至 32 个文件，总大小最多 64 MiB。按需要上移或移除文件，合并后保存为一份新 PDF。所选文件在当前设备上处理。

[在线体验](https://hanxi.cc/pdf-workbench/app/?lang=zh-Hans) · [项目首页](https://hanxi.cc/pdf-workbench/) · [使用文档](https://hanxi.cc/pdf-workbench/docs/) · [English docs](https://hanxi.cc/pdf-workbench/en/docs/) · [下载客户端](https://github.com/hanxi/pdf-workbench/releases)

首页、文档站和应用支持简体中文与英文。网站可从导航栏切换语言，应用可使用标题旁的语言按钮切换并保存偏好。

## Web 版

使用「添加 PDF」选择文件，按列表顺序合并，再点击「保存 PDF」。可用 [A.pdf](testdata/A.pdf) 和 [B.pdf](testdata/B.pdf) 试用。将 B 上移后，导出页序为 Page B、Page A。

首次加载时，页面先显示界面，随后在后台缓存 PDF 引擎。在 HTTPS 或 localhost 上，看到「离线资源已就绪」后，可以在断网时重新打开应用地址。浏览器保存的是应用资源，重新打开后需重新选择 PDF。

## 私有部署

在仓库根目录执行 `docker compose up --build -d`，然后打开 [本地应用](http://127.0.0.1:8080/app/)。非 root 的 Caddy 容器默认只向宿主机回环地址发布端口。浏览器可协商使用 Brotli 或 gzip 版 WASM，带内容哈希的资源可长期缓存。

从源码打包需要 Go 1.27.3、Make、Python 3 和 Brotli。执行 `make web` 生成 `dist/web/` 和 `dist/pdf-workbench-web.zip`。把静态文件部署在站点根目录或 `/pdf-workbench/` 均可。服务器应将 WASM 作为 `application/wasm` 提供。

## 本地客户端

`make native` 构建 Linux x64 软件包，输出位于 `dist/native/`。Linux 图形运行需要支持 GtkFileDialog 的 GTK 4.10 或以上版本。原生端直接打开所选文件，将结果暂存在应用缓存，并通过系统对话框导出。

其他平台在 `app` 目录运行以下命令，目标可换为 `macos_arm64`、`android_arm64` 或 `ios_simulator`。Apple 目标需要 macOS 和 Xcode。

```sh
go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 build -target windows_x64
```

`make test` 运行共享引擎和应用测试。[架构与扩展](docs/architecture.md) · [功能覆盖清单](internal/catalog/tools.json) · [平台验证](docs/platforms.md)

## 发布

仓库设置中将 GitHub Pages 的部署源选为 GitHub Actions。每次更新 `main` 时，工作流复用同一次 Web 构建部署 Pages 和更新 `dev` 预发行包。正式版由 `vX.Y.Z` 标签触发。发布包含 Web ZIP、原生客户端包和 SHA-256 校验文件。Android APK 使用调试签名，macOS 包使用临时签名，iOS 真机安装需开发者签名和配置文件。[Pages 设置](https://github.com/hanxi/pdf-workbench/settings/pages) · [开发包](https://github.com/hanxi/pdf-workbench/releases/tag/dev)

维护者在干净的 `main` 分支执行以下命令。脚本读取 `app/nsgo.yaml` 中的版本，提交版本更新，并原子推送 `main` 与标签。

```sh
./scripts/release.sh 0.1.0 --dry-run
./scripts/release.sh 0.1.0
```

## 许可证

项目采用 [MIT 许可证](LICENSE)。依赖分别适用其许可证，发布包附带第三方声明。
