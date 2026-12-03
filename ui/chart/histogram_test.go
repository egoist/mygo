package chart

import (
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHistogram(t *testing.T) {
	edges := []float64{-2, 0, 1, 4, 6}
	samples := []float64{
		6, 0, math.NaN(), -2, 1, math.Nextafter(0, -1), 4, -1,
		math.Nextafter(1, 0), math.Inf(1), math.Inf(-1), -3, 7,
	}
	want := []Bin{{-2, 0, 3}, {0, 1, 2}, {1, 4, 1}, {4, 6, 2}}
	if got := Histogram(samples, edges); !slices.Equal(got, want) {
		t.Errorf("Histogram = %v, want %v", got, want)
	}
	if got := Histogram(nil, edges); !slices.Equal(got, []Bin{{-2, 0, 0}, {0, 1, 0}, {1, 4, 0}, {4, 6, 0}}) {
		t.Errorf("empty samples gave %v", got)
	}
	if got := Histogram([]float64{1, 2}, []float64{1, 2}); !slices.Equal(got, []Bin{{1, 2, 2}}) {
		t.Errorf("single bin missed an edge: %v", got)
	}
}

func TestHistogramInvalidEdges(t *testing.T) {
	for _, edges := range [][]float64{
		nil, {0}, {0, 1, 1}, {0, 2, 1}, {0, math.NaN()}, {0, math.Inf(1)},
	} {
		if got := Histogram([]float64{0}, edges); got != nil {
			t.Errorf("edges %v gave %v, want nil", edges, got)
		}
	}
}

func TestHistogramPlot(t *testing.T) {
	bins := Histogram([]float64{0, 0.5, 1, 2, 3}, []float64{0, 1, 3})
	x, y := NewLinear(0, 3), NewLinear(0, 4)
	labels := []string{"0 to 1", "1 to 3"}
	tt := ui.NewTester(func(c *ui.Context) {
		Plot(c, Axes{Left: y.Ticks(2), Bottom: x.Ticks(3)}, func(area ui.Element) {
			area.Label("plot")
			for i, bin := range bins {
				Rect(c, x.Span(bin.Lo, bin.Hi), y.Span(0, float64(bin.Count))).
					Background(ui.RGB(30, 80, 180)).Label(labels[i])
			}
		}).Fill()
	}, 360, 200)
	plot, ok := tt.Find("plot")
	if !ok {
		t.Fatal("missing plot")
	}
	left, okLeft := tt.Find(labels[0])
	right, okRight := tt.Find(labels[1])
	if !okLeft || !okRight {
		t.Fatal("missing histogram bars")
	}
	for _, pair := range [][2]float32{
		{left.X, plot.X}, {left.W, plot.W / 3}, {right.X, left.X + left.W},
		{right.X + right.W, plot.X + plot.W}, {left.H, plot.H / 2},
		{right.H, plot.H * 0.75}, {left.Y + left.H, plot.Y + plot.H},
		{right.Y + right.H, plot.Y + plot.H},
	} {
		if math.Abs(float64(pair[0]-pair[1])) > 1 {
			t.Errorf("bar geometry %v, %v in %v: got %g, want %g", left, right, plot, pair[0], pair[1])
		}
	}
}
