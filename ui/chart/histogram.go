package chart

import "sort"

// Bin is an interval of a histogram and the number of samples in it.
type Bin struct {
	Lo, Hi float64
	Count  int
}

// Histogram counts samples in the bins defined by adjacent edges. Each
// bin includes its lower edge and excludes its upper edge, except that
// the last bin includes both edges. Empty bins are returned in order.
//
// Edges must be finite and strictly increasing, with at least two
// entries. Histogram returns nil for invalid edges. It ignores
// nonfinite samples and samples outside the outer edges.
func Histogram(samples, edges []float64) []Bin {
	if len(edges) < 2 {
		return nil
	}
	for i, edge := range edges {
		if !finiteScale(edge) || (i > 0 && edge <= edges[i-1]) {
			return nil
		}
	}

	bins := make([]Bin, len(edges)-1)
	for i := range bins {
		bins[i] = Bin{Lo: edges[i], Hi: edges[i+1]}
	}
	lo, hi := edges[0], edges[len(edges)-1]
	for _, sample := range samples {
		if !(lo <= sample && sample <= hi) {
			continue
		}
		// Search only the interior edges so the last bin includes hi.
		i := sort.Search(len(bins)-1, func(i int) bool { return sample < edges[i+1] })
		bins[i].Count++
	}
	return bins
}
