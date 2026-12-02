# Explorer 托盘接收端桥接

## 边界

从 v3.3.3 起，Explorer 接收端桥接取代应用侧桥接，修复 issue #4 的全局假任务栏干扰。当前实现保留普通权限收纳管理员程序的能力。

- 不创建 `Shell_TrayWnd`，不改变任务栏父窗口、位置、样式、置顶顺序或原生布局子窗口。
- 不向 QQ、剪贴板等被收纳应用加载组件，不请求提权、不修改第三方或系统文件。
- `injector.c` 使用指定线程的 `WH_CALLWNDPROC` 加载 DLL；握手后立即移除临时 Hook。DLL 在任务栏所属线程上使用 `SetWindowSubclass`，不使用 API detour 或远程线程。
- 非托盘消息直接 `DefSubclassProc`；原生侧按路径和明确登记的托管窗口筛选，未收纳图标不进入 Go broker。
- 保留原始托盘包、扩展尾部、通知及音效字段，只修改选中图标的隐藏状态。GUID-only 更新通过原始 owner 解析。
- 目标程序的位数与权限不影响接收端：它们本来就向 Explorer 注册图标。

## 生命周期

1. 启动私有 broker 与独立恢复程序。
2. 核对桌面 Shell 的 PID、创建时间、taskbar HWND、宿主和 nonce 事件，安装休眠的 subclass。
3. 下发选择快照，提交选择，确认后置位 ready；只通知选中程序重建图标。
4. 新应用注册自然经过接收端，无需枚举/注入其 GPU、渲染或网络子进程。Explorer endpoint 变化后重新建立桥接。
5. 取消收纳先恢复原图标，再停止转交。宿主退出或 stop 事件触发后原生过程直接放行，并移除 subclass。
6. 主进程被强制结束时，恢复程序恢复仍存活图标。迟到的 broker 返回不得在取消后重新隐藏图标。

选中托盘请求同步等待 broker 的上限为 500ms。超时暂时放行原生消息；已转交的包使用原结果，未转交的包只执行一次。每条请求的标识在调用结束后失效，迟到的隐藏与通知不得重放。broker 恢复响应后，先同步暂停期间的可见性与删除状态，再恢复同一连接并刷新选中图标。重复 ADD 被明确拒绝时按现有重收纳规则转 MODIFY，避免程序缓存失败状态。普通任务栏输入不等待 broker。DLL 保持加载，避免同步重入的栈帧被卸载；取消后不再拦截。不可变缓存位于 `%LOCALAPPDATA%\WinTray\TrayBridge\<SHA-256>\<架构>`，不锁定便携包。新版和旧版不叠加有效 subclass。

## 构建与验证

工具要求见[构建说明](../build/README.md)。原生组件使用静态 CRT。

以下桌面测试必须在独立私有桌面中运行。测试程序、驱动和截图工具须使用同一私有桌面及独立数据目录。不要关闭或操作用户正在运行的 WinTray。工具无法隔离桌面时，停止桌面验证并记录阻碍。

```powershell
./build/native.ps1 -OutputDir dist/native -Test
$env:WINTRAY_SHELL_BRIDGE_TEST = '1'
go test ./internal/traybox -run '^TestShellBridgeIsolatedReceivingEndpoint$' -count=1 -v
Remove-Item Env:WINTRAY_SHELL_BRIDGE_TEST
```

隔离构建使用私有测试 Shell 类，验证跨进程握手、原样返回、选择、重复拒绝，以及 broker 延迟后的自动恢复和迟到消息不重放。真实 Shell32 测试覆盖 32/64 位自动重收纳、点击打开窗口、暂停期间程序自行隐藏/删除图标。未选中消息与普通消息不等待 broker。它不创建假任务栏，也不进入发布包。

以下集成测试会创建窗口和菜单，同样须在私有桌面中运行：

```powershell
$env:WINTRAY_TRAY_LIVE_TEST = '1'
$env:WINTRAY_RECOVERY_EXE = (Resolve-Path dist/WinTray-Recovery.exe).Path
go test ./internal/traybox -count=1 -v
Remove-Item Env:WINTRAY_TRAY_LIVE_TEST, Env:WINTRAY_RECOVERY_EXE

$env:WINTRAY_UI_TEST = '1'
go test ./internal/ui -run '^TestHostedIconsCanBeCollectedAndReleased$' -count=1
go test ./internal/app -run '^TestMainSessionHostingLifecycle$' -count=1
Remove-Item Env:WINTRAY_UI_TEST
./build/package.ps1 -OutputDir dist
```

测试覆盖 x86/x64、ANSI/Unicode、GUID/句柄标识、原生图标更新与回调、取消与重接管、外部启动、崩溃恢复，以及未受管理程序查到的任务栏身份/几何/布局不变。

测试结束后，只关闭本次创建的进程并释放私有桌面。

鼠标拖动测试需另设 `WINTRAY_TRAY_DRAG_LIVE_TEST=1`。驱动必须能在私有桌面发送输入，否则跳过并记录原因。`WINTRAY_EXISTING_OWNER_PATHS` 只可指定本次隔离测试创建的实例；操作用户现有程序需要单独授权。通用测试不代表已验证所有第三方软件。

包内为主程序、恢复程序及两种架构的 `WinTray-Bridge.exe`、`WinTray-ShellBridge.dll`。不再使用/打包应用侧桥接或 MinHook。
