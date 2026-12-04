# 性能

在 MyGo 1.0 中，一帧的开销取决于**哪些内容变了**，而不是窗口里有多少元素。

## 保留式引擎如何保持快速

- **视图只运行一次。** 组件在挂载时构建自己的元素，之后不会因无关的更新而重建。
- **不含指针的热节点。** 元素的布局和绘制记录存放在一个扁平切片中，以 32 位索引相互链接；样式用 ID 而不是结构体表示，字符串和闭包放在旁表中。Go 的垃圾回收器不会扫描元素树。
- **驻留的样式。** 每个窗口为每种不同的 `ui.Style` 只保留一份：样式相同的几千行共用一个条目和一个 4 字节的 ID。
- **分层的脏标记。** 每个节点在低 16 位存放自己的脏标记，在高 16 位存放其子树所有标记的并集。布局和绘制只需读一个字，就能跳过干净的子树。
- **场景重放和整像素移动。** 绘制时，未变化的子树直接复制它的一段场景操作（`Reused`）。按整设备像素移动的子树，如 `List` 中滚动的行或编辑器中的文本行，会复制并平移它的操作而不重新绘制（`Moved`），渲染器只重绘受损的区域。
- **在视图之下处理交互。** 悬停、按下、焦点、滚动和 `ui.Transition` 的轨道直接更新节点，不运行绑定。

## 什么会创建绑定

每个动态属性创建一个响应式绑定，它只订阅上次运行时读取过的信号：

| 写法 | 创建的绑定 | 变化时的工作 |
|---|---|---|
| 普通值（`ui.Text("Save")`、`.Disabled(false)`、`.Style(card)`） | 0 | — |
| `ui.Style` 的状态（`Hover`、`Pressed`、`Focused`、`Disabled`、`Checked`） | 0 | 只重绘受影响的节点（尺寸变了才重新布局） |
| `s.Palette.X` 和 `s.LightDark(a, b)` 颜色 | 0 | 主题变化时重绘，不运行绑定 |
| `ui.Text(sig)`、`ui.Textf("%d", sig)`、`.Disabled(fn)`、`.Style(fn)` | 1 | 只运行这个绑定；先比较结果再标脏 |
| `ui.NewSelector(sig)` / `ui.NewSet` | 每行 1 个 | 只唤醒成员关系变化的 2 行 |
| `ui.For(items, key, row)` | 整个列表 1 个 | 保留或移动未变化的键；只挂载新键 |
| `ui.Dynamic(fn)` | 1 | `fn` 读取的任一信号变化时拆除并重建 `fn` 中的一切，应保持精简 |
| `ui.DynamicOn(key, fn)` | 1 | 仅在 `key` 的值变化时重建 `fn` 中的一切 |

对于长集合，使用虚拟化的控件（`ui.List`、`ui.Table`、`ui.Tree`、`ui.GridView`），它们只挂载视口中的行，而不是一开始就挂载所有条目。

## 一次变化的开销

在 Apple M5 上用 `ui/framecost_bench_test.go` 测量，场景是 `TextInput` 下方 `ScrollView` 中的 3,000 个未虚拟化的行（每行一个绑定的标签和一个按钮）：

| 步骤 | 1.0 之前（即时模式） | 1.0（保留式 + 信号） |
|---|---|---|
| 一个标签变化 | 7.0 ms（构建每个元素） | **0.11 ms**（1 个绑定，绘制 3 个节点） |
| 在输入框中键入一个键 | 8.0 ms（2 次构建） | **6 µs**（1 个绑定，测量 0 个） |
| 指针划过各行 | 0.27 ms | **0.10 ms**（0 个绑定，绘制 7 个节点） |
| 挂载 3,000 行，首帧 | — | **9.3 ms**（每行 7.5 KB） |

仅看响应式核心（`internal/reactive`，Apple M5，3,000 行）：更新一个绑定的标签会运行 1 个绑定，约 30 ns，0 次分配；通过 `ui.NewSelector` 移动选择会运行 2 个绑定，约 240 ns；挂载和销毁行每行约 110 ns、5 次分配。

## 计数预算

挂钟时间随机器和负载而变，因此 MyGo 在测试中用 `Tester.Stats()` 给出的**精确工作计数**检查性能：

- `Frames`：布局并绘制的帧数。
- `Made`：创建的节点数。
- `Measured`、`Arranged`、`Shaped`：测量、排布的节点数，以及重新塑形的文本排版数。
- `Painted`：重新绘制的节点数。
- `Reused`：从上一个场景复制的未变化子树数。
- `Moved`：复制并按整设备像素平移的未变化子树数。
- `Bindings`：执行的绑定和 effect 数。

```go
func TestCounterBudget(t *testing.T) {
	tt := ui.NewTester(counter, 400, 300)
	before := tt.Stats()

	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	got := tt.Stats()
	if got.Made-before.Made != 0 {
		t.Errorf("made %d nodes on increment, want 0", got.Made-before.Made)
	}
	if got.Shaped-before.Shaped != 1 {
		t.Errorf("shaped %d texts, want 1", got.Shaped-before.Shaped)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
```

运行时，[检查器](inspector.md#性能与问题)的 **Performance** 标签页会显示窗口每一帧的这些计数（不含检查器自己的面板）。

<!-- repository-only:start -->

## 运行基准测试

在 MyGo 仓库根目录下：

```sh
CGO_ENABLED=0 GOMAXPROCS=1 go test ./ui -run '^$' \
  -bench '^BenchmarkRows' -benchmem -count=6 -benchtime=300ms
```

计时运行时不要同时编译或运行其他测试。

<!-- repository-only:end -->
