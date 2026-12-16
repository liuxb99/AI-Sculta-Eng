package main

import (
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
)

// ---------- mesh ----------

type Mesh struct {
	Name     string
	Material string
	Verts    [][3]float64 // world: E, N, Up(m)
	Faces    [][3]int32
}

func (m *Mesh) v(x, y, z float64) int32 {
	m.Verts = append(m.Verts, [3]float64{x, y, z})
	return int32(len(m.Verts) - 1)
}

// quad emits two triangles a-b-c, a-c-d (a,b,c,d CCW seen from outside).
func (m *Mesh) quad(a, b, c, d int32) {
	m.Faces = append(m.Faces, [3]int32{a, b, c}, [3]int32{a, c, d})
}

func (m *Mesh) triCount() int { return len(m.Faces) }

// signedVolume>0 means outward winding for a closed mesh (ENU right-handed).
func (m *Mesh) signedVolume() float64 {
	var v float64
	for _, f := range m.Faces {
		a := m.Verts[f[0]]
		b := m.Verts[f[1]]
		c := m.Verts[f[2]]
		v += (a[0]*(b[1]*c[2]-b[2]*c[1]) - a[1]*(b[0]*c[2]-b[2]*c[0]) + a[2]*(b[0]*c[1]-b[1]*c[0])) / 6
	}
	return v
}

func (m *Mesh) ensureOutward() {
	if m.signedVolume() < 0 {
		for i, f := range m.Faces {
			m.Faces[i] = [3]int32{f[0], f[2], f[1]}
		}
	}
}

// smooth vertex normals (area weighted).
func (m *Mesh) normals() [][3]float64 {
	n := make([][3]float64, len(m.Verts))
	for _, f := range m.Faces {
		a, b, c := m.Verts[f[0]], m.Verts[f[1]], m.Verts[f[2]]
		ux, uy, uz := b[0]-a[0], b[1]-a[1], b[2]-a[2]
		vx, vy, vz := c[0]-a[0], c[1]-a[1], c[2]-a[2]
		nx := uy*vz - uz*vy
		ny := uz*vx - ux*vz
		nz := ux*vy - uy*vx
		for _, id := range f {
			n[id][0] += nx
			n[id][1] += ny
			n[id][2] += nz
		}
	}
	for i := range n {
		l := math.Sqrt(n[i][0]*n[i][0] + n[i][1]*n[i][1] + n[i][2]*n[i][2])
		if l > 0 {
			n[i][0] /= l
			n[i][1] /= l
			n[i][2] /= l
		} else {
			n[i] = [3]float64{0, 1, 0}
		}
	}
	return n
}

// box adds an oriented box: center (cx,cy), axes u (dir) & v (normal) in plan,
// half sizes hu,hv, z from zlo..zhi. Returns vertex bias not needed.
func (m *Mesh) box(cx, cy float64, ux, uy, vx, vy, hu, hv, zlo, zhi float64) {
	c := [8][2]float64{
		{cx - ux*hu - vx*hv, cy - uy*hu - vy*hv},
		{cx + ux*hu - vx*hv, cy + uy*hu - vy*hv},
		{cx + ux*hu + vx*hv, cy + uy*hu + vy*hv},
		{cx - ux*hu + vx*hv, cy - uy*hu + vy*hv},
	}
	var b, t [4]int32
	for i := 0; i < 4; i++ {
		b[i] = m.v(c[i][0], c[i][1], zlo)
		t[i] = m.v(c[i][0], c[i][1], zhi)
	}
	m.quad(b[0], b[3], b[2], b[1]) // bottom (ensureOutward fixes global flip if consistent)
	m.quad(t[0], t[1], t[2], t[3]) // top
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		m.quad(b[i], b[j], t[j], t[i])
	}
}

// ---------- centerline assembly ----------

type ChainPoint struct {
	X, Y, Z float64
	HasZ    bool
	Type    SegType
}

type AssemblyInfo struct {
	Source           string
	FragmentsTotal   int
	FragmentsUsed    int
	FragmentsIgnored int
	LayersPresent    []string
	StitchTolM       float64
	SeedPoints       int
	Note             string
}

const stitchTol = 2.5

// asciiLower lowercases only A-Z bytes, leaving raw non-UTF-8 bytes
// (e.g. Big5 layer names in ANSI_950 DXF) untouched.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// matchLayer supports: exact (ASCII case-insensitive), "prefix*" wildcard,
// and "big5:<hex>" entries compared against the raw layer bytes.
func matchLayer(layer string, list []string) bool {
	raw := strings.TrimSpace(layer)
	low := asciiLower(raw)
	for _, e := range list {
		if strings.HasPrefix(e, "big5:") {
			if bs, err := hex.DecodeString(strings.TrimSpace(e[len("big5:"): ])); err == nil {
				if string(bs) == raw {
					return true
				}
			}
			continue
		}
		if i := strings.Index(e, "*"); i >= 0 {
			if strings.HasPrefix(low, e[:i]) {
				return true
			}
			continue
		}
		if low == e {
			return true
		}
	}
	return false
}

func classifyLayer(layer string, road, bridge, tunnel, culvert []string) (SegType, bool) {
	in := func(list []string) bool { return matchLayer(layer, list) }
	switch {
	case in(bridge):
		return SegBridge, true
	case in(tunnel):
		return SegTunnel, true
	case in(culvert):
		return SegCulvert, true
	case in(road):
		return SegRoad, true
	}
	return SegRoad, false
}

func assembleFromDXF(path string, job *Job) ([]ChainPoint, AssemblyInfo, error) {
	frags, err := parseDXF(path)
	if err != nil {
		return nil, AssemblyInfo{}, fmt.Errorf("dxf: %w", err)
	}
	roadL, bridgeL, tunnelL, culvertL := job.Layers.list()
	info := AssemblyInfo{Source: "dxf", FragmentsTotal: len(frags), StitchTolM: stitchTol}
	seen := map[string]bool{}
	type cf struct {
		f    Frag
		typ  SegType
		used bool
	}
	var cands []cf
	for _, f := range frags {
		seen[f.Layer] = true
		if f.Closed {
			continue
		}
		t, ok := classifyLayer(f.Layer, roadL, bridgeL, tunnelL, culvertL)
		if !ok {
			continue
		}
		cands = append(cands, cf{f, t, false})
	}
	for l := range seen {
		info.LayersPresent = append(info.LayersPresent, l)
	}
	sort.Strings(info.LayersPresent)
	if len(cands) == 0 {
		return nil, info, fmt.Errorf("dxf %s: no polylines on configured layers road=%v bridge=%v tunnel=%v (layers present: %v)",
			path, roadL, bridgeL, tunnelL, info.LayersPresent)
	}
	// main chain = longest fragment (station ticks etc. are short)
	best := 0
	bestL := -1.0
	for i, c := range cands {
		if L := fragLength(c.f); L > bestL {
			bestL, best = L, i
		}
	}
	var chain []ChainPoint
	mk := func(pts []Vec2Z, t SegType) []ChainPoint {
		out := make([]ChainPoint, len(pts))
		for i, p := range pts {
			out[i] = ChainPoint{p.X, p.Y, p.Z, p.HasZ, t}
		}
		return out
	}
	chain = append(chain, mk(cands[best].f.Pts, cands[best].typ)...)
	cands[best].used = true
	info.FragmentsUsed++
	info.SeedPoints = len(cands[best].f.Pts)
	// greedily extend both ends with fragments whose endpoint meets chain end
	for {
		progress := false
		for i, c := range cands {
			if c.used {
				continue
			}
			head, tail := chain[0], chain[len(chain)-1]
			pts := c.f.Pts
			rev := func(p []Vec2Z) []Vec2Z {
				q := make([]Vec2Z, len(p))
				for j, v := range p {
					q[len(p)-1-j] = v
				}
				return q
			}
			switch {
			case distCP(tail, pts[0]) <= stitchTol:
				chain = append(chain, mk(pts[1:], c.typ)...)
			case distCP(tail, pts[len(pts)-1]) <= stitchTol:
				chain = append(chain, mk(rev(pts)[1:], c.typ)...)
			case distCP(head, pts[len(pts)-1]) <= stitchTol:
				chain = append(mk(pts[:len(pts)-1], c.typ), chain...)
			case distCP(head, pts[0]) <= stitchTol:
				r := mk(rev(pts)[1:], c.typ)
				chain = append(r, chain...)
			default:
				continue
			}
			cands[i].used = true
			info.FragmentsUsed++
			progress = true
		}
		if !progress {
			break
		}
	}
	info.FragmentsIgnored = len(cands) - info.FragmentsUsed
	clCount := 0
	for _, f := range frags {
		if strings.EqualFold(f.Layer, "CL") {
			clCount++
		}
	}
	info.Note = fmt.Sprintf("Fragments口徑: FragmentsTotal=%d = all LWPOLYLINE/POLYLINE in DXF (all layers incl. DESIGN duplicates & station ticks); layer CL fragments=%d (seed main line %d pts + %d short station ticks); seed=longest classified fragment; stitch tol %.1f m; classified candidates used=%d ignored=%d (ticks not endpoint-attached, DESIGN/other layers)", info.FragmentsTotal, clCount, info.SeedPoints, clCount-1, stitchTol, info.FragmentsUsed, info.FragmentsIgnored)
	return chain, info, nil
}

func assembleFromPoints(pts []RawPoint) ([]ChainPoint, AssemblyInfo) {
	chain := make([]ChainPoint, len(pts))
	cur := SegRoad
	for i, p := range pts {
		if p.Type.valid() {
			cur = p.Type
		} else if p.Type != "" && !p.Type.valid() {
			cur = SegRoad
		}
		chain[i] = ChainPoint{p.X, p.Y, p.Z, p.HasZ, cur}
	}
	return chain, AssemblyInfo{Source: "embedded_points", FragmentsTotal: 1, FragmentsUsed: 1, StitchTolM: stitchTol}
}

// ---------- stations ----------

type Station struct {
	S        float64 // offset from chain start (m)
	Chainage float64
	X, Y     float64
	DirX     float64
	DirY     float64
	NorX     float64
	NorY     float64
	Type     SegType
	CenterZ  float64 // draped/grade centerline elevation (final)
	DrapedZ  float64 // raw DEM at center
	HasZ     bool
}

type Model struct {
	Job        *Job
	Chain      []ChainPoint
	Assembly   AssemblyInfo
	Stations   []Station
	Offsets    []float64
	CrossZ     [][]float64 // [station][offset] final surface z
	Meshes     []*Mesh
	DEM        *DEM
	Stats      Stats
	segLens    map[SegType]float64
	HasZSource bool
	DesignProfile *DesignProfile
	Crossfall     *Crossfall
	PierSites     []PierSegment
	PierHandles   []string
}

type Stats struct {
	CenterlineLengthM  float64
	StationCount       int
	PierCount          int
	PierSkippedShort   int
	MaxPierHeightM     float64
	DWGPierCount       int
	AbutmentCount      int
	DowelCount         int
	DesignCoveredStations int
	CrossfallStations  int
	MinRoadMinusDemM   float64
	HasRoadDemClearance bool
	RoadBelowDemCount  int
	RoadDemSamples     int
	CorrHalfM          float64
	EdgeHasData        bool
	EdgeRoadFracBelow06 float64
	EdgeRoadMinDiff    float64
	EdgeRoadSamples    int
	EdgeRoadCarved     int
	EdgeMarkFracBelow06 float64
	EdgeMarkMinDiff    float64
	EdgeMarkSamples    int
	EdgeMarkCarved     int
	SegLengths         map[SegType]float64 `json:"-"`
	MeshSummary        []MeshStat
	DemOutOfRange      int
	DemMode            string
	BoundsModel        Bounds
	BoundsCenterline   Bounds
	BoundsDEM          *Bounds
}

type MeshStat struct {
	Name     string
	Vertices int
	Triangles int
	Material string
}

type Bounds struct {
	MinX, MinY, MinZ float64
	MaxX, MaxY, MaxZ float64
}

func (b *Bounds) add(x, y, z float64) {
	if b.MinX > x {
		b.MinX = x
	}
	if b.MinY > y {
		b.MinY = y
	}
	if b.MinZ > z {
		b.MinZ = z
	}
	if b.MaxX < x {
		b.MaxX = x
	}
	if b.MaxY < y {
		b.MaxY = y
	}
	if b.MaxZ < z {
		b.MaxZ = z
	}
}

func buildModel(job *Job, chain []ChainPoint, info AssemblyInfo, dem *DEM) (*Model, error) {
	if len(chain) < 2 {
		return nil, fmt.Errorf("centerline needs >=2 points")
	}
	m := &Model{Job: job, Chain: chain, Assembly: info, DEM: dem}
	if job.DesignProfileCSV != "" {
		dp, err := loadDesignProfile(job.resolve(job.DesignProfileCSV))
		if err != nil {
			return nil, fmt.Errorf("design profile: %w", err)
		}
		m.DesignProfile = dp
	}
	if job.CrossfallCSV != "" {
		cf, err := loadCrossfall(job.resolve(job.CrossfallCSV))
		if err != nil {
			return nil, fmt.Errorf("crossfall: %w", err)
		}
		m.Crossfall = cf
	}
	if job.BridgePiers != nil && job.BridgePiers.CSV != "" {
		segs, err := loadPierSegments(job.resolve(job.BridgePiers.CSV))
		if err != nil {
			return nil, fmt.Errorf("bridge piers: %w", err)
		}
		m.PierSites = segs
		for _, s := range segs {
			m.PierHandles = append(m.PierHandles, s.Handle)
		}
	}
	// cumulative
	cum := make([]float64, len(chain))
	for i := 1; i < len(chain); i++ {
		d := math.Hypot(chain[i].X-chain[i-1].X, chain[i].Y-chain[i-1].Y)
		if d < 1e-9 {
			return nil, fmt.Errorf("centerline duplicate consecutive point at index %d", i)
		}
		cum[i] = cum[i-1] + d
	}
	L := cum[len(cum)-1]
	m.Stats.CenterlineLengthM = L

	atS := func(s float64) (x, y, dx, dy float64, segIdx int, frac float64) {
		if s <= 0 {
			s = 0
		}
		if s >= L {
			s = L
		}
		i := sort.Search(len(cum), func(i int) bool { return cum[i] >= s })
		if i == 0 {
			i = 1
		}
		segIdx = i - 1
		segLen := cum[i] - cum[i-1]
		frac = (s - cum[segIdx]) / segLen
		a, b := chain[segIdx], chain[i]
		x = a.X + (b.X-a.X)*frac
		y = a.Y + (b.Y-a.Y)*frac
		dx, dy = (b.X-a.X)/segLen, (b.Y-a.Y)/segLen
		return
	}
	zAt := func(s float64) (float64, bool) {
		_, _, _, _, si, fr := atS(s)
		a, b := chain[si], chain[si+1]
		if a.HasZ && b.HasZ {
			return a.Z + (b.Z-a.Z)*fr, true
		}
		return 0, false
	}

	// station s values: regular + type junctions + override boundaries + ends
	sSet := map[float64]bool{0: true, L: true}
	for s := job.StationSpacingM; s < L; s += job.StationSpacingM {
		sSet[s] = true
	}
	for i := 1; i < len(chain); i++ {
		if chain[i].Type != chain[i-1].Type {
			sSet[cum[i]] = true
		}
	}
	for _, ov := range job.Segments {
		for _, ch := range []float64{ov.From, ov.To} {
			s := ch - job.ChainageStartM
			if s > 0 && s < L {
				sSet[s] = true
			}
		}
	}
	if job.CutWindow != nil {
		for _, ch := range []float64{job.CutWindow.From, job.CutWindow.To} {
			s := ch - job.ChainageStartM
			if s > 0 && s < L {
				sSet[s] = true
			}
		}
	}
	var ss []float64
	for s := range sSet {
		ss = append(ss, s)
	}
	sort.Float64s(ss)
	// merge near-duplicates (<1cm)
	var merged []float64
	for _, s := range ss {
		if len(merged) == 0 || s-merged[len(merged)-1] > 0.01 {
			merged = append(merged, s)
		}
	}
	ss = merged

	ctype := func(s float64) SegType {
		ch := job.ChainageStartM + s
		for _, ov := range job.Segments {
			if ch >= ov.From && ch < ov.To {
				return SegType(strings.ToLower(ov.Type))
			}
		}
		_, _, _, _, si, _ := atS(s)
		return chain[si].Type
	}

	for _, s := range ss {
		x, y, dx, dy, _, _ := atS(s)
		st := Station{S: s, Chainage: job.ChainageStartM + s, X: x, Y: y,
			DirX: dx, DirY: dy, NorX: -dy, NorY: dx, Type: ctype(s)}
		if dem != nil {
			if z, ok := dem.Sample(x, y); ok {
				st.DrapedZ, st.HasZ = z, true
			}
		}
		if !st.HasZ {
			if z, ok := zAt(s); ok {
				st.DrapedZ, st.HasZ = z, true
				m.HasZSource = true
			}
		}
		m.Stations = append(m.Stations, st)
	}
	// Real design profile override: design centre elevation (vertical-curve
	// parabola stations from CivilCAD) replaces DEM centre where covered.
	if m.DesignProfile != nil {
		for i := range m.Stations {
			if z, ok := m.DesignProfile.sample(m.Stations[i].Chainage); ok {
				m.Stations[i].DrapedZ = z
				m.Stations[i].HasZ = true
				m.Stats.DesignCoveredStations++
			}
		}
	}
	if dem != nil {
		m.Stats.DemMode = dem.Mode
		m.Stats.DemOutOfRange = dem.OutCount
		m.Stats.BoundsDEM = &Bounds{dem.MinX, dem.MinY, dem.MinH, dem.MaxX, dem.MaxY, dem.MaxH}
	}

	// grade lines for bridge/tunnel runs: straight between run-end center heights (+lift for bridge)
	var runs []stationRun
	for i := 0; i < len(m.Stations); {
		j := i + 1
		for j < len(m.Stations) && m.Stations[j].Type == m.Stations[i].Type {
			j++
		}
		runs = append(runs, stationRun{i, j})
		i = j
	}
	grade := make([]float64, len(m.Stations))
	for i, st := range m.Stations {
		grade[i] = st.DrapedZ
	}
	for _, r := range runs {
		t := m.Stations[r.a].Type
		if t != SegBridge && t != SegTunnel {
			continue
		}
		lift := 0.0
		if t == SegBridge {
			lift = job.DeckLiftM
		}
		za := m.Stations[r.a].DrapedZ + lift
		zb := m.Stations[r.b-1].DrapedZ + lift
		sa, sb := m.Stations[r.a].S, m.Stations[r.b-1].S
		for i := r.a; i < r.b; i++ {
			if sb > sa {
				grade[i] = za + (zb-za)*(m.Stations[i].S-sa)/(sb-sa)
			} else {
				grade[i] = za
			}
		}
	}
	for i := range m.Stations {
		m.Stations[i].CenterZ = grade[i]
	}

	// cross-section offsets
	halfW := job.Section.Width / 2
	totalHalf := halfW + job.Section.Shoulder
	if job.Section.LeftEdge > 0 && job.Section.RightEdge > 0 {
		// asymmetric real template (e.g. 26106: -4.861 / -lane / 0 / +lane / +4.946)
		m.Offsets = []float64{-job.Section.LeftEdge, -job.Section.Lane, 0, job.Section.Lane, job.Section.RightEdge}
	} else {
		m.Offsets = []float64{-totalHalf, -halfW, 0, halfW, totalHalf}
		if job.Section.Shoulder == 0 {
			m.Offsets = []float64{-halfW, 0, halfW}
		}
	}
	m.CrossZ = make([][]float64, len(m.Stations))
	for i, st := range m.Stations {
		row := make([]float64, len(m.Offsets))
		// Real crossfall (incl. superelevation zones) when available:
		// z(off) = centre + left%/100*off (off<0) | centre - right%/100*off (off>0)
		var cfL, cfR float64
		cfOK := false
		if m.Crossfall != nil && (st.Type == SegRoad || st.Type == SegCulvert) {
			if l, r, ok := m.Crossfall.sample(st.Chainage); ok {
				cfL, cfR, cfOK = l, r, true
				m.Stats.CrossfallStations++
			}
		}
		for j, o := range m.Offsets {
			x := st.X + st.NorX*o
			y := st.Y + st.NorY*o
			if cfOK {
				if o < 0 {
					row[j] = st.DrapedZ + cfL/100*o
				} else {
					row[j] = st.DrapedZ - cfR/100*o
				}
				continue
			}
			switch st.Type {
			case SegRoad, SegCulvert:
				if dem != nil {
					if z, ok := dem.Sample(x, y); ok {
						row[j] = z
					} else {
						row[j] = st.DrapedZ
					}
				} else {
					row[j] = st.DrapedZ
				}
			default: // bridge deck / tunnel grade: flat across at grade
				row[j] = st.CenterZ
			}
		}
		m.CrossZ[i] = row
	}
	// Burial self-check: min(roadZ - demZ) with the SAME DEM sampler the
	// terrain mesh uses. Negative values occur legitimately where the real
	// design grade cuts below existing ground; the in-model corridor carve
	// in buildTerrain (terrain lowered to roadZ-0.06 inside corridor,
	// corridor-centroid triangles skipped) prevents burial regardless.
	if dem != nil {
		m.Stats.HasRoadDemClearance = true
		m.Stats.MinRoadMinusDemM = math.Inf(1)
		for i, st := range m.Stations {
			if st.Type != SegRoad && st.Type != SegCulvert {
				continue
			}
			for j, o := range m.Offsets {
				x := st.X + st.NorX*o
				y := st.Y + st.NorY*o
				if dz, ok := dem.Sample(x, y); ok {
					diff := m.CrossZ[i][j] - dz
					if diff < m.Stats.MinRoadMinusDemM {
						m.Stats.MinRoadMinusDemM = diff
					}
					if diff < 0 {
						m.Stats.RoadBelowDemCount++
					}
					m.Stats.RoadDemSamples++
				}
			}
		}
		m.Stats.DemOutOfRange = dem.OutCount
	}

	m.buildMeshes(runs)
	m.computeEdgeClearance()
	m.Stats.StationCount = len(m.Stations)
	m.segLens = map[SegType]float64{}
	for i := 1; i < len(m.Stations); i++ {
		m.segLens[m.Stations[i-1].Type] += m.Stations[i].S - m.Stations[i-1].S
	}
	m.Stats.SegLengths = m.segLens
	// bounds
	m.Stats.BoundsModel = Bounds{math.Inf(1), math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	m.Stats.BoundsCenterline = Bounds{math.Inf(1), math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, cp := range chain {
		m.Stats.BoundsCenterline.add(cp.X, cp.Y, cp.Z)
	}
	for _, mm := range m.Meshes {
		for _, v := range mm.Verts {
			m.Stats.BoundsModel.add(v[0], v[1], v[2])
		}
	}
	for _, mm := range m.Meshes {
		m.Stats.MeshSummary = append(m.Stats.MeshSummary, MeshStat{mm.Name, len(mm.Verts), mm.triCount(), mm.Material})
	}
	return m, nil
}

// surfZAt returns final surface z at a station index & offset (nearest column used by markings).
func (m *Model) pointAt(i int, o float64) (float64, float64, float64) {
	st := m.Stations[i]
	return st.X + st.NorX*o, st.Y + st.NorY*o, m.CrossZ[i][nearestOffsetIdx(m.Offsets, o)]
}

func nearestOffsetIdx(offs []float64, o float64) int {
	best, bd := 0, math.Inf(1)
	for i, v := range offs {
		if d := math.Abs(v - o); d < bd {
			bd, best = d, i
		}
	}
	return best
}

type stationRun struct{ a, b int } // station indices [a,b)

func (m *Model) buildMeshes(runs []stationRun) {
	job := m.Job
	thick := job.Section.Thickness
	road := &Mesh{Name: "road", Material: "asphalt"}
	bridgeDeck := &Mesh{Name: "bridge_deck", Material: "concrete"}
	piers := &Mesh{Name: "piers", Material: "concrete_dark"}
	vault := &Mesh{Name: "tunnel_vault", Material: "vault"}
	markings := &Mesh{Name: "lane_markings", Material: "paint_white"}
	var bridgeExtra []*Mesh
	halfW := job.Section.Width / 2

	inCut := func(i int) bool {
		if job.CutWindow == nil {
			return true
		}
		ch := m.Stations[i].Chainage
		return ch >= job.CutWindow.From-1e-9 && ch <= job.CutWindow.To+1e-9
	}

	// slab per run (top + sides + bottom), closed
	slab := func(mesh *Mesh, a, b int) {
		if b-a < 2 {
			return
		}
		nOff := len(m.Offsets)
		top := make([][]int32, b-a)
		bot := make([][]int32, b-a)
		for i := a; i < b; i++ {
			top[i-a] = make([]int32, nOff)
			bot[i-a] = make([]int32, nOff)
			for j, o := range m.Offsets {
				x, y, z := m.pointAt(i, o)
				top[i-a][j] = mesh.v(x, y, z)
				bot[i-a][j] = mesh.v(x, y, z-thick)
			}
		}
		for i := a; i+1 < b; i++ {
			if !inCut(i) || !inCut(i+1) {
				continue
			}
			for j := 0; j+1 < nOff; j++ {
				mesh.quad(top[i-a][j], top[i+1-a][j], top[i+1-a][j+1], top[i-a][j+1])
				mesh.quad(bot[i-a][j], bot[i-a][j+1], bot[i+1-a][j+1], bot[i+1-a][j])
			}
			// left & right sides
			mesh.quad(top[i-a][0], bot[i-a][0], bot[i+1-a][0], top[i+1-a][0])
			mesh.quad(top[i-a][nOff-1], top[i+1-a][nOff-1], bot[i+1-a][nOff-1], bot[i-a][nOff-1])
		}
		// end caps
		for _, end := range []int{a, b - 1} {
			if !inCut(end) {
				continue
			}
			k := end - a
			for j := 0; j+1 < nOff; j++ {
				if end == a {
					mesh.quad(top[k][j], top[k][j+1], bot[k][j+1], bot[k][j])
				} else {
					mesh.quad(bot[k][j], bot[k][j+1], top[k][j+1], top[k][j])
				}
			}
		}
	}

	for _, r := range runs {
		switch m.Stations[r.a].Type {
		case SegBridge:
			slab(bridgeDeck, r.a, r.b)
			if job.BridgePiers != nil && len(m.PierSites) > 0 {
				m.buildDWGPiers(piers, r.a, r.b)
				abut := &Mesh{Name: "abutments", Material: "concrete"}
				m.buildAbutments(abut, r.a, r.b)
				abut.ensureOutward()
				if len(abut.Verts) > 0 {
					bridgeExtra = append(bridgeExtra, abut)
				}
			} else {
				m.buildPiers(piers, r.a, r.b)
			}
		case SegTunnel:
			slab(road, r.a, r.b)
			m.buildVault(vault, r.a, r.b)
		default:
			slab(road, r.a, r.b)
		}
	}

	// lane markings: solid edge lines + dashed dividers by chainage
	type rib struct {
		top  int32
		bot  int32
		mesh *Mesh
	}
	addRibbon := func(a, b int, off, w float64, dashed bool) {
		if b-a < 2 {
			return
		}
		type pair struct{ l, r int32 }
		prs := make([]pair, b-a)
		for i := a; i < b; i++ {
			x1, y1, z1 := m.pointAt(i, off-w/2)
			x2, y2, z2 := m.pointAt(i, off+w/2)
			prs[i-a] = pair{markings.v(x1, y1, z1+0.02), markings.v(x2, y2, z2+0.02)}
		}
		for i := a; i+1 < b; i++ {
			if !inCut(i) || !inCut(i+1) {
				continue
			}
			if dashed {
				c := m.Stations[i].Chainage
				mod := math.Mod(c, 12)
				if mod < 0 {
					mod += 12
				}
				if mod >= 6 {
					continue
				}
			}
			markings.quad(prs[i-a].l, prs[i+1-a].l, prs[i+1-a].r, prs[i-a].r)
		}
	}
	edgeL, edgeR := -halfW, halfW
	if job.Section.LeftEdge > 0 && job.Section.RightEdge > 0 {
		edgeL, edgeR = -job.Section.LeftEdge, job.Section.RightEdge
	}
	for _, r := range runs {
		addRibbon(r.a, r.b, edgeL+0.2, 0.15, false)
		addRibbon(r.a, r.b, edgeR-0.2, 0.15, false)
		if job.Section.Lane > 0 {
			for k := 1; ; k++ {
				o := edgeL + float64(k)*job.Section.Lane
				if o >= edgeR-0.01 {
					break
				}
				addRibbon(r.a, r.b, o, 0.15, true)
			}
		}
	}

	road.ensureOutward()
	bridgeDeck.ensureOutward()
	piers.ensureOutward()
	// vault & markings are open surfaces: correct primary winding set above (top facing)
	addMesh := func(mm *Mesh) {
		if len(mm.Verts) > 0 && len(mm.Faces) > 0 {
			m.Meshes = append(m.Meshes, mm)
		}
	}
	addMesh(road)
	addMesh(bridgeDeck)
	addMesh(piers)
	for _, bm := range bridgeExtra {
		addMesh(bm)
	}
	addMesh(vault)
	addMesh(markings)
	// Upgraded true-size facilities (wall / cantilever slab / dowels / ditch / guardrail)
	m.buildFacilities(addMesh)

	// terrain context mesh from DEM (skipped in cut-window models)
	if job.CutWindow == nil && m.DEM != nil && (job.IncludeTerrain == nil || *job.IncludeTerrain) {
		tm := m.buildTerrain()
		if tm != nil {
			m.Meshes = append(m.Meshes, tm)
		}
	}
}

func (m *Model) buildPiers(piers *Mesh, a, b int) {
	job := m.Job
	thick := job.Section.Thickness
	halfW := job.Section.Width / 2
	off := halfW / 2
	if a >= b {
		return
	}
	startS := m.Stations[a].S
	endS := m.Stations[b-1].S
	for s := startS + job.PierSpacingM; s < endS-0.01; s += job.PierSpacingM {
		// nearest station to s
		idx := a
		best := math.Inf(1)
		for i := a; i < b; i++ {
			if d := math.Abs(m.Stations[i].S - s); d < best {
				best, idx = d, i
			}
		}
		st := m.Stations[idx]
		ground := st.DrapedZ
		if m.DEM != nil {
			if z, ok := m.DEM.Sample(st.X, st.Y); ok {
				ground = z
			}
		}
		zBot := ground - 0.5
		zTop := st.CenterZ - thick
		h := zTop - zBot
		if h < 0.9 { // buried / negligible
			m.Stats.PierSkippedShort++
			continue
		}
		m.Stats.PierCount++
		if hh := zTop - ground; hh > m.Stats.MaxPierHeightM {
			m.Stats.MaxPierHeightM = hh
		}
		for _, o := range []float64{-off, off} {
			cx := st.X + st.NorX*o
			cy := st.Y + st.NorY*o
			piers.box(cx, cy, st.DirX, st.DirY, st.NorX, st.NorY, 0.6, 0.6, zBot, zTop)
		}
		// crosshead beam under deck spanning both columns
		ccx, ccy := st.X, st.Y
		piers.box(ccx, ccy, st.DirX, st.DirY, st.NorX, st.NorY, 0.5, off+0.6, zTop-0.8, zTop)
	}
}

func (m *Model) buildVault(vault *Mesh, a, b int) {
	if b-a < 2 {
		return
	}
	halfW := m.Job.Section.Width / 2
	R := halfW + m.Job.Section.Shoulder
	const NSEG = 12
	prof := make([][][2]float64, b-a) // per station: [offset,z] profile points (z absolute)
	idx := make([][]int32, b-a)
	for i := a; i < b; i++ {
		st := m.Stations[i]
		springZ := st.CenterZ
		idx[i-a] = make([]int32, NSEG+1)
		prof[i-a] = make([][2]float64, NSEG+1)
		for k := 0; k <= NSEG; k++ {
			th := math.Pi * float64(k) / NSEG
			o := -R * math.Cos(th)
			z := springZ + R*math.Sin(th)
			prof[i-a][k] = [2]float64{o, z}
			x := st.X + st.NorX*o
			y := st.Y + st.NorY*o
			idx[i-a][k] = vault.v(x, y, z)
		}
	}
	for i := a; i+1 < b; i++ {
		for k := 0; k < NSEG; k++ {
			// outward winding: a=(i,k) b=(i+1,k) c=(i+1,k+1) d=(i,k+1)
			vault.quad(idx[i-a][k], idx[i+1-a][k], idx[i+1-a][k+1], idx[i-a][k+1])
		}
	}
	// portal collars: extrude end profile 0.8 m outward along dir
	collar := func(at int, dirSign float64) {
		st := m.Stations[at]
		k := at - a
		outer := make([]int32, NSEG+1)
		for j := 0; j <= NSEG; j++ {
			o, z := prof[k][j][0], prof[k][j][1]
			x := st.X + st.NorX*o + st.DirX*0.8*dirSign
			y := st.Y + st.NorY*o + st.DirY*0.8*dirSign
			outer[j] = vault.v(x, y, z)
		}
		for j := 0; j < NSEG; j++ {
			if dirSign < 0 {
				vault.quad(outer[j], idx[k][j], idx[k][j+1], outer[j+1])
			} else {
				vault.quad(idx[k][j], outer[j], outer[j+1], idx[k][j+1])
			}
		}
	}
	collar(a, -1)
	collar(b-1, 1)
}

func (m *Model) buildTerrain() *Mesh {
	d := m.DEM
	n := m.Job.TerrainGrid
	if n < 4 {
		n = 48
	}
	if n > 120 {
		n = 120
	}
	// Corridor carve (Lead ruling): terrain vertices inside the road corridor
	// are lowered to just below the road surface (same surfZ the road slab
	// uses), and triangles whose centroid lies in the corridor are skipped.
	// This guarantees the road structure is never buried under coarse
	// terrain facets — in the model itself, not by renderer displacement.
	corrHalf := math.Max(math.Abs(m.Offsets[0]), math.Abs(m.Offsets[len(m.Offsets)-1])) + 4.0
	m.Stats.CorrHalfM = corrHalf
	nearestOff := func(x, y float64) (int, float64) {
		bi, bd := 0, math.Inf(1)
		for i, st := range m.Stations {
			if dd := (st.X-x)*(st.X-x) + (st.Y-y)*(st.Y-y); dd < bd {
				bd, bi = dd, i
			}
		}
		st := m.Stations[bi]
		return bi, (x-st.X)*st.NorX + (y-st.Y)*st.NorY
	}
	tm := &Mesh{Name: "terrain", Material: "terrain"}
	ids := make([][]int32, n)
	offs := make([][]float64, n)
	for iy := 0; iy < n; iy++ {
		ids[iy] = make([]int32, n)
		offs[iy] = make([]float64, n)
		for ix := 0; ix < n; ix++ {
			x := d.MinX + (d.MaxX-d.MinX)*float64(ix)/float64(n-1)
			y := d.MinY + (d.MaxY-d.MinY)*float64(iy)/float64(n-1)
			z, _ := d.Sample(x, y)
			bi, off := nearestOff(x, y)
			offs[iy][ix] = off
			if math.Abs(off) <= corrHalf {
				if rz := m.surfZ(bi, off) - 0.06; rz < z {
					z = rz
				}
			}
			ids[iy][ix] = tm.v(x, y, z)
		}
	}
	for iy := 0; iy+1 < n; iy++ {
		for ix := 0; ix+1 < n; ix++ {
			// F §13 widened carve: skip ANY quad touching the widened corridor
			// (covers pavement edge + markings + shoulder-transition triangles)
			if math.Abs(offs[iy][ix]) <= corrHalf || math.Abs(offs[iy][ix+1]) <= corrHalf ||
				math.Abs(offs[iy+1][ix]) <= corrHalf || math.Abs(offs[iy+1][ix+1]) <= corrHalf {
				continue
			}
			tm.quad(ids[iy][ix], ids[iy][ix+1], ids[iy+1][ix+1], ids[iy+1][ix])
		}
	}
	return tm
}
