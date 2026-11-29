# 界面组件

直接复用 WinOne 程序管理页的界面组件，来源为 `OUBIGFA/WinOne` 提交 `126d0b47`（2026-11-29 核对）：

- `apps/desktop-mygo/kit`：主题适配、排版、按钮、输入框、标签和文字。
- `modules/nativeui/design`、`modules/nativeui/hint`：深浅色配色、圆角和悬停提示。
- `apps/desktop-mygo/pages/wintray`：40% / 60% 两栏布局、独立滚动及设置行排版。

本地适配调整包路径、图标名称和提示的读屏名称，并保留 WinTray 的自动保存、虚拟列表、排序与窗口生命周期。程序列表额外预留 16 DIP 滚动条区域，表头使用同一留白；不得让滚动条覆盖行内控件。未引入 WinOne 的模块管理和保存事务。

经作者授权，本次复用代码沿用 WinTray 的 MIT 许可证，全文见 `LICENSE`。`icons/solar` 中的 SVG 来自 Solar Icons（Linear），使用 CC BY 4.0 许可证，见 `../icons/LICENSE.solar`。MyGo 与 Solar Icons 的许可证随发布包提供。
