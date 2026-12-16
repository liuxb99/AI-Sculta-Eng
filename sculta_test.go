package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const miniDXF = `0
SECTION
2
ENTITIES
0
LWPOLYLINE
8
ROAD
70
0
10
0.0
20
0.0
10
100.0
20
0.0
10
100.0
20
100.0
0
POLYLINE
8
BRIDGE
70
0
0
VERTEX
10
100.0
20
100.0
30
0.0
0
VERTEX
10
200.0
20
100.0
30
0.0
0
SEQEND
0
LWPOLYLINE
8
TUNNEL
70
0
10
200.0
20
100.0
10
200.0
20
200.0
0
ENDSEC
0
EOF
`

func TestParseDXFLWAndLegacy(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "mini.dxf")
	if err := os.WriteFile(p, []byte(miniDXF), 0o644); err != nil {
		t.Fatal(err)
	}
	frags, err := parseDXF(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(frags) != 3 {
		t.Fatalf("want 3 frags got %d: %+v", len(frags), frags)
	}
	if frags[0].Layer != "ROAD" || len(frags[0].Pts) != 3 {
		t.Fatalf("lwpolyline wrong: %+v", frags[0])
	}
	if frags[1].Layer != "BRIDGE" || len(frags[1].Pts) != 2 {
		t.Fatalf("legacy polyline wrong: %+v", frags[1])
	}
	if frags[2].Layer != "TUNNEL" || len(frags[2].Pts) != 2 {
		t.Fatalf("tunnel wrong: %+v", frags[2])
	}
}

func TestDEMGridBilinear(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "dem.csv")
	csv := "x,y,h\n0,0,0\n10,0,10\n0,10,20\n10,10,30\n"
	if err := os.WriteFile(p, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := loadDEM(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Mode != "grid" {
		t.Fatalf("mode=%s", d.Mode)
	}
	v, _ := d.Sample(5, 5)
	if math.Abs(v-15) > 1e-9 {
		t.Fatalf("center bilinear want 15 got %v", v)
	}
	v, _ = d.Sample(2.5, 5)
	if math.Abs(v-12.5) > 1e-9 {
		t.Fatalf("want 12.5 got %v", v)
	}
}

func TestDEMScatteredExactAndIDW(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "dem.csv")
	csv := "x,y,h\n0,0,100\n100,0,200\n0,100,300\n"
	if err := os.WriteFile(p, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := loadDEM(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Mode != "scattered" {
		t.Fatalf("mode=%s", d.Mode)
	}
	v, _ := d.Sample(0, 0)
	if v != 100 {
		t.Fatalf("exact point want 100 got %v", v)
	}
}

func TestAssembleStitchAndTypes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "mini.dxf")
	os.WriteFile(p, []byte(miniDXF), 0o644)
	job := &Job{Layers: Layers{Road: "ROAD", Bridge: "BRIDGE", Tunnel: "TUNNEL"}}
	chain, info, err := assembleFromDXF(p, job)
	if err != nil {
		t.Fatal(err)
	}
	if info.FragmentsUsed != 3 {
		t.Fatalf("used=%d chain=%+v", info.FragmentsUsed, chain)
	}
	types := map[SegType]int{}
	for _, c := range chain {
		types[c.Type]++
	}
	for _, want := range []SegType{SegRoad, SegBridge, SegTunnel} {
		if types[want] == 0 {
			t.Fatalf("missing type %s in %v", want, types)
		}
	}
}

func TestClassifyReal26106Layers(t *testing.T) {
	road := []string{"cl"}
	bridge := []string{"bridge", "lpd-_桥梁河道", "lpd-_*"} // lower list() form (橋梁河道 unicode in real config)
	bridge = []string{"bridge", "橋墩位置", "lpd-_橋梁河道", "lpd-_*"}
	tunnel := []string{"tunnel"}
	culvert := []string{"94431*", "94432*"}
	// unicode DXF layer names
	if typ, ok := classifyLayer("LPD-_橋梁河道", road, bridge, tunnel, culvert); !ok || typ != SegBridge {
		t.Fatalf("unicode LPD layer: %v %v", typ, ok)
	}
	if typ, ok := classifyLayer("橋墩位置", road, bridge, tunnel, culvert); !ok || typ != SegBridge {
		t.Fatalf("unicode pier layer: %v %v", typ, ok)
	}
	// raw Big5-ish bytes with ASCII prefix LPD-_ must match via wildcard
	raw := string([]byte{'L', 'P', 'D', '-', '_', 0xb1, 0xc3, 0xaa, 0x71})
	if typ, ok := classifyLayer(raw, road, bridge, tunnel, culvert); !ok || typ != SegBridge {
		t.Fatalf("raw LPD-_ prefix: %v %v", typ, ok)
	}
	// big5:<hex> exact raw-byte form
	if typ, ok := classifyLayer(string([]byte{0xb1, 0xc3}), road, []string{"big5:b1c3"}, tunnel, culvert); !ok || typ != SegBridge {
		t.Fatalf("big5 hex: %v %v", typ, ok)
	}
	if typ, ok := classifyLayer("CL", road, bridge, tunnel, culvert); !ok || typ != SegRoad {
		t.Fatalf("CL road: %v %v", typ, ok)
	}
	if typ, ok := classifyLayer("TUNNEL", road, bridge, tunnel, culvert); !ok || typ != SegTunnel {
		t.Fatalf("TUNNEL optional: %v %v", typ, ok)
	}
	if _, ok := classifyLayer("箱涵圖層XYZ", road, bridge, tunnel, culvert); ok {
		t.Fatalf("unlisted culvert-ish layer must stay unmapped")
	}
	// real 26106 culvert layers (94431箱涵 / 94432管涵) map via prefix wildcard
	if typ, ok := classifyLayer("94432管涵", road, bridge, tunnel, culvert); !ok || typ != SegCulvert {
		t.Fatalf("94432 pipe culvert: %v %v", typ, ok)
	}
	if typ, ok := classifyLayer("既有橋墩、橋台", road, []string{"bridge", "既有橋墩、橋台", "big5:bef4bc5ba6ecb86d"}, tunnel, culvert); !ok || typ != SegBridge {
		t.Fatalf("existing piers bridge: %v %v", typ, ok)
	}
}

func TestFacilitiesStageLogic(t *testing.T) {
	mkJob := func(cond, stage string) *Job {
		return &Job{
			Version: 1, Name: "t", Condition: cond, ConstructionStage: stage,
			Section:         Section{Width: 10.854, Lane: 3.25, LeftEdge: 5.427, RightEdge: 5.427, Thickness: 0.5},
			StationSpacingM: 10, PierSpacingM: 25,
			CRS: CRS{EPSG: 3826, Unit: "m"},
			Structures: &Structures{
				SlabCantilever: &SlabCantilever{CantileverWidthM: 1.5, ThicknessM: 0.25, Material: "concrete", Side: "right"},
				WallExisting:   &WallExisting{HeightM: 3.49, ThicknessM: 0.5, BackSlopeM: 2.56, Material: "concrete", Side: "right", FaceOffsetM: 6.207},
				RebarDowel:     &RebarDowel{DiameterMM: 16, SpacingM: 5, EmbedmentM: 0.3, Material: "steel", Side: "right"},
			},
			Facilities: &Facilities{
				DrainageDitch: &DitchFacility{Side: "right", EdgeOffsetM: 5.427, InvertOffsetM: 5.817, DepthM: 0.9, OuterOffsetM: 6.207},
				Guardrail:     &GuardrailFacility{Side: "both", HeightM: 0.81, InsetM: 0.35},
			},
		}
	}
	chain := []ChainPoint{{X: 0, Y: 0, Z: 100, HasZ: true, Type: SegRoad}, {X: 100, Y: 0, Z: 100, HasZ: true, Type: SegRoad}, {X: 200, Y: 0, Z: 100, HasZ: true, Type: SegRoad}, {X: 300, Y: 0, Z: 100, HasZ: true, Type: SegRoad}}
	names := func(m *Model) map[string]bool {
		s := map[string]bool{}
		for _, mm := range m.Meshes {
			s[mm.Name] = true
		}
		return s
	}
	// existing: wall+ditch+guardrail, no slab, no dowels
	m1, err := buildModel(mkJob("existing", "stage1"), chain, AssemblyInfo{Source: "test"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n1 := names(m1)
	if !n1["retaining_wall"] || !n1["drainage_ditch"] || !n1["guardrail"] {
		t.Fatalf("existing missing facilities: %v", n1)
	}
	if n1["cantilever_slab"] || n1["rebar_dowel"] {
		t.Fatalf("existing must not have slab/dowels: %v", n1)
	}
	// stage1 improved: dowels protruding, no slab
	m2, err := buildModel(mkJob("improved", "stage1"), chain, AssemblyInfo{Source: "test"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n2 := names(m2)
	if n2["cantilever_slab"] || !n2["rebar_dowel"] {
		t.Fatalf("stage1 logic wrong: %v", n2)
	}
	if m2.Stats.DowelCount == 0 {
		t.Fatalf("stage1 dowel count 0")
	}
	// stage2 improved: slab present
	m3, err := buildModel(mkJob("improved", "stage2"), chain, AssemblyInfo{Source: "test"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !names(m3)["cantilever_slab"] {
		t.Fatalf("stage2 missing slab")
	}
}

func TestEarClipAbutmentProfile(t *testing.T) {
	prof := [][2]float64{{0, 9.9}, {0.4, 9.9}, {0.4, 7.4}, {2.0, 2.5}, {4.5, 2.5}, {4.5, 0}, {-2.1, 0}, {-2.1, 2.5}, {0, 2.5}}
	tris := earClipPolygon(prof)
	if len(tris) != len(prof)-2 {
		t.Fatalf("earclip tris=%d want %d", len(tris), len(prof)-2)
	}
	// total triangle area must equal polygon area (no fan overlap across the concave corner)
	var area float64
	for _, tr := range tris {
		a, b, c := prof[tr[0]], prof[tr[1]], prof[tr[2]]
		area += math.Abs((b[0]-a[0])*(c[1]-a[1])-(b[1]-a[1])*(c[0]-a[0])) / 2
	}
	var pa float64
	for i := 0; i < len(prof); i++ {
		j := (i + 1) % len(prof)
		pa += prof[i][0]*prof[j][1] - prof[j][0]*prof[i][1]
	}
	if math.Abs(area-math.Abs(pa)/2) > 1e-9 {
		t.Fatalf("earclip area %v != polygon area %v", area, math.Abs(pa)/2)
	}
}

func TestGLBHeader(t *testing.T) {
	job := &Job{
		Version: 1, Name: "t",
		Section:         Section{Width: 7.4, Lane: 3.7, Shoulder: 1, Thickness: 0.5},
		StationSpacingM: 10, PierSpacingM: 25,
		CRS: CRS{EPSG: 3826, Unit: "m"},
	}
	chain := []ChainPoint{{X: 0, Y: 0, Type: SegRoad}, {X: 100, Y: 0, Type: SegBridge}, {X: 200, Y: 0, Type: SegBridge}, {X: 300, Y: 0, Type: SegRoad}}
	m, err := buildModel(job, chain, AssemblyInfo{Source: "test"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	glb, _, err := writeGLB(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(glb) < 20 || string(glb[:4]) != "glTF" {
		t.Fatalf("bad glb magic %q", glb[:4])
	}
	if !strings.Contains(string(glb), "bridge_deck") {
		t.Fatalf("glb missing bridge_deck mesh")
	}
	svg := m.writeSectionSVG()
	if !strings.Contains(svg, "chainage") {
		t.Fatalf("svg missing chainage")
	}
}
