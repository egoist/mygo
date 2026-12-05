# 工具栏

<!-- preview toolbar 190 -->

`ui.Toolbar` 将控件横向排成工具栏，通常放在窗口顶部，可包含按钮、[切换按钮](toggle.md)、切换按钮组、[分段控件](segmented.md)、[拆分按钮](split-button.md)和[菜单按钮](menu-button.md)；这些控件在指针悬停前不显示独立的按钮外观。`ui.Spacer` 可将后面的控件推到工具栏末端。

```go
ui.Toolbar(c, func() {
	ui.BackButton(c, app.router)
	ui.ForwardButton(c, app.router)
	ui.ToggleGroup(c, func() {
		ui.Toggle(c, &app.bold, "Bold")
		ui.Toggle(c, &app.italic, "Italic")
	})
	ui.Spacer(c)
	if ui.Button(c, "Share").Clicked() {
		app.share()
	}
}).Label("Format")
```

## 键盘

整个工具栏只占一个 Tab 停留点：Left 和 Right 在控件之间移动焦点，Home 和 End 跳到第一个和最后一个控件，Tab 则移出工具栏。

## 溢出

放不下的控件会从末尾开始收进工具栏末端的菜单；选择菜单项可触发对应按钮、切换按钮状态，或打开菜单按钮的菜单。

`Overflow` 往这个菜单里追加始终留在菜单中的项，排在放不下的控件之后。只要两边有一边有内容，溢出按钮就会出现，因此一条从不出现在工具栏上的命令也有同一个入口。开头的分隔线用来隔开这两部分；所有控件都放得下时，这条分隔线不会显示。选中这些项会再次运行函数，由 `Chosen` 报告，而不会去点击某个控件。构建工具栏时函数也会运行一次，用来判断它有没有添加项，因此函数里只放菜单项和 `Chosen`。

```go
ui.Toolbar(c, func() {
	if ui.Button(c, "Share").Clicked() {
		app.share()
	}
}).Overflow(func(m *ui.Menu) {
	m.Separator()
	if m.Item("Reset layout").Chosen() {
		app.resetLayout()
	}
})
```

没有 `Overflow`，或函数没有添加任何项时，菜单里就只有那些放不下的控件；每个控件都放得下时，也不会出现溢出按钮。

## 辅助功能

辅助技术将其识别为由 `Label` 命名的工具栏，其中包含各个控件。
