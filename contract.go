package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// SegType is the structural class of a centerline station.
type SegType string

const (
	SegRoad   SegType = "road"
	SegBridge SegType = "bridge"
	SegTunnel SegType = "tunnel"
	SegCulvert SegType = "culvert"
)

func (t SegType) valid() bool {
	return t == SegRoad || t == SegBridge || t == SegTunnel || t == SegCulvert
}

// Section is the parametric cross-section (contract v1).
// width  = carriageway width (m)
// lane   = single lane width (m), used for lane divider lines
// shoulder = shoulder width on EACH side (m)
// thickness = pavement/deck structural thickness (m)
type Section struct {
	Width     float64
	Lane      float64
	Shoulder  float64
	Thickness float64
	// Optional asymmetric pavement edges (m, positive magnitudes). When set,
	// cross-section offsets are [-LeftEdge,-Lane,0,Lane,RightEdge].
	// Real 26106 template (1151113 xsection overlay): LeftEdge 4.861, RightEdge 4.946, Lane 3.25.
	LeftEdge  float64
	RightEdge float64
}

func (s *Section) UnmarshalJSON(b []byte) error {
	var m map[string]float64
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	pick := func(keys ...string) float64 {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				return v
			}
		}
		return 0
	}
	s.Width = pick("width", "width_m")
	s.Lane = pick("lane", "lane_m")
	s.Shoulder = pick("shoulder", "shoulder_m")
	s.Thickness = pick("thickness", "thickness_m")
	s.LeftEdge = pick("left_edge_m", "left_edge")
	s.RightEdge = pick("right_edge_m", "right_edge")
	return nil
}

type Layers struct {
	Road    string `json:"road"`
	Bridge  string `json:"bridge"`
	Tunnel  string `json:"tunnel"`
	Culvert string `json:"culvert"`
}

func (l Layers) list() (road, bridge, tunnel, culvert []string) {
	split := func(s, def string) []string {
		if strings.TrimSpace(s) == "" {
			s = def
		}
		out := []string{}
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, strings.ToLower(p))
			}
		}
		return out
	}
	// Bridge defaults include the REAL 26106 DWG layer names found by F-road
	// pre-check (橋墩位置 / LPD-_橋梁河道); "LPD-_*" wildcard also matches the
	// raw Big5 bytes of an ANSI_950 DXF whose ASCII prefix is identical.
	// Tunnel: 26106 has NO tunnel layer — TUNNEL is an optional generic name.
	// Defaults aligned with AI-EngContract LAYER-SEMANTICS.md §4 gaps:
	// road prefixes ROAD-*/ROAD_T11A_*/中心線, bridge 既有橋墩、橋台 + big5 hex of 橋墩位置,
	// culvert 94431箱涵/94432管涵 (prefix wildcards match unicode and raw Big5).
	return split(l.Road, "CL,ROAD,ROAD-*,ROAD_T11A_*,中心線"),
		split(l.Bridge, "BRIDGE,LPD-_*,橋墩位置,LPD-_橋梁河道,既有橋墩、橋台,big5:bef4bc5ba6ecb86d"),
		split(l.Tunnel, "TUNNEL"),
		split(l.Culvert, "94431*,94432*,CULVERT")
}

type CRS struct {
	EPSG int    `json:"epsg"`
	Unit string `json:"unit"`
}

// RawPoint accepts [x,y], [x,y,z], or {"x":..,"y":..,"z":..,"type":"road"}.
type RawPoint struct {
	X, Y, Z float64
	HasZ    bool
	Type    SegType
}

func (p *RawPoint) UnmarshalJSON(b []byte) error {
	var arr []float64
	if err := json.Unmarshal(b, &arr); err == nil {
		if len(arr) < 2 {
			return fmt.Errorf("point array needs at least [x,y]")
		}
		p.X, p.Y = arr[0], arr[1]
		if len(arr) >= 3 {
			p.Z, p.HasZ = arr[2], true
		}
		return nil
	}
	var o struct {
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
		Z    float64 `json:"z"`
		Type string  `json:"type"`
		Kind string  `json:"kind"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	p.X, p.Y, p.Z, p.HasZ = o.X, o.Y, o.Z, true
	t := o.Type
	if t == "" {
		t = o.Kind
	}
	if t != "" {
		p.Type = SegType(strings.ToLower(t))
	}
	return nil
}

// SegmentOverride forces a chainage range to a structural type.
// from/to are absolute chainages (i.e. including chainage_start_m).
type SegmentOverride struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Type string  `json:"type"`
}

// --- Upgraded true-size structures (EngContract SPEC §7.1 semantics) ---
// Dims are DECLARED in the job (sculta never invents defaults for these).
// Provenance is recorded in the manifest per element (see main.go).

type SlabCantilever struct {
	CantileverWidthM float64 `json:"cantilever_width_m"`
	ThicknessM       float64 `json:"thickness_m"`
	Material         string  `json:"material"`
	Side             string  `json:"side"` // left|right (default right)
	FromChainage     float64 `json:"from_chainage"`
	ToChainage       float64 `json:"to_chainage"`
}

type WallExisting struct {
	HeightM    float64 `json:"height_m"`
	ThicknessM float64 `json:"thickness_m"` // top thickness (m)
	BackSlopeM float64 `json:"back_slope_m"` // total base width from face to back toe (m); 0 = rectangular prism
	Material   string  `json:"material"`
	Side       string  `json:"side"`
	FaceOffsetM float64 `json:"face_offset_m"` // |offset| of wall face from centerline
	FromChainage float64 `json:"from_chainage"`
	ToChainage   float64 `json:"to_chainage"`
}

type RebarDowel struct {
	DiameterMM  float64 `json:"diameter_mm"`
	SpacingM    float64 `json:"spacing_m"`
	EmbedmentM  float64 `json:"embedment_m"`
	Material    string  `json:"material"`
	Side        string  `json:"side"`
	FromChainage float64 `json:"from_chainage"`
	ToChainage   float64 `json:"to_chainage"`
}

type Structures struct {
	SlabCantilever *SlabCantilever `json:"slab_cantilever"`
	WallExisting   *WallExisting   `json:"wall_existing"`
	RebarDowel     *RebarDowel     `json:"rebar_dowel"`
}

type DitchFacility struct {
	Side          string  `json:"side"`
	EdgeOffsetM   float64 `json:"edge_offset_m"`   // |offset| where ditch profile starts (≈ pavement edge)
	InvertOffsetM float64 `json:"invert_offset_m"`
	DepthM        float64 `json:"depth_m"`
	OuterOffsetM  float64 `json:"outer_offset_m"`
	FromChainage  float64 `json:"from_chainage"`
	ToChainage    float64 `json:"to_chainage"`
}

type GuardrailFacility struct {
	Side        string  `json:"side"` // left|right|both
	HeightM     float64 `json:"height_m"`
	InsetM      float64 `json:"inset_m"` // distance inward from pavement edge (or slab edge in final state)
	FromChainage float64 `json:"from_chainage"`
	ToChainage   float64 `json:"to_chainage"`
}

type Facilities struct {
	DrainageDitch *DitchFacility      `json:"drainage_ditch"`
	Guardrail     *GuardrailFacility  `json:"guardrail"`
}

type ChainageWindow struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

type Camera struct {
	OriginEPSG    int       `json:"origin_epsg"`
	Position      []float64 `json:"position"` // [E,N,Up] CRS
	Target        []float64 `json:"target"`
	FOVVerticalDeg float64  `json:"fov_vertical_deg"`
	Aspect        []int     `json:"aspect"`
	Up            []float64 `json:"up"`
}

// BridgePierSites loads DWG-measured pier segments (x1,y1,x2,y2[,handle]).
type BridgePierSites struct {
	CSV          string  `json:"csv"`
	ThicknessM   float64 `json:"thickness_m"` // pier wall thickness along road (declared)
}

// Job is input contract v1.
type Job struct {
	Version         int            `json:"version"`
	Name            string         `json:"name"`
	CenterlineDXF   string         `json:"centerline_dxf"`
	CenterlinePts   []RawPoint     `json:"centerline_points"`
	DemCSV          string         `json:"dem_csv"`
	Section         Section        `json:"section"`
	Layers          Layers         `json:"layers"`
	CRS             CRS            `json:"crs"`
	ChainageStartM  float64        `json:"chainage_start_m"`
	StationSpacingM float64        `json:"station_spacing_m"`
	PierSpacingM    float64        `json:"pier_spacing_m"`
	DeckLiftM       float64        `json:"deck_lift_m"`
	Segments        []SegmentOverride `json:"segments"`
	IncludeTerrain  *bool          `json:"include_terrain"`
	TerrainGrid     int            `json:"terrain_grid"`
	Nodata          *float64       `json:"nodata"`
	// Upgraded true-size model fields (all optional, backward compatible)
	Condition         string      `json:"condition"`          // existing|improved
	ConstructionStage string      `json:"construction_stage"` // stage1|stage2
	FinalState        bool        `json:"final_state"`        // improved final: AC overlay on slab + guardrail on slab edge
	Structures        *Structures `json:"structures"`
	Facilities        *Facilities `json:"facilities"`
	Exploded          bool        `json:"exploded"`
	CutWindow         *ChainageWindow `json:"cut_window"`
	Camera            *Camera     `json:"camera"`
	DesignProfileCSV  string      `json:"design_profile_csv"`
	CrossfallCSV      string      `json:"crossfall_csv"`
	BridgePiers       *BridgePierSites `json:"bridge_piers"`

	baseDir string // directory of the job file, for relative paths
}

func (j *Job) resolve(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(j.baseDir, p)
}

func loadJob(path string) (*Job, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var j Job
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("parse job json: %w", err)
	}
	abs, _ := filepath.Abs(path)
	j.baseDir = filepath.Dir(abs)
	if j.Version == 0 {
		j.Version = 1
	}
	if j.Version != 1 {
		return nil, fmt.Errorf("unsupported contract version %d (only v1)", j.Version)
	}
	// defaults
	if j.Section.Width == 0 {
		j.Section.Width = 7.4
	}
	if j.Section.Lane == 0 {
		j.Section.Lane = j.Section.Width / 2
	}
	if j.Section.Thickness == 0 {
		j.Section.Thickness = 0.3
	}
	if j.StationSpacingM == 0 {
		j.StationSpacingM = 10
	}
	if j.PierSpacingM == 0 {
		j.PierSpacingM = 25
	}
	if j.CRS.EPSG == 0 {
		j.CRS.EPSG = 3826
	}
	if j.CRS.Unit == "" {
		j.CRS.Unit = "m"
	}
	if j.CRS.Unit != "m" {
		return nil, fmt.Errorf("crs.unit %q unsupported in v1 (only \"m\")", j.CRS.Unit)
	}
	if j.Section.Width <= 0 || j.Section.Lane <= 0 || j.Section.Shoulder < 0 || j.Section.Thickness <= 0 {
		return nil, fmt.Errorf("invalid section %+v", j.Section)
	}
	if math.Abs(j.StationSpacingM) < 0.1 {
		return nil, fmt.Errorf("station_spacing_m too small: %v", j.StationSpacingM)
	}
	hasDXF := strings.TrimSpace(j.CenterlineDXF) != ""
	hasPts := len(j.CenterlinePts) >= 2
	if hasDXF == hasPts {
		return nil, fmt.Errorf("exactly one of centerline_dxf / centerline_points (>=2 points) is required")
	}
	for _, s := range j.Segments {
		t := SegType(strings.ToLower(s.Type))
		if !t.valid() {
			return nil, fmt.Errorf("segment override type %q invalid (road|bridge|tunnel|culvert)", s.Type)
		}
		if s.To <= s.From {
			return nil, fmt.Errorf("segment override from>=to: %+v", s)
		}
	}
	if j.Condition != "" && j.Condition != "existing" && j.Condition != "improved" {
		return nil, fmt.Errorf("condition %q invalid (existing|improved)", j.Condition)
	}
	if j.ConstructionStage != "" && j.ConstructionStage != "stage1" && j.ConstructionStage != "stage2" {
		return nil, fmt.Errorf("construction_stage %q invalid (stage1|stage2)", j.ConstructionStage)
	}
	if j.Structures != nil {
		if s := j.Structures.SlabCantilever; s != nil && (s.CantileverWidthM <= 0 || s.ThicknessM <= 0) {
			return nil, fmt.Errorf("slab_cantilever requires cantilever_width_m>0 and thickness_m>0")
		}
		if w := j.Structures.WallExisting; w != nil && (w.HeightM <= 0 || w.ThicknessM <= 0) {
			return nil, fmt.Errorf("wall_existing requires height_m>0 and thickness_m>0")
		}
		if w := j.Structures.WallExisting; w != nil && w.BackSlopeM > 0 && w.BackSlopeM < w.ThicknessM {
			return nil, fmt.Errorf("wall_existing back_slope_m must be >= thickness_m")
		}
		if r := j.Structures.RebarDowel; r != nil && (r.DiameterMM <= 0 || r.SpacingM <= 0) {
			return nil, fmt.Errorf("rebar_dowel requires diameter_mm>0 and spacing_m>0")
		}
	}
	if j.Facilities != nil && j.Facilities.Guardrail != nil && j.Facilities.Guardrail.HeightM <= 0 {
		return nil, fmt.Errorf("guardrail requires height_m>0 (declared value; no default is invented)")
	}
	if j.Name == "" {
		j.Name = "model"
	}
	return &j, nil
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "model"
	}
	return out
}
