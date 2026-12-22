# iconify

[Iconify](https://iconify.design)'s icons for
[MyGo](https://github.com/egoist/mygo) apps of native UI: more than
200,000 icons of 150 sets, each by its name, in the color of the text.

```go
import (
	"github.com/egoist/mygo/plugins/iconify"
	s "github.com/egoist/mygo/style"
)

iconify.Icon("lucide:house")
iconify.Icon("mdi:account").Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Danger))
```

Icons the `iconify` command bundles show at once and offline; any other
is downloaded from Iconify's API as it shows, and kept on disk:

```go
//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify
```

See [the documentation](../../docs/plugins/iconify.md), and
`examples/iconify`. The icons are their sets' authors', under each set's
license, which [Iconify lists](https://icon-sets.iconify.design).
