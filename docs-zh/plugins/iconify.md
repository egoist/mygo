# Iconify

iconify 插件在原生 UI 中显示 [Iconify](https://iconify.design) 的图标：150 个图标集中的 20 多万个图标，如 Material Design Icons、Lucide、Tabler、Phosphor 和 Heroicons，每个都按名字使用。图标是一个元素，和 `ui.Icon` 创建的一样，使用文字颜色。全部用 Go 实现，没有 JavaScript 包，也不需要调用 `mygo.Use`。网页可以使用 Iconify 自己的 `iconify-icon` 或 `@iconify/react`。

[examples/iconify](../../examples/iconify) 展示了打包的图标和下载的图标：

<!-- app iconify 400 -->

```go
import (
	"github.com/egoist/mygo/plugins/iconify"
	s "github.com/egoist/mygo/style"
)

iconify.Icon("lucide:house")
iconify.Icon("mdi:account").Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Danger))
```

名字由图标集的前缀和图标名组成，与 [Iconify 的搜索](https://icon-sets.iconify.design)中显示的一致：`lucide:house`、`mdi:account`。

## Icon

`Icon(name)` 创建一个元素，像 `ui.Icon` 显示 SVG 那样显示图标：使用继承来的文字颜色，高度等于字号，保持图标的宽高比，除非它的样式设置了尺寸。在按钮中，它放在标签前面；`Label` 为辅助技术命名它，详见 [Icon](../ui/icon.md)。

应用打包的图标会立即显示。其他图标在第一次显示时下载，下载期间它的位置保持空白，是一个与字号等高的正方形。一个视图中同时显示的图标，每个图标集只发一次请求。无法获取的图标（Iconify 没有这个名字，或者没有网络）不显示任何内容，它的错误只记录一次日志。

## 打包图标

`iconify` 命令把图标打包进二进制文件，让它们立即显示，离线也能用。在显示它们的包中用 `go generate` 运行它：

```go
//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify
```

它找出包中（测试之外）调用 `iconify.Icon`、`iconify.SVG` 和 `iconify.Load` 时以字符串字面量给出的名字，下载这些图标，写出 `iconify_bundle.json` 和 `iconify_bundle.go`；后者嵌入前者，并在程序启动时添加它。名字变化时再运行一次，并提交这两个文件。代码在运行时才选择的图标，在命令行上给出名字：

```sh
go run github.com/egoist/mygo/plugins/iconify/cmd/iconify mdi:home mdi:cog
```

| 参数 | 作用 |
| --- | --- |
| `-dir` | 包的目录：默认为 `.`。 |
| `-o` | 文件名，不含扩展名：默认为 `iconify_bundle`。 |
| `-json` | 从 [`@iconify/json`](https://www.npmjs.com/package/@iconify/json) 的副本（如 `node_modules/@iconify/json`）读取图标集，而不是从 API 获取。 |
| `-api` | 改为请求这些 API 主机，以逗号分隔。 |

## 下载

下载的图标保存在磁盘上，位于用户缓存目录的 `mygo-iconify` 中，下次运行离线也能显示。API 是 Iconify 的：`https://api.iconify.design`，一个没有响应时依次换用 `https://api.simplesvg.com` 和 `https://api.unisvg.com`。如果都无法访问，比如在公司防火墙后面，就指定你自己的：

```go
iconify.SetAPI("https://icons.example.com") // a server of your own
iconify.SetClient(&http.Client{Transport: proxied})
iconify.SetCacheDir("") // keep nothing on disk
```

Iconify 的 [API 是开源的](https://iconify.design/docs/api/hosting.html)，可以自行托管。`iconify.Load(ctx, names...)` 在视图显示图标之前下载它们，并返回未能获取的图标的原因。

## SVG

`iconify.SVG(name)` 以 `*ui.SVG` 返回图标，用于 `ui.Image`、`Painter.Icon` 或 `SVG.Image`（比如菜单的图标）：在图标打包或加载之前返回 nil。多色图标集（如 `logos` 和 `twemoji`）用 `ui.Image` 以自己的颜色显示：

```go
ui.Image(iconify.SVG("logos:go")).Style(s.Width(76), s.Height(28))
```

名字保存在 signal 中的图标，在名字变化时重新创建：

```go
ui.DynamicOn(name.Get, func(n string) { iconify.Icon(n) })
```

`AddCollection` 添加一个 Iconify JSON 格式的自定义图标集，`Add` 添加单个图标。

不导入这个插件的应用不会为它付出代价。
