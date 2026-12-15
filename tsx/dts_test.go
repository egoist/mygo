//go:build !mygo_noinspector

package tsx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/tsxgen"
	"github.com/egoist/mygo/ui"
)

type dtsItem struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type dtsMathService struct{}

func (dtsMathService) Add(a, b int) int                               { return a + b }
func (dtsMathService) SlowDouble(_ context.Context, n int) (int, error) { return n * 2, nil }
func (dtsMathService) MakeItem(id int, name string) dtsItem           { return dtsItem{ID: id, Name: name} }

type dtsCardProps struct {
	Heading string `json:"heading"`
	Value   string `json:"value,omitempty"`
}

func TestGenerateTSXTypesHook(t *testing.T) {
	app := New()
	defer app.Close()

	app.BindAs("Math", dtsMathService{})
	BindSignal(app, "count", ui.NewSignal(0))
	TypedComponent[dtsCardProps](app, "CustomCard", func(p Props) {})

	out := filepath.Join(t.TempDir(), "mygo.d.ts")
	if err := tsxgen.Write(out); err != nil {
		t.Fatalf("tsxgen.Write: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	dts := string(raw)
	for _, want := range []string{
		`/// <reference types="@egoist/mygo-tsx-types" />`,
		`declare module "mygo/go"`,
		`export namespace Math`,
		`export function add(arg0: number, arg1: number): number;`,
		`export function slowDouble(arg0: number): Promise<number>;`,
		`export interface dtsItem`,
		`export function CustomCard(props?: import("mygo/ui").ContainerProps & dtsCardProps): JSX.Element;`,
		`export interface dtsCardProps`,
		`"count": number;`,
	} {
		if !strings.Contains(dts, want) {
			t.Errorf("generated mygo.d.ts missing %q\ndts:\n%s", want, dts)
		}
	}
}
