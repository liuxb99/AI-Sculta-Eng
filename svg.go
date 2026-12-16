package main

import (
	"fmt"
	"math"
	"strings"
)

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
	return r.Replace(s)
}

// writeSectionSVG renders one cross-section panel per structural type present
// (first station of each type), plus dimensions.
func (m *Model) writeSectionSVG() string {
	job := m.Job
	seen := map[SegType]bool{}
	var panelIdx []int
	for i, st := range m.Stations {
		if !seen[st.Type] {
			seen[st.Type] = true
			panelIdx = append(panelIdx, i)
		}
	}
	if len(panelIdx) == 0 && len(m.Stations) > 0 {
		panelIdx = []int{len(m.Stations) / 2}
	}
	const W = 920
	panelH := 320
	H := 70 + len(panelIdx)*panelH + 20
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="monospace">`, W, H, W, H)
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	fmt.Fprintf(&b, `<text x="20" y="30" font-size="18" font-weight="bold">AI-Sculta cross-sections: %s (EPSG:%d, m)</text>`, xmlEsc(job.Name), job.CRS.EPSG)
	halfW := job.Section.Width/2 + job.Section.Shoulder
	ext := halfW + math.Max(6, halfW*0.9)

	for pi, si := range panelIdx {
		st := m.Stations[si]
		y0 := 50 + pi*panelH
		// coordinate ranges
		zMin, zMax := math.Inf(1), math.Inf(-1)
		type gp struct{ o, z float64 }
		var ground []gp
		const GN = 41
		for k := 0; k < GN; k++ {
			o := -ext + 2*ext*float64(k)/float64(GN-1)
			x := st.X + st.NorX*o
			y := st.Y + st.NorY*o
			z := st.DrapedZ
			if m.DEM != nil {
				if v, ok := m.DEM.Sample(x, y); ok {
					z = v
				}
			}
			ground = append(ground, gp{o, z})
			zMin = math.Min(zMin, z)
			zMax = math.Max(zMax, z)
		}
		for _, z := range m.CrossZ[si] {
			zMin = math.Min(zMin, z-m.Job.Section.Thickness)
			zMax = math.Max(zMax, z)
		}
		if st.Type == SegTunnel {
			zMax = math.Max(zMax, st.CenterZ+halfW+job.Section.Shoulder+1)
		}
		pad := (zMax - zMin) * 0.15
		if pad < 0.5 {
			pad = 0.5
		}
		zMin -= pad
		zMax += pad
		// plot area
		px0, px1 := 70.0, float64(W-30)
		py0, py1 := float64(y0+30), float64(y0+panelH-50)
		sx := func(o float64) float64 { return px0 + (o+ext)/(2*ext)*(px1-px0) }
		sy := func(z float64) float64 { return py1 - (z-zMin)/(zMax-zMin)*(py1-py0) }
		fmt.Fprintf(&b, `<text x="20" y="%d" font-size="15" font-weight="bold">%s @ chainage %.2f m (station %d)</text>`,
			int(py0-10), strings.ToUpper(string(st.Type)), st.Chainage, si)
		// ground line
		var gb strings.Builder
		for i, p := range ground {
			if i == 0 {
				fmt.Fprintf(&gb, "M %.1f %.1f", sx(p.o), sy(p.z))
			} else {
				fmt.Fprintf(&gb, " L %.1f %.1f", sx(p.o), sy(p.z))
			}
		}
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="#8a6d3b" stroke-width="2" stroke-dasharray="6 3"/>`, gb.String())
		// ground fill
		fmt.Fprintf(&b, `<path d="%s L %.1f %.1f Z" fill="#e8e0cc" fill-opacity="0.55" stroke="none"/>`, gb.String(), sx(ext), py1)
		// vault for tunnel
		if st.Type == SegTunnel {
			R := halfW
			var vb strings.Builder
			for k := 0; k <= 24; k++ {
				th := math.Pi * float64(k) / 24
				o := -R * math.Cos(th)
				z := st.CenterZ + R*math.Sin(th)
				if k == 0 {
					fmt.Fprintf(&vb, "M %.1f %.1f", sx(o), sy(z))
				} else {
					fmt.Fprintf(&vb, " L %.1f %.1f", sx(o), sy(z))
				}
			}
			fmt.Fprintf(&b, `<path d="%s" fill="#d8cfc0" fill-opacity="0.45" stroke="#7a6a55" stroke-width="2.5"/>`, vb.String())
		}
		// piers for bridge
		if st.Type == SegBridge {
			off := (job.Section.Width / 2) / 2
			for _, o := range []float64{-off, off} {
				x := st.X + st.NorX*o
				y := st.Y + st.NorY*o
				gz := st.DrapedZ
				if m.DEM != nil {
					if v, ok := m.DEM.Sample(x, y); ok {
						gz = v
					}
				}
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="#9a9a96" stroke="#555"/>`,
					sx(o)-7, sy(st.CenterZ-job.Section.Thickness), 14.0, sy(gz)-sy(st.CenterZ-job.Section.Thickness))
			}
		}
		// road slab polygon
		var sb strings.Builder
		offs := m.Offsets
		for j, o := range offs {
			if j == 0 {
				fmt.Fprintf(&sb, "M %.1f %.1f", sx(o), sy(m.CrossZ[si][j]))
			} else {
				fmt.Fprintf(&sb, " L %.1f %.1f", sx(o), sy(m.CrossZ[si][j]))
			}
		}
		for j := len(offs) - 1; j >= 0; j-- {
			fmt.Fprintf(&sb, " L %.1f %.1f", sx(offs[j]), sy(m.CrossZ[si][j]-job.Section.Thickness))
		}
		sb.WriteString(" Z")
		fmt.Fprintf(&b, `<path d="%s" fill="#3a3a3c" stroke="#111" stroke-width="1.5"/>`, sb.String())
		// centerline marker
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#c0392b" stroke-width="1" stroke-dasharray="4 3"/>`,
			sx(0), py0, sx(0), py1)
		// dimension: carriageway width below axis
		dy := py1 + 18
		hw := job.Section.Width / 2
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.0f" x2="%.1f" y2="%.0f" stroke="#333"/><text x="%.1f" y="%.0f" font-size="12" text-anchor="middle">carriageway %.2f m (lane %.2f x%d) shoulder %.2f/side thickness %.2f</text>`,
			sx(-hw), dy, sx(hw), dy, sx(0), dy+14, job.Section.Width, job.Section.Lane, int(math.Round(job.Section.Width/job.Section.Lane)), job.Section.Shoulder, job.Section.Thickness)
		// axis labels
		fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="11">offset (m) -&gt;</text><text x="20" y="%.0f" font-size="11">z %.1f</text>`,
			px0+4, py1+34, py0+12, zMax)
	}
	fmt.Fprintf(&b, `<text x="20" y="%d" font-size="11">Dashed brown = DEM ground; black = pavement/deck slab; red dash = centerline. Bridge piers/tunnel vault shown where applicable.</text></svg>`, H-8)
	return b.String()
}
