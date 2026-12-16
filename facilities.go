package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// ---------- surface interpolation across the template ----------

// surfZ returns final surface z at station i, offset o (piecewise-linear over
// template columns, extrapolated with the end slope beyond the edges).
func (m *Model) surfZ(i int, o float64) float64 {
	offs := m.Offsets
	row := m.CrossZ[i]
	n := len(offs)
	if o <= offs[0] {
		if n < 2 {
			return row[0]
		}
		slope := (row[1] - row[0]) / (offs[1] - offs[0])
		return row[0] + slope*(o-offs[0])
	}
	if o >= offs[n-1] {
		slope := (row[n-1] - row[n-2]) / (offs[n-1] - offs[n-2])
		return row[n-1] + slope*(o-offs[n-1])
	}
	for j := 0; j+1 < n; j++ {
		if o >= offs[j] && o <= offs[j+1] {
			t := (o - offs[j]) / (offs[j+1] - offs[j])
			return row[j] + (row[j+1]-row[j])*t
		}
	}
	return row[0]
}

// frameAt interpolates station frame at absolute chainage sAbs.
func (m *Model) frameAt(sAbs float64) (x, y, dx, dy, nx, ny float64, i0, i1 int, t float64) {
	st := m.Stations
	if sAbs <= st[0].Chainage {
		s0 := st[0]
		return s0.X, s0.Y, s0.DirX, s0.DirY, s0.NorX, s0.NorY, 0, 0, 0
	}
	if sAbs >= st[len(st)-1].Chainage {
		s0 := st[len(st)-1]
		return s0.X, s0.Y, s0.DirX, s0.DirY, s0.NorX, s0.NorY, len(st) - 1, len(st) - 1, 0
	}
	lo, hi := 0, len(st)-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if st[mid].Chainage <= sAbs {
			lo = mid
		} else {
			hi = mid
		}
	}
	a, b := st[lo], st[hi]
	t = (sAbs - a.Chainage) / (b.Chainage - a.Chainage)
	lerp := func(u, v float64) float64 { return u + (v-u)*t }
	return lerp(a.X, b.X), lerp(a.Y, b.Y), lerp(a.DirX, b.DirX), lerp(a.DirY, b.DirY),
		lerp(a.NorX, b.NorX), lerp(a.NorY, b.NorY), lo, hi, t
}

func (m *Model) surfZAtChainage(sAbs, o float64) float64 {
	_, _, _, _, _, _, i0, i1, t := m.frameAt(sAbs)
	return m.surfZ(i0, o) + (m.surfZ(i1, o)-m.surfZ(i0, o))*t
}

// ---------- DWG pier segments ----------

type PierSegment struct {
	X1, Y1, X2, Y2 float64
	Handle         string
}

func loadPierSegments(path string) ([]PierSegment, error) {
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
	var out []PierSegment
	for _, rec := range recs {
		if len(rec) < 4 {
			continue
		}
		vals := make([]float64, 4)
		ok := true
		for i := 0; i < 4; i++ {
			v, e := strconv.ParseFloat(strings.TrimSpace(rec[i]), 64)
			if e != nil {
				ok = false
				break
			}
			vals[i] = v
		}
		if !ok {
			continue
		}
		h := ""
		if len(rec) >= 5 {
			h = strings.TrimSpace(rec[4])
		}
		out = append(out, PierSegment{vals[0], vals[1], vals[2], vals[3], h})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("pier csv %s: no segments", path)
	}
	return out, nil
}

// buildAbutments adds cantilever abutments (東富田橋 calc-sheet dims) at both
// ends of a bridge run: total height 9.9 = footing 2.5 + stem 4.9 + backwall 2.5,
// backwall 0.4 thick, stem base 1.6 wide, toe/heel 2.5 each, transverse length 10 m,
// bearing setback from backwall face 0.45 m. Source: BridgeModeler
// evidence/r19-real-case/source.md (橋台及基樁計算書1100112).
func (m *Model) buildAbutments(mesh *Mesh, a, b int) {
	if b-a < 2 {
		return
	}
	prof := [][2]float64{ // (along from backwall face toward approach, z from footing bottom)
		{0, 9.9}, {0.4, 9.9}, {0.4, 7.4}, {2.0, 2.5}, {4.5, 2.5}, {4.5, 0}, {-2.1, 0}, {-2.1, 2.5}, {0, 2.5},
	}
	place := func(st Station, dirSign float64) {
		if m.Job.CutWindow != nil && !inWin(st.Chainage, m.Job.CutWindow.From, m.Job.CutWindow.To) {
			return
		}
		tmp := &Mesh{Name: mesh.Name, Material: mesh.Material}
		mesh, origMesh := tmp, mesh
		defer func() {
			tmp.ensureOutward()
			base := int32(len(origMesh.Verts))
			origMesh.Verts = append(origMesh.Verts, tmp.Verts...)
			for _, f := range tmp.Faces {
				origMesh.Faces = append(origMesh.Faces, [3]int32{f[0] + base, f[1] + base, f[2] + base})
			}
		}()
		zTop := st.CenterZ
		zBase := zTop - 9.9
		cx := st.X - st.DirX*dirSign*0.45
		cy := st.Y - st.DirY*dirSign*0.45
		// along axis: for start abutment dirSign=-1 (approach behind = -dir), end +1
		ax, ay := st.DirX*dirSign, st.DirY*dirSign
		var ids [2][]int32
		for e, o := range []float64{-5, 5} {
			ids[e] = make([]int32, len(prof))
			for j, p := range prof {
				x := cx + ax*p[0] + st.NorX*o
				y := cy + ay*p[0] + st.NorY*o
				ids[e][j] = mesh.v(x, y, zBase+p[1])
			}
		}
		np := len(prof)
		for j := 0; j < np; j++ {
			jj := (j + 1) % np
			mesh.quad(ids[0][j], ids[0][jj], ids[1][jj], ids[1][j])
		}
		// End caps by ear-clipping (profile is concave at the toe/front
		// corner; a centroid fan self-intersects there and exact kernels
		// such as Rust Sculta reject the shell — found by consumer spike).
		for e := 0; e < 2; e++ {
			for _, t := range earClipPolygon(prof) {
				if e == 0 {
					mesh.Faces = append(mesh.Faces, [3]int32{ids[e][t[0]], ids[e][t[1]], ids[e][t[2]]})
				} else {
					mesh.Faces = append(mesh.Faces, [3]int32{ids[e][t[0]], ids[e][t[2]], ids[e][t[1]]})
				}
			}
		}
		m.Stats.AbutmentCount++
	}
	place(m.Stations[a], -1)
	place(m.Stations[b-1], +1)
}

// earClipPolygon triangulates a simple polygon (no holes) by ear clipping.
// Returns index triples into poly, CCW in poly coordinates.
func earClipPolygon(poly [][2]float64) [][3]int {
	n := len(poly)
	if n < 3 {
		return nil
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	var area2 float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		area2 += poly[i][0]*poly[j][1] - poly[j][0]*poly[i][1]
	}
	if area2 < 0 {
		for l, r := 0, n-1; l < r; l, r = l+1, r-1 {
			idx[l], idx[r] = idx[r], idx[l]
		}
	}
	cross := func(a, b, c [2]float64) float64 { // (b-a)x(c-a)
		return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
	}
	inTri := func(p, a, b, c [2]float64) bool {
		// boundary-inclusive: a vertex lying on an ear edge blocks the ear
		d1 := cross(a, b, p)
		d2 := cross(b, c, p)
		d3 := cross(c, a, p)
		return d1 >= -1e-9 && d2 >= -1e-9 && d3 >= -1e-9
	}
	var tris [][3]int
	guard := 0
	for len(idx) > 3 {
		guard++
		if guard > 10000 {
			break
		}
		clipped := false
		for k := 0; k < len(idx); k++ {
			ip := idx[(k+len(idx)-1)%len(idx)]
			ic := idx[k]
			in := idx[(k+1)%len(idx)]
			a, b, c := poly[ip], poly[ic], poly[in]
			if cross(a, b, c) <= 1e-12 {
				continue // reflex or degenerate: not an ear tip
			}
			ear := true
			for _, j := range idx {
				if j == ip || j == ic || j == in {
					continue
				}
				if inTri(poly[j], a, b, c) {
					ear = false
					break
				}
			}
			if ear {
				tris = append(tris, [3]int{ip, ic, in})
				idx = append(idx[:k], idx[k+1:]...)
				clipped = true
				break
			}
		}
		if !clipped {
			break
		}
	}
	if len(idx) == 3 {
		tris = append(tris, [3]int{idx[0], idx[1], idx[2]})
	}
	return tris
}

func (m *Model) buildDWGPiers(piers *Mesh, a, b int) {
	job := m.Job
	thick := 1.2
	if job.BridgePiers != nil && job.BridgePiers.ThicknessM > 0 {
		thick = job.BridgePiers.ThicknessM
	}
	lo := m.Stations[a].Chainage
	hi := m.Stations[b-1].Chainage
	for _, seg := range m.PierSites {
		mx, my := (seg.X1+seg.X2)/2, (seg.Y1+seg.Y2)/2
		// nearest station
		bi, bd := -1, math.Inf(1)
		for i := a; i < b; i++ {
			d := math.Hypot(m.Stations[i].X-mx, m.Stations[i].Y-my)
			if d < bd {
				bd, bi = d, i
			}
		}
		if bi < 0 || bd > 30 {
			continue
		}
		st := m.Stations[bi]
		if st.Chainage < lo-1 || st.Chainage > hi+1 {
			continue
		}
		if job.CutWindow != nil && !inWin(st.Chainage, job.CutWindow.From, job.CutWindow.To) {
			continue
		}
		ground := st.DrapedZ
		if m.DEM != nil {
			// Foundation ground = lowest DEM within the 15x15 m pier vicinity
			// (riverbank/valley floor spots exist off the road corridor; a
			// centre-point IDW would smooth them back up to road surface).
			best := math.Inf(1)
			for ix := -2; ix <= 2; ix++ {
				for iy := -2; iy <= 2; iy++ {
					if z, ok := m.DEM.Sample(mx+float64(ix)*3.75, my+float64(iy)*3.75); ok && z < best {
						best = z
					}
				}
			}
			if !math.IsInf(best, 1) {
				ground = best
			}
		}
		zTop := st.CenterZ - job.Section.Thickness
		zBot := ground - 0.5
		if zTop-zBot < 0.5 {
			m.Stats.PierSkippedShort++
			continue
		}
		ux, uy := seg.X2-seg.X1, seg.Y2-seg.Y1
		ul := math.Hypot(ux, uy)
		if ul < 1e-9 {
			continue
		}
		ux, uy = ux/ul, uy/ul
		vx, vy := -uy, ux
		piers.box(mx, my, ux, uy, vx, vy, ul/2, thick/2, zBot, zTop)
		m.Stats.DWGPierCount++
		m.Stats.PierCount++
		if hh := zTop - ground; hh > m.Stats.MaxPierHeightM {
			m.Stats.MaxPierHeightM = hh
		}
	}
}

// ---------- facility sweep helpers ----------

func sideSign(side string) float64 {
	if strings.EqualFold(strings.TrimSpace(side), "left") {
		return -1
	}
	return +1 // right (default): offsets positive
}

func inWin(ch, from, to float64) bool {
	if from == 0 && to == 0 {
		return true
	}
	if from != 0 && ch < from {
		return false
	}
	if to != 0 && ch > to {
		return false
	}
	return true
}

// sweepClosed sweeps a closed (offset,z) profile along station indices.
// shiftOut is metres along the outward side direction (sideSign * Nor), shiftUp vertical.
func (m *Model) sweepClosed(mesh *Mesh, idxs []int, side float64, shiftOut, shiftUp float64, profile func(i int) [][2]float64) {
	if len(idxs) < 2 {
		return
	}
	ids := make([][]int32, len(idxs))
	for k, i := range idxs {
		st := m.Stations[i]
		prof := profile(i)
		ids[k] = make([]int32, len(prof))
		for j, p := range prof {
			o := p[0] + side*shiftOut
			x := st.X + st.NorX*o
			y := st.Y + st.NorY*o
			ids[k][j] = mesh.v(x, y, p[1]+shiftUp)
		}
	}
	np := len(ids[0])
	for k := 0; k+1 < len(idxs); k++ {
		for j := 0; j < np; j++ {
			jj := (j + 1) % np
			mesh.quad(ids[k][j], ids[k+1][j], ids[k+1][jj], ids[k][jj])
		}
	}
	// end caps as fans around profile centroid
	for _, endK := range []int{0, len(idxs) - 1} {
		i := idxs[endK]
		st := m.Stations[i]
		prof := profile(i)
		var co, cz float64
		for _, p := range prof {
			co += p[0]
			cz += p[1]
		}
		co /= float64(len(prof))
		cz /= float64(len(prof))
		oo := co + side*shiftOut
		c := mesh.v(st.X+st.NorX*oo, st.Y+st.NorY*oo, cz+shiftUp)
		for j := 0; j < np; j++ {
			jj := (j + 1) % np
			if endK == 0 {
				mesh.Faces = append(mesh.Faces, [3]int32{c, ids[endK][j], ids[endK][jj]})
			} else {
				mesh.Faces = append(mesh.Faces, [3]int32{c, ids[endK][jj], ids[endK][j]})
			}
		}
	}
}

// sweepOpen sweeps an open profile (offset,z list, increasing offset order for up-facing quads).
func (m *Model) sweepOpen(mesh *Mesh, idxs []int, side float64, shiftOut, shiftUp float64, profile func(i int) [][2]float64) {
	if len(idxs) < 2 {
		return
	}
	ids := make([][]int32, len(idxs))
	for k, i := range idxs {
		st := m.Stations[i]
		prof := profile(i)
		ids[k] = make([]int32, len(prof))
		for j, p := range prof {
			o := p[0] + side*shiftOut
			ids[k][j] = mesh.v(st.X+st.NorX*o, st.Y+st.NorY*o, p[1]+shiftUp)
		}
	}
	np := len(ids[0])
	for k := 0; k+1 < len(idxs); k++ {
		for j := 0; j+1 < np; j++ {
			mesh.quad(ids[k][j], ids[k+1][j], ids[k+1][j+1], ids[k][j+1])
		}
	}
}

func (m *Model) roadIdxs(from, to float64) []int {
	var out []int
	for i, st := range m.Stations {
		if st.Type != SegRoad && st.Type != SegCulvert {
			continue
		}
		if !inWin(st.Chainage, from, to) {
			continue
		}
		if m.Job.CutWindow != nil && !inWin(st.Chainage, m.Job.CutWindow.From, m.Job.CutWindow.To) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (m *Model) slabPresent() bool {
	if m.Job.Structures == nil || m.Job.Structures.SlabCantilever == nil {
		return false
	}
	if m.Job.Condition != "improved" {
		return false
	}
	return m.Job.ConstructionStage != "stage1"
}

func (m *Model) edgeOffsets() (edgeL, edgeR float64) {
	if m.Job.Section.LeftEdge > 0 && m.Job.Section.RightEdge > 0 {
		return -m.Job.Section.LeftEdge, m.Job.Section.RightEdge
	}
	hw := m.Job.Section.Width / 2
	return -hw, hw
}

func explodedShift(job *Job, meshName string) (float64, float64) {
	if !job.Exploded {
		return 0, 0
	}
	switch meshName {
	case "cantilever_slab":
		return 1.5, 1.2
	case "ac_overlay":
		return 1.5, 1.21
	case "retaining_wall":
		return 0, -1.5
	case "drainage_ditch":
		return 1.0, -0.5
	case "guardrail":
		return 2.2, 1.8
	}
	return 0, 0
}

// terrainZAt finds z of terrain mesh at (x,y) by barycentric interpolation;
// found=false when the point lies in a carved corridor hole.
func terrainZAt(tm *Mesh, x, y float64) (float64, bool) {
	for _, f := range tm.Faces {
		a, b, c := tm.Verts[f[0]], tm.Verts[f[1]], tm.Verts[f[2]]
		if x < math.Min(a[0], math.Min(b[0], c[0])) || x > math.Max(a[0], math.Max(b[0], c[0])) ||
			y < math.Min(a[1], math.Min(b[1], c[1])) || y > math.Max(a[1], math.Max(b[1], c[1])) {
			continue
		}
		v0x, v0y := b[0]-a[0], b[1]-a[1]
		v1x, v1y := c[0]-a[0], c[1]-a[1]
		v2x, v2y := x-a[0], y-a[1]
		den := v0x*v1y-v1x*v0y
		if math.Abs(den) < 1e-12 {
			continue
		}
		u := (v2x*v1y - v1x*v2y) / den
		v := (v0x*v2y - v2x*v0y) / den
		if u >= -1e-9 && v >= -1e-9 && u+v <= 1+1e-9 {
			return a[2] + u*(b[2]-a[2]) + v*(c[2]-a[2]), true
		}
	}
	return 0, false
}

// computeEdgeClearance implements F §13 edge self-check: road-top and marking
// samples vs the terrain MESH (in-model burial), reporting frac(<-0.6m).
func (m *Model) computeEdgeClearance() {
	var tm *Mesh
	for _, mm := range m.Meshes {
		if mm.Name == "terrain" {
			tm = mm
		}
	}
	if tm == nil || len(m.Stations) < 2 {
		return
	}
	m.Stats.EdgeHasData = true
	m.Stats.EdgeRoadMinDiff = math.Inf(1)
	m.Stats.EdgeMarkMinDiff = math.Inf(1)
	edgeL, edgeR := m.edgeOffsets()
	type agg struct {
		samples, below, carved int
		minDiff                float64
	}
	roadAgg := agg{minDiff: math.Inf(1)}
	markAgg := agg{minDiff: math.Inf(1)}
	probe := func(x, y, roadZ float64, a *agg) {
		tz, found := terrainZAt(tm, x, y)
		if !found {
			a.carved++
			return
		}
		d := roadZ - tz
		a.samples++
		if d < a.minDiff {
			a.minDiff = d
		}
		if d < -0.6 {
			a.below++
		}
	}
	corner := func(i, j int) (float64, float64, float64) {
		st := m.Stations[i]
		o := m.Offsets[j]
		return st.X + st.NorX*o, st.Y + st.NorY*o, m.CrossZ[i][j]
	}
	for i := 0; i+1 < len(m.Stations); i++ {
		if m.Stations[i].Type != SegRoad && m.Stations[i].Type != SegCulvert {
			continue
		}
		for j := 0; j+1 < len(m.Offsets); j++ {
			x1, y1, z1 := corner(i, j)
			x2, y2, z2 := corner(i, j+1)
			x3, y3, z3 := corner(i+1, j)
			x4, y4, z4 := corner(i+1, j+1)
			probe((x1+x2+x3+x4)/4, (y1+y2+y3+y4)/4, (z1+z2+z3+z4)/4, &roadAgg)
		}
	}
	markOffs := []float64{edgeL + 0.2, edgeR - 0.2}
	if m.Job.Section.Lane > 0 {
		for k := 1; ; k++ {
			o := edgeL + float64(k)*m.Job.Section.Lane
			if o >= edgeR-0.01 {
				break
			}
			markOffs = append(markOffs, o)
		}
	}
	for i, st := range m.Stations {
		if st.Type != SegRoad && st.Type != SegCulvert {
			continue
		}
		for _, o := range markOffs {
			probe(st.X+st.NorX*o, st.Y+st.NorY*o, m.surfZ(i, o)+0.02, &markAgg)
		}
	}
	// frac denominator includes carved samples (over the carved hole = not buried)
	if tot := roadAgg.samples + roadAgg.carved; tot > 0 {
		m.Stats.EdgeRoadSamples = roadAgg.samples
		m.Stats.EdgeRoadCarved = roadAgg.carved
		m.Stats.EdgeRoadMinDiff = roadAgg.minDiff
		m.Stats.EdgeRoadFracBelow06 = float64(roadAgg.below) / float64(tot)
	}
	if tot := markAgg.samples + markAgg.carved; tot > 0 {
		m.Stats.EdgeMarkSamples = markAgg.samples
		m.Stats.EdgeMarkCarved = markAgg.carved
		m.Stats.EdgeMarkMinDiff = markAgg.minDiff
		m.Stats.EdgeMarkFracBelow06 = float64(markAgg.below) / float64(tot)
	}
}

func (m *Model) buildFacilities(addMesh func(*Mesh)) {
	job := m.Job
	if job.Structures == nil && job.Facilities == nil {
		return
	}
	edgeL, edgeR := m.edgeOffsets()
	slabOn := m.slabPresent()

	// --- existing retaining wall ---
	if job.Structures != nil && job.Structures.WallExisting != nil {
		w := job.Structures.WallExisting
		side := sideSign(w.Side)
		face := side * w.FaceOffsetM
		if w.FaceOffsetM == 0 {
			// default: at ditch outer if ditch declared, else at pavement edge + 0.78 (template ditch outer)
			face = edgeR + 0.78
			if side < 0 {
				face = edgeL - 0.78
			}
			if job.Facilities != nil && job.Facilities.DrainageDitch != nil {
				face = side * job.Facilities.DrainageDitch.OuterOffsetM
			}
		}
		idxs := m.roadIdxs(w.FromChainage, w.ToChainage)
		mesh := &Mesh{Name: "retaining_wall", Material: "concrete"}
		so, su := explodedShift(job, "retaining_wall")
		var slab *SlabCantilever
		if job.Structures != nil {
			slab = job.Structures.SlabCantilever
		}
		m.sweepClosed(mesh, idxs, side, so, su, func(i int) [][2]float64 {
			var zTop float64
			if slabOn && slab != nil {
				zTop = m.surfZ(i, face) - slab.ThicknessM
			} else {
				zTop = m.surfZ(i, face)
			}
			topBack := face + side*w.ThicknessM
			zBot := zTop - w.HeightM
			if w.BackSlopeM > 0 {
				// trapezoidal gravity-wall profile: top thickness, then back
				// slope out to total base width (measured DC00 section)
				return [][2]float64{{face, zTop}, {topBack, zTop}, {face + side*w.BackSlopeM, zBot}, {face, zBot}}
			}
			return [][2]float64{{face, zTop}, {topBack, zTop}, {topBack, zBot}, {face, zBot}}
		})
		mesh.ensureOutward()
		addMesh(mesh)
	}

	// --- cantilever slab (improved stage2 / final) ---
	if slabOn {
		s := job.Structures.SlabCantilever
		side := sideSign(s.Side)
		inner := edgeR
		if side < 0 {
			inner = edgeL
		}
		outer := inner + side*s.CantileverWidthM
		idxs := m.roadIdxs(s.FromChainage, s.ToChainage)
		mesh := &Mesh{Name: "cantilever_slab", Material: "concrete"}
		so, su := explodedShift(job, "cantilever_slab")
		m.sweepClosed(mesh, idxs, side, so, su, func(i int) [][2]float64 {
			zi := m.surfZ(i, inner)
			zo := m.surfZ(i, outer)
			return [][2]float64{{inner, zi}, {outer, zo}, {outer, zo - s.ThicknessM}, {inner, zi - s.ThicknessM}}
		})
		mesh.ensureOutward()
		addMesh(mesh)
		if job.FinalState {
			ac := &Mesh{Name: "ac_overlay", Material: "asphalt"}
			so2, su2 := explodedShift(job, "ac_overlay")
			m.sweepOpen(ac, idxs, side, so2, su2, func(i int) [][2]float64 {
				a, b := inner, outer
				if a > b {
					a, b = b, a
				}
				return [][2]float64{{a, m.surfZ(i, a) + 0.01}, {b, m.surfZ(i, b) + 0.01}}
			})
			addMesh(ac)
		}
	}

	// --- planted rebar dowels (improved works) ---
	if job.Structures != nil && job.Structures.RebarDowel != nil && job.Condition == "improved" {
		r := job.Structures.RebarDowel
		side := sideSign(r.Side)
		face := side * 6.207 // overwritten below when wall declared
		if job.Structures.WallExisting != nil && job.Structures.WallExisting.FaceOffsetM > 0 {
			face = side * job.Structures.WallExisting.FaceOffsetM
		} else if job.Facilities != nil && job.Facilities.DrainageDitch != nil {
			face = side * job.Facilities.DrainageDitch.OuterOffsetM
		}
		var slab *SlabCantilever
		if job.Structures != nil {
			slab = job.Structures.SlabCantilever
		}
		protrude := 0.7
		if slab != nil {
			protrude = slab.CantileverWidthM - 0.8
			if protrude < 0.2 {
				protrude = 0.2
			}
		}
		oStart := face + side*r.EmbedmentM // inside wall
		oTip := face - side*protrude
		oC := (oStart + oTip) / 2
		rodLen := math.Abs(oStart - oTip)
		dia := r.DiameterMM / 1000.0
		mesh := &Mesh{Name: "rebar_dowel", Material: "steel"}
		from, to := r.FromChainage, r.ToChainage
		var slabFrom, slabTo float64
		if slab != nil {
			slabFrom, slabTo = slab.FromChainage, slab.ToChainage
		}
		_ = slabFrom
		_ = slabTo
		ch0 := job.ChainageStartM
		ch1 := m.Stations[len(m.Stations)-1].Chainage
		if from == 0 {
			from = ch0
		}
		if to == 0 {
			to = ch1
		}
		for sAbs := from; sAbs <= to+1e-9; sAbs += r.SpacingM {
			if job.CutWindow != nil && !inWin(sAbs, job.CutWindow.From, job.CutWindow.To) {
				continue
			}
			x, y, dx, dy, nx, ny, _, _, _ := m.frameAt(sAbs)
			// only on road stations
			_, _, _, _, _, _, i0, i1, t := m.frameAt(sAbs)
			typ := m.Stations[i0].Type
			if t > 0.5 {
				typ = m.Stations[i1].Type
			}
			if typ != SegRoad && typ != SegCulvert {
				continue
			}
			zC := m.surfZAtChainage(sAbs, face) - 0.15
			if slabOn && slab != nil {
				zC = m.surfZAtChainage(sAbs, face) - slab.ThicknessM/2
			}
			cx := x + nx*oC
			cy := y + ny*oC
			mesh.box(cx, cy, dx, dy, nx, ny, dia/2, rodLen/2, zC-dia/2, zC+dia/2)
			m.Stats.DowelCount++
		}
		mesh.ensureOutward()
		addMesh(mesh)
	}

	// --- drainage ditch (right template default) ---
	if job.Facilities != nil && job.Facilities.DrainageDitch != nil {
		d := job.Facilities.DrainageDitch
		side := sideSign(d.Side)
		idxs := m.roadIdxs(d.FromChainage, d.ToChainage)
		// exclude stations covered by cantilever slab (ditch covered by slab there)
		var slab *SlabCantilever
		if job.Structures != nil {
			slab = job.Structures.SlabCantilever
		}
		var filt []int
		for _, i := range idxs {
			if slabOn && slab != nil && inWin(m.Stations[i].Chainage, slab.FromChainage, slab.ToChainage) {
				continue
			}
			filt = append(filt, i)
		}
		mesh := &Mesh{Name: "drainage_ditch", Material: "concrete_dark"}
		so, su := explodedShift(job, "drainage_ditch")
		m.sweepOpen(mesh, filt, side, so, su, func(i int) [][2]float64 {
			eO := side * d.EdgeOffsetM
			iO := side * d.InvertOffsetM
			oO := side * d.OuterOffsetM
			pts := [][2]float64{
				{eO, m.surfZ(i, eO)},
				{iO, m.surfZ(i, iO) - d.DepthM},
				{oO, m.surfZ(i, oO)},
			}
			if side < 0 {
				pts[0], pts[2] = pts[2], pts[0]
			}
			return pts
		})
		addMesh(mesh)
	}

	// --- guardrail (Jersey-type profile, declared height) ---
	if job.Facilities != nil && job.Facilities.Guardrail != nil {
		g := job.Facilities.Guardrail
		mesh := &Mesh{Name: "guardrail", Material: "concrete"}
		so, su := explodedShift(job, "guardrail")
		var slab *SlabCantilever
		if job.Structures != nil {
			slab = job.Structures.SlabCantilever
		}
		sides := []float64{+1, -1}
		if strings.EqualFold(g.Side, "left") {
			sides = []float64{-1}
		} else if strings.EqualFold(g.Side, "right") {
			sides = []float64{+1}
		}
		for _, side := range sides {
			idxs := m.roadIdxs(g.FromChainage, g.ToChainage)
			m.sweepClosed(mesh, idxs, side, so, su, func(i int) [][2]float64 {
				var oBase float64
				finalOnSlab := job.FinalState && slabOn && slab != nil && side == sideSign(slab.Side) &&
					inWin(m.Stations[i].Chainage, slab.FromChainage, slab.ToChainage)
				if finalOnSlab {
					inner := edgeR
					if side < 0 {
						inner = edgeL
					}
					oBase = inner + side*slab.CantileverWidthM - side*g.InsetM
				} else if side > 0 {
					oBase = edgeR - g.InsetM
				} else {
					oBase = edgeL + g.InsetM
				}
				base := m.surfZ(i, oBase)
				if finalOnSlab {
					base = m.surfZ(i, oBase) + 0.01
				}
				h := g.HeightM
				// Jersey-ish loop (offset,z), listed road-side -> field-side
				pts := [][2]float64{
					{oBase - side*0.30, base},
					{oBase - side*0.30, base + 0.55*h/0.81},
					{oBase - side*0.15, base + h},
					{oBase + side*0.15, base + h},
					{oBase + side*0.30, base + 0.55*h/0.81},
					{oBase + side*0.30, base},
				}
				if side < 0 {
					// keep loop orientation consistent: reverse
					for l, r := 0, len(pts)-1; l < r; l, r = l+1, r-1 {
						pts[l], pts[r] = pts[r], pts[l]
					}
				}
				return pts
			})
		}
		mesh.ensureOutward()
		addMesh(mesh)
	}
}
