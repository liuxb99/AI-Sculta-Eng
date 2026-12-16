package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Real design profile + crossfall from AI-CivilCAD 26106_xsection_overlay:
// design_elevations.csv (station_m, design_centre_elev_m_published, from
// vertical-curve parabola) and crossfall.csv (left/right_crossfall_pct).
// Formula (csv header): z(off)=centre + left%/100*off (off<0) | centre - right%/100*off (off>0)

type DesignProfile struct {
	Stations []float64
	Centre   []float64
}

func loadDesignProfile(path string) (*DesignProfile, error) {
	rows, err := readCSVMaps(path)
	if err != nil {
		return nil, err
	}
	type pair struct{ s, z float64 }
	var pairs []pair
	for _, r := range rows {
		s, e1 := f64(r, "station_m")
		z, e2 := f64(r, "design_centre_elev_m_published")
		if e1 != nil || e2 != nil {
			z, e2 = f64(r, "design_centre_elev_m_parabola")
		}
		if e1 == nil && e2 == nil {
			pairs = append(pairs, pair{s, z})
		}
	}
	if len(pairs) < 2 {
		return nil, fmt.Errorf("design profile %s: <2 usable stations", path)
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].s < pairs[j].s })
	p := &DesignProfile{}
	for _, pr := range pairs {
		p.Stations = append(p.Stations, pr.s)
		p.Centre = append(p.Centre, pr.z)
	}
	return p, nil
}

func (p *DesignProfile) sample(s float64) (float64, bool) {
	if s < p.Stations[0] || s > p.Stations[len(p.Stations)-1] {
		return 0, false
	}
	i := sort.Search(len(p.Stations), func(i int) bool { return p.Stations[i] >= s })
	if i == 0 {
		return p.Centre[0], true
	}
	if i >= len(p.Stations) {
		return p.Centre[len(p.Centre)-1], true
	}
	t := (s - p.Stations[i-1]) / (p.Stations[i] - p.Stations[i-1])
	return p.Centre[i-1] + (p.Centre[i]-p.Centre[i-1])*t, true
}

type Crossfall struct {
	Stations []float64
	LeftPct  []float64
	RightPct []float64
}

func loadCrossfall(path string) (*Crossfall, error) {
	rows, err := readCSVMaps(path)
	if err != nil {
		return nil, err
	}
	c := &Crossfall{}
	type row struct{ s, l, r float64 }
	var rs []row
	for _, m := range rows {
		s, e1 := f64(m, "station_m")
		l, e2 := f64(m, "left_crossfall_pct")
		r, e3 := f64(m, "right_crossfall_pct")
		if e1 == nil && e2 == nil && e3 == nil {
			rs = append(rs, row{s, l, r})
		}
	}
	if len(rs) < 2 {
		return nil, fmt.Errorf("crossfall %s: <2 usable stations", path)
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].s < rs[j].s })
	for _, r := range rs {
		c.Stations = append(c.Stations, r.s)
		c.LeftPct = append(c.LeftPct, r.l)
		c.RightPct = append(c.RightPct, r.r)
	}
	return c, nil
}

func (c *Crossfall) sample(s float64) (leftPct, rightPct float64, ok bool) {
	if s < c.Stations[0] || s > c.Stations[len(c.Stations)-1] {
		return 0, 0, false
	}
	i := sort.Search(len(c.Stations), func(i int) bool { return c.Stations[i] >= s })
	if i == 0 {
		return c.LeftPct[0], c.RightPct[0], true
	}
	if i >= len(c.Stations) {
		return c.LeftPct[len(c.LeftPct)-1], c.RightPct[len(c.RightPct)-1], true
	}
	t := (s - c.Stations[i-1]) / (c.Stations[i] - c.Stations[i-1])
	return c.LeftPct[i-1] + (c.LeftPct[i]-c.LeftPct[i-1])*t,
		c.RightPct[i-1] + (c.RightPct[i]-c.RightPct[i-1])*t, true
}

func readCSVMaps(path string) ([]map[string]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) < 2 {
		return nil, fmt.Errorf("%s: no rows", path)
	}
	hdr := map[string]int{}
	for i, h := range recs[0] {
		hdr[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	var out []map[string]float64
	for _, rec := range recs[1:] {
		m := map[string]float64{}
		for name, i := range hdr {
			if i < len(rec) {
				if v, err := strconv.ParseFloat(strings.TrimSpace(rec[i]), 64); err == nil {
					m[name] = v
				}
			}
		}
		out = append(out, m)
	}
	return out, nil
}

func f64(m map[string]float64, k string) (float64, error) {
	v, ok := m[k]
	if !ok {
		return 0, fmt.Errorf("missing %s", k)
	}
	return v, nil
}
