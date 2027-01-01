# 系统控件

controls 插件在原生 UI 中显示系统自己的控件：macOS 上是 AppKit 的，iOS 上是 UIKit 的，而 `ui` 包的控件是自己绘制的。当应用的某个部分需要与系统的外观和手感完全一致时使用它，例如 iPhone 上的设置页，或悬浮在列表上方的玻璃按钮。在没有这些系统控件可用的地方（Windows、Linux、Android 和浏览器），每个函数返回 `ui` 包的控件，因此视图只需写一次。

```go
import "github.com/egoist/mygo/plugins/controls"

ui.Column(func() {
	controls.Switch(wifi, "Wi-Fi")
	controls.Slider(volume, 0, 1).Label("Volume")
	controls.Segmented(layout, "List", "Grid").Label("Layout")
	controls.DatePicker(due).Label("Due")
	controls.Button("Save", save, controls.ButtonOptions{Look: controls.Prominent})
})
```

不需要 `mygo.Use`。每个函数都像 `ui` 的函数一样，在调用它的视图中创建一个元素，绑定到同样的信号；控件随视图一起消失。样式没有指定大小时，采用控件自身的大小。

| controls | macOS | iOS | 其他平台 |
|---|---|---|---|
| `Button(label, onClick, options...)` | `NSButton` | `UIButton` | `ui.Button`、`ui.PrimaryButton` |
| `Switch(on, label)` | `NSSwitch` | `UISwitch` | `ui.Switch` |
| `Slider(value, lo, hi)` | `NSSlider` | `UISlider` | `ui.Slider` |
| `Segmented(selected, labels...)` | `NSSegmentedControl` | `UISegmentedControl` | `ui.Segmented` |
| `DatePicker(date)` | `NSDatePicker` | `UIDatePicker` | `ui.DateInput` |

`Switch` 用它的标签作为控件的辅助功能名称，按钮以自己的标签命名。滑块、分段控件和日期选择器用 `Label` 命名，如上所示。

`Disabled` 用在控件或它所在的元素上，会让控件变暗并不再接收指针。

## 按钮

`ButtonOptions` 决定按钮的外观：

| 字段 | |
|---|---|
| `Look` | `Standard`；`Prominent`，以强调色填充；`Glass` 和 `ProminentGlass`，在 macOS 26 和 iOS 26 之前分别等同于 `Standard` 和 `Prominent` |
| `Large` | 系统的大尺寸 |
| `Symbol` | 标签前的 SF Symbol 的名称 |
| `IconOnly` | 只显示符号，标签作为它的名称，在 macOS 上也作为工具提示 |

`ui` 的按钮没有 SF Symbols：它们显示标签，设置了 `IconOnly` 时也是如此。

玻璃按钮会透出窗口在它下面绘制的内容。用定位让它悬浮在列表上方：

```go
ui.Row().Style(s.Position(s.Absolute), s.Bottom(32), s.Right(24)).Children(func() {
	controls.Button("Compose", compose, controls.ButtonOptions{
		Look: controls.Glass, Symbol: "square.and.pencil", Large: true,
	})
})
```

## 位于窗口绘制内容之上

这些控件是位于窗口绘制内容之上的视图（[`ui.NativeViewAbove`](../native-modules.md#位于窗口绘制内容之上的视图)）：窗口在同一层绘制的内容不会盖住它们，而浮层、菜单和对话框会。滚动视图会裁剪它们，它们也随所在的元素一起移动。

每个控件都是一个系统视图，开销比 `ui` 绘制的元素大。在长列表中请使用 `ui` 的控件，或只显示屏幕上的行（`ui.List`）。

如果需要这里没有的控件，或用 SwiftUI 编写的控件，请编写[原生模块](../native-modules.md#视图)。

## 运行和构建

`mygo dev` 和 `mygo build` 会像处理任何原生模块一样，把控件的库放入应用。`go run` 和 `go test` 不会：此时插件会记录一次原因，并显示 `ui` 的控件。

示例是 `examples/controls`：

```sh
go run ./cmd/mygo dev examples/controls
go run ./cmd/mygo dev -platform ios examples/controls
```
