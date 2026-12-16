package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// DEM supports two modes, both from a plain x,y,h CSV:
//  - regular grid (nx*ny == n, uniform spacing): bilinear interpolation
//  - scattered points: inverse-distance-weighted (power 2, k=12 nearest)
// Column aliases: x|easting, y|northing, h|elevation_m|elev|z|elevation|height.

type DEM struct {
	Mode      string // "grid" | "scattered" | ""
	Points    [][3]float64
	xs, ys    []float64 // grid axes (grid mode)
	grid      [][]float64
	dx, dy    float64
	MinX      float64
	MinY      float64
	MaxX      float64
	MaxY      float64
	MinH      float64
	MaxH      float64
	OutCount  int // samples clamped / far (filled by Sample)
	SampleCnt int
}

func loadDEM(path string, nodata *float64) (*DEM, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("dem csv: %w", err)
	}
	if len(recs) < 2 {
		return nil, fmt.Errorf("dem csv %s has no data rows", path)
	}
	hdr := map[string]int{}
	for i, h := range recs[0] {
		hdr[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	find := func(names ...string) int {
		for _, n := range names {
			if i, ok := hdr[n]; ok {
				return i
			}
		}
		return -1
	}
	ix := find("x", "easting")
	iy := find("y", "northing")
	ih := find("h", "elevation_m", "elev", "z", "elevation", "height")
	if ix < 0 || iy < 0 || ih < 0 {
		return nil, fmt.Errorf("dem csv header must contain x,y,h (aliases easting/northing/elevation_m/elev/z allowed); got %v", recs[0])
	}
	d := &DEM{MinX: math.Inf(1), MinY: math.Inf(1), MinH: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1), MaxH: math.Inf(-1)}
	for _, rec := range recs[1:] {
		if len(rec) <= ix || len(rec) <= iy || len(rec) <= ih {
			continue
		}
		x, e1 := strconv.ParseFloat(strings.TrimSpace(rec[ix]), 64)
		y, e2 := strconv.ParseFloat(strings.TrimSpace(rec[iy]), 64)
		h, e3 := strconv.ParseFloat(strings.TrimSpace(rec[ih]), 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		if nodata != nil && h == *nodata {
			continue
		}
		if math.IsNaN(h) || math.IsInf(h, 0) {
			continue
		}
		d.Points = append(d.Points, [3]float64{x, y, h})
		d.MinX = math.Min(d.MinX, x)
		d.MaxX = math.Max(d.MaxX, x)
		d.MinY = math.Min(d.MinY, y)
		d.MaxY = math.Max(d.MaxY, y)
		d.MinH = math.Min(d.MinH, h)
		d.MaxH = math.Max(d.MaxH, h)
	}
	if len(d.Points) == 0 {
		return nil, fmt.Errorf("dem csv %s: no usable rows", path)
	}
	d.detectGrid()
	return d, nil
}

func uniqSorted(v []float64) []float64 {
	sort.Float64s(v)
	out := v[:0]
	for i, x := range v {
		if i == 0 || math.Abs(x-v[i-1]) > 1e-6 {
			out = append(out, x)
		}
	}
	return out
}

func (d *DEM) detectGrid() {
	xs := make([]float64, len(d.Points))
	ys := make([]float64, len(d.Points))
	for i, p := range d.Points {
		xs[i], ys[i] = p[0], p[1]
	}
	xs = uniqSorted(xs)
	ys = uniqSorted(ys)
	if len(xs) < 2 || len(ys) < 2 || len(xs)*len(ys) != len(d.Points) {
		d.Mode = "scattered"
		return
	}
	uniform := func(ax []float64) (float64, bool) {
		step := ax[1] - ax[0]
		if step <= 0 {
			return 0, false
		}
		for i := 1; i < len(ax); i++ {
			if math.Abs(ax[i]-ax[i-1]-step) > 1e-4*step+1e-9 {
				return 0, false
			}
		}
		return step, true
	}
	dx, ok1 := uniform(xs)
	dy, ok2 := uniform(ys)
	if !ok1 || !ok2 {
		d.Mode = "scattered"
		return
	}
	idx := map[[2]float64]int{}
	for _, p := range d.Points {
		idx[[2]float64{p[0], p[1]}] = 1
		_ = idx
	}
	xi := map[float64]int{}
	for i, x := range xs {
		xi[x] = i
	}
	yi := map[float64]int{}
	for i, y := range ys {
		yi[y] = i
	}
	d.grid = make([][]float64, len(ys))
	for i := range d.grid {
		d.grid[i] = make([]float64, len(xs))
	}
	for _, p := range d.Points {
		d.grid[yi[p[1]]][xi[p[0]]] = p[2]
	}
	d.xs, d.ys, d.dx, d.dy, d.Mode = xs, ys, dx, dy, "grid"
}

// Sample returns elevation at (x,y). ok=false only when no DEM.
// Edge clamping (grid) and far scattered samples increment OutCount.
func (d *DEM) Sample(x, y float64) (float64, bool) {
	if d == nil || len(d.Points) == 0 {
		return 0, false
	}
	d.SampleCnt++
	if d.Mode == "grid" {
		if x < d.xs[0] || x > d.xs[len(d.xs)-1] || y < d.ys[0] || y > d.ys[len(d.ys)-1] {
			d.OutCount++
		}
		fx := clamp((x-d.xs[0])/d.dx, 0, float64(len(d.xs)-1))
		fy := clamp((y-d.ys[0])/d.dy, 0, float64(len(d.ys)-1))
		ix := int(math.Floor(fx))
		iy := int(math.Floor(fy))
		if ix >= len(d.xs)-1 {
			ix = len(d.xs) - 2
		}
		if iy >= len(d.ys)-1 {
			iy = len(d.ys) - 2
		}
		if ix < 0 {
			ix = 0
		}
		if iy < 0 {
			iy = 0
		}
		tx := clamp(fx-float64(ix), 0, 1)
		ty := clamp(fy-float64(iy), 0, 1)
		v00 := d.grid[iy][ix]
		v10 := d.grid[iy][ix+1]
		v01 := d.grid[iy+1][ix]
		v11 := d.grid[iy+1][ix+1]
		return (v00*(1-tx)+v10*tx)*(1-ty) + (v01*(1-tx)+v11*tx)*ty, true
	}
	// scattered: brute-force k nearest IDW (datasets here are small)
	const k = 12
	type cand struct {
		dist2 float64
		h     float64
	}
	cands := make([]cand, 0, k+1)
	nearest2 := math.Inf(1)
	for _, p := range d.Points {
		dd := (p[0]-x)*(p[0]-x) + (p[1]-y)*(p[1]-y)
		if dd < nearest2 {
			nearest2 = dd
		}
		if dd < 1e-12 {
			return p[2], true
		}
		cands = append(cands, cand{dd, p[2]})
	}
	if math.Sqrt(nearest2) > 250 {
		d.OutCount++
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].dist2 < cands[j].dist2 })
	m := k
	if len(cands) < m {
		m = len(cands)
	}
	var num, den float64
	for i := 0; i < m; i++ {
		w := 1.0 / cands[i].dist2 // power 2
		num += w * cands[i].h
		den += w
	}
	return num / den, true
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
