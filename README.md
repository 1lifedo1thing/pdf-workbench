# PDF工作台 · PDF Workbench

在浏览器或原生客户端中整理、压缩和裁剪 PDF，也能转换 Office、OpenDocument、文本和图片。文件、缩略图和处理结果均在当前设备上处理。

[在线体验](https://hanxi.cc/pdf-workbench/app/?lang=zh-Hans) · [项目首页](https://hanxi.cc/pdf-workbench/) · [使用文档](https://hanxi.cc/pdf-workbench/docs/) · [English docs](https://hanxi.cc/pdf-workbench/en/docs/) · [下载客户端](https://github.com/hanxi/pdf-workbench/releases)

首页、文档站和应用支持简体中文与英文。网站可从导航栏切换语言，应用可使用标题旁的语言按钮切换并保存偏好。

## Web 版

从首页选择工具，添加本地文档或图片，调整选项，然后生成并保存结果。

工具按页面整理、转入 PDF、从 PDF 转换、编辑与优化、页面排版、安全与隐私、查看与搜索分组。打开工具后点击标题旁的星标，即可将它置顶到「收藏」。收藏保存在当前设备，刷新应用后仍可使用。

| 工具 | 操作与结果 |
|---|---|
| 合并 | 上移、下移或移除文件，按列表顺序保存一份 PDF。可用 [A.pdf](testdata/A.pdf) 和 [B.pdf](testdata/B.pdf) 试用。将 B 上移后，导出页序为 Page B、Page A。 |
| 拆分 | 在相邻页面之间添加分割点，或选择「逐页拆分」，保存包含顺序编号 PDF 的 ZIP。 |
| 提取 | 多选要保留的页面，按原页序保存 PDF。 |
| 删除 | 多选要删除的页面，保留至少一页后生成 PDF。 |
| 旋转 | 多选页面，预览并应用顺时针 90°、180° 或 270° 旋转。 |
| 重排 | 用鼠标拖动把手，在触屏上长按把手后拖动，或使用「上移」「下移」调整页序。 |
| 压缩 | 均衡模式缩小兼容的内嵌 JPEG 扫描图像，无损模式仅优化结构。导出后可查看压缩前后大小。 |
| 水印、页码 | 为全部或所选页面添加中英文水印、PNG/JPEG 水印或连续页码。 |
| 裁剪 | 通过预览调整四边，PDF 中保留可见区域外的内容。 |
| 文档信息 | 保留、设置或清空标题、作者、主题和关键词。 |
| 图片转 PDF | 可分批添加 JPEG、PNG、WebP 和 TIFF，按队列顺序生成 PDF。 |
| PDF 转图片 | 选择 JPEG、PNG 或 TIFF 和输出分辨率，单页保存图片，多页保存 ZIP。 |
| 文档转 PDF | 通过统一入口或格式直达入口转换 DOCX、XLSX、PPTX、ODT、ODS、ODP、ODG、TXT、Markdown、HTML、RTF、EML 和 EPUB。 |
| PDF 转文档 | 按页序将可选文字导出为 HTML、Markdown、RTF 或 EPUB。 |

转换完成后自动显示结果预览。多页图片可逐页查看，点击「返回输入」可继续调整文件或设置。XLSX 可指定工作表，留空时转换所有可见工作表。网页可通过包含 `index.html`、本地样式和图片的 ZIP 导入。ODP 和 ODG 会重新排版可读取的内容。[转换步骤与支持范围](https://hanxi.cc/pdf-workbench/docs/#document-conversion)

还可给文档设置或移除打开密码、查看文档信息、提取内嵌图片，以及导出和搜索文字层。打印工具包括统一页面尺寸、多页合一、小册子排版和页面对半拆分。

表单工具可填写 AcroForm，批注工具在预览中添加便签、矩形或高亮。永久涂黑会重新生成纯图像 PDF。扫描件 OCR 支持简体中文、英文和中英混排，语言模型内置，输出保留页面外观并加入可搜索文字层。

首屏显示后，浏览器在后台缓存 PDF 处理、预览、文档转换、字体和 OCR 资源。在 HTTPS 或 localhost 上，看到「离线资源已就绪」后，可以在断网时重新打开应用地址。浏览器保存的是应用资源，重新打开后需重新选择本地文件。

## 界面截图

DOCX 转 PDF 的桌面预览，视口为 1440 × 900。

<img src="site/docs/screenshots/zh-desktop.png" width="760" alt="桌面上的 DOCX 转 PDF 工具、页面预览和保存按钮">

[平板 820 × 1180](site/docs/screenshots/zh-tablet.png) · [手机 390 × 844](site/docs/screenshots/zh-phone.png) · [中英文截图入口](https://hanxi.cc/pdf-workbench/docs/#screenshots)

## 私有部署

在仓库根目录执行 `docker compose up --build -d`，然后打开 [本地应用](http://127.0.0.1:8080/app/)。非 root 的 Caddy 容器默认只向宿主机回环地址发布端口。浏览器可协商使用 Brotli 或 gzip 版 WASM，带内容哈希的资源可长期缓存。

从源码打包需要 Go 1.27.3、Make、Python 3 和 Brotli。执行 `make web` 生成 `dist/web/` 和 `dist/pdf-workbench-web.zip`。把静态文件部署在站点根目录或 `/pdf-workbench/` 均可。服务器应将 WASM 作为 `application/wasm` 提供。

## 本地客户端

`make native` 构建 Linux x64 软件包，输出位于 `dist/native/`。Linux 图形运行需要支持 GtkFileDialog 的 GTK 4.10 或以上版本。原生端直接打开所选文件，在后台生成缩略图，将结果暂存在应用缓存，并通过系统对话框导出。

应用界面使用跨平台框架 [NSGo](https://nsgo.dev/) 构建。其他平台在 `app` 目录运行以下命令，目标可换为 `macos_arm64`、`android_arm64` 或 `ios_simulator`。Apple 目标需要 macOS 和 Xcode。

```sh
go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 build -target windows_x64 \
  -ldflags "-X main.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
```

`make test` 运行共享引擎和应用测试。[架构与扩展](docs/architecture.md) · [功能覆盖清单](internal/catalog/tools.json) · [平台验证](docs/platforms.md)

## 发布

仓库设置中将 GitHub Pages 的部署源选为 GitHub Actions。每次更新 `main` 时，工作流复用同一次 Web 构建部署 Pages 和更新 `dev` 预发行包。正式版由 `vX.Y.Z` 标签触发。CI 构建 Web ZIP、Windows x64 EXE 和 Android arm64 APK，发布时附带 SHA-256 校验文件。开发版和正式版 APK 共用签名密钥。工作流从仓库的 Actions Secrets 读取 `ANDROID_KEYSTORE_BASE64`（别名为 `pdf-workbench` 的 PKCS#12 密钥库）和 `ANDROID_KEYSTORE_PASSWORD`。从旧的调试签名 APK 切换时需要先卸载旧版。[Pages 设置](https://github.com/hanxi/pdf-workbench/settings/pages) · [开发包](https://github.com/hanxi/pdf-workbench/releases/tag/dev)

维护者在干净的 `main` 分支执行以下命令。脚本读取 `app/nsgo.yaml` 中的版本，提交版本更新，并原子推送 `main` 与标签。

```sh
./scripts/release.sh 0.1.0 --dry-run
./scripts/release.sh 0.1.0
```

## 许可证

项目采用 [MIT 许可证](LICENSE)。依赖分别适用其许可证，发布包附带第三方声明。
