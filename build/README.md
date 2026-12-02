# 构建与验证

## 工具与版本

- 使用 Windows。
- 按 [go.mod](../go.mod) 安装 Go。
- 安装 Visual Studio C++ Build Tools，选择 x86/x64 工具和 Windows SDK。
- 安装 NSIS 3。
- 需要指定本机工具路径时，在忽略跟踪的 `build/package.local.ps1` 中设置 `$GoExe` 和 `$NsisExe`。

运行 `./build/package.ps1`，更新 `publish/` 中的便携目录、ZIP、安装器和 SHA-256 文件。

默认打包从 Git 标签读取版本。标签后的提交或未提交改动使用带 `dev` 的版本标识。直接执行 `go build` 时显示 `dev`。正式构建传入 `-Version vX.Y.Z`，无需修改 `internal/version/version.go`。没有 Git 标签的源码归档也须传入该参数。

安装器的数值版本采用标签中的三段版本号。安装器显示版本与程序界面保留完整的开发版本标识。

## 检查

[CI](../.github/workflows/ci.yml) 定义格式检查、`go vet ./...`、原生桥接验证、`go test ./... -cover` 和 `go build ./...`。

桌面测试须使用独立私有桌面和独立数据目录。不得操作用户正在使用的程序或配置。工具无法隔离时，记录未验证项。原生桥接测试见[原生组件说明](../native/README.md#构建与验证)。

`build/WinTray.exe.manifest` 的程序集标识和配置文件的 `schemaVersion` 不是产品版本。不要随发布版本替换它们。旧配置字段和迁移样本用于兼容旧数据。

## Build and check

Use Windows, the Go version in [go.mod](../go.mod), Visual Studio C++ Build Tools with x86/x64 tools and the Windows SDK, and NSIS 3.

Run `./build/package.ps1` to update the portable folder, ZIP, installer, and SHA-256 files in `publish/`. Set `$GoExe` and `$NsisExe` in the ignored `build/package.local.ps1` when local tool paths are required.

Default packages derive their version from Git tags. Commits after a tag and uncommitted changes carry a `dev` identifier. Plain `go build` uses `dev`. For release builds or source archives without tags, pass `-Version vX.Y.Z`. Do not edit the version source file.

The installer uses the numeric tag version for Windows metadata. Its display version and the application label retain the full development identifier.

Follow the [CI checks](../.github/workflows/ci.yml). Run desktop tests and their drivers on one private desktop with separate test data. Do not operate existing user applications. Record desktop checks that the available tools cannot isolate.
