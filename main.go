package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const toolVersion = "0.1.0"

func sha256File(path string) (string, int64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", 0
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), int64(len(b))
}

type Manifest struct {
	// engcontract/v1 alignment fields (AI-EngContract SPEC/Schema)
	Schema           string         `json:"schema"`
	ContractVersion  string         `json:"contract_version"`
	ScultaContract   int            `json:"sculta_job_contract_version"`
	GeneratedBy      string         `json:"generated_by"`
	GeneratedAt      string         `json:"generated_at"`
	Units            map[string]any `json:"units"`
	CRS              map[string]any `json:"crs"`
	Vertical         map[string]any `json:"vertical"`
	Frame            map[string]any `json:"frame,omitempty"`
	Layers           []map[string]any `json:"layers,omitempty"`
	Models           []map[string]any `json:"models,omitempty"`
	Terrain          map[string]any `json:"terrain,omitempty"`
	BBoxTWD97        []float64      `json:"bbox_twd97,omitempty"`
	Condition        string         `json:"condition,omitempty"`
	ConstructionStage string        `json:"construction_stage,omitempty"`
	Structures       map[string]any `json:"structures,omitempty"`
	Camera           map[string]any `json:"camera,omitempty"`
	Tool             string         `json:"tool"`
	ToolVersion      string         `json:"tool_version"`
	Name             string         `json:"name"`
	Section          Section        `json:"section"`
	Inputs           map[string]any `json:"inputs"`
	Assembly         AssemblyInfo   `json:"centerline_assembly"`
	ChainageStartM   float64        `json:"chainage_start_m"`
	StationSpacingM  float64        `json:"station_spacing_m"`
	LengthM          float64        `json:"centerline_length_m"`
	StationCount     int            `json:"station_count"`
	SegmentLengthsM  map[SegType]float64 `json:"segment_lengths_m"`
	DEMMode          string         `json:"dem_mode,omitempty"`
	DEMOutOfRange    int            `json:"dem_samples_out_of_range,omitempty"`
	Piers            map[string]any `json:"piers"`
	BoundsCenterline Bounds         `json:"bounds_centerline_EPSG_E_N_Zup"`
	BoundsModel      Bounds         `json:"bounds_model_EPSG_E_N_Zup"`
	BoundsDEM        *Bounds        `json:"bounds_dem,omitempty"`
	LayerMapping     map[string]any `json:"layer_mapping"`
	Meshes           []MeshStat     `json:"meshes"`
	Outputs          []map[string]any `json:"outputs"`
	GLBOrigin        map[string]any `json:"glb_origin"`
	KnownLimitations []string       `json:"known_limitations"`
}

func run(jobPath, outDir string) error {
	job, err := loadJob(jobPath)
	if err != nil {
		return fmt.Errorf("job: %w", err)
	}
	var chain []ChainPoint
	var info AssemblyInfo
	srcDesc := ""
	if strings.TrimSpace(job.CenterlineDXF) != "" {
		p := job.resolve(job.CenterlineDXF)
		srcDesc = p
		chain, info, err = assembleFromDXF(p, job)
		if err != nil {
			return err
		}
	} else {
		chain, info = assembleFromPoints(job.CenterlinePts)
		srcDesc = fmt.Sprintf("embedded %d points", len(job.CenterlinePts))
	}
	var dem *DEM
	demDesc := ""
	if strings.TrimSpace(job.DemCSV) != "" {
		p := job.resolve(job.DemCSV)
		demDesc = p
		dem, err = loadDEM(p, job.Nodata)
		if err != nil {
			return fmt.Errorf("dem: %w", err)
		}
	}
	model, err := buildModel(job, chain, info, dem)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	name := sanitizeName(job.Name)
	glbBytes, origin, err := writeGLB(model)
	if err != nil {
		return fmt.Errorf("glb: %w", err)
	}
	glbPath := filepath.Join(outDir, name+".glb")
	if err := os.WriteFile(glbPath, glbBytes, 0o644); err != nil {
		return err
	}
	objStr, mtlStr, err := writeOBJ(model, name)
	if err != nil {
		return err
	}
	objPath := filepath.Join(outDir, name+".obj")
	mtlPath := filepath.Join(outDir, name+".mtl")
	if err := os.WriteFile(objPath, []byte(objStr), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(mtlPath, []byte(mtlStr), 0o644); err != nil {
		return err
	}
	svgPath := filepath.Join(outDir, name+"-section.svg")
	if err := os.WriteFile(svgPath, []byte(model.writeSectionSVG()), 0o644); err != nil {
		return err
	}
	inputs := map[string]any{"centerline_source": srcDesc}
	if strings.TrimSpace(job.CenterlineDXF) != "" {
		h, sz := sha256File(job.resolve(job.CenterlineDXF))
		inputs["centerline_dxf"] = map[string]any{"path_as_given": job.CenterlineDXF, "sha256": h, "bytes": sz}
	}
	if demDesc != "" {
		h, sz := sha256File(dem.resolvePath(job))
		inputs["dem_csv"] = map[string]any{"path_as_given": job.DemCSV, "sha256": h, "bytes": sz, "mode": dem.Mode, "points": len(dem.Points)}
	} else {
		inputs["dem_csv"] = nil
	}
	segLens := map[SegType]float64{}
	for k, v := range model.Stats.SegLengths {
		segLens[k] = v
	}
	bm := model.Stats.BoundsModel
	man := Manifest{
		Schema: "engcontract/v1", ContractVersion: "1.1.0", ScultaContract: 1,
		GeneratedBy: "AI-Sculta sculta " + toolVersion, GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Units: map[string]any{"length": "m", "drawing_units": "m", "unit_scale_to_m": 1.0},
		CRS:   map[string]any{"epsg": job.CRS.EPSG, "name": "TWD97 / TM2 zone 121", "status": "DETECTED_NOT_VERIFIED"},
		Vertical: map[string]any{"datum": "TWVD2001", "height_type": "orthometric", "geoid_offset_m": 0.0,
			"geoid_source": fmt.Sprintf("Heights treated as TWVD2001 orthometric H. GLB origin_up=%.0f = floor(min model z %.3f), derived from DEM spot elevations (source CSV datum unstated; TWVD2001 declared ASSUMED per F §12).", origin.Z, bm.MinZ)},
		Frame:             frameMap(chain, origin),
		Layers:            engLayers(job, model),
		Models:            engModels(model, origin),
		Terrain:           map[string]any{"fabricated": false, "source": demDesc, "mode": model.Stats.DemMode, "points": demPointCount(dem)},
		BBoxTWD97:         []float64{bm.MinX, bm.MinY, bm.MaxX, bm.MaxY},
		Condition:         job.Condition,
		ConstructionStage: job.ConstructionStage,
		Structures:        engStructures(job, model),
		Camera:            engCamera(job, model, origin),
		Tool:              "AI-Sculta sculta", ToolVersion: toolVersion,
		Name:              job.Name, Section: job.Section, Inputs: inputs, Assembly: info,
		ChainageStartM: job.ChainageStartM, StationSpacingM: job.StationSpacingM,
		LengthM: model.Stats.CenterlineLengthM, StationCount: model.Stats.StationCount,
		SegmentLengthsM: segLens, DEMMode: model.Stats.DemMode, DEMOutOfRange: model.Stats.DemOutOfRange,
		Piers: map[string]any{"count": model.Stats.PierCount, "dwg_pier_count": model.Stats.DWGPierCount, "abutment_count": model.Stats.AbutmentCount, "abutment_source": "東富田橋改建 橋台及基樁計算書1100112 via BridgeModeler evidence/r19-real-case/source.md (懸臂式, 總高9.9=底版2.5+台身4.9+背牆2.5×0.4, 趾/踵2.5, 橫長10, 支承距背牆0.45)", "dwg_pier_handles": model.PierHandles,
			"dowel_count": model.Stats.DowelCount, "skipped_buried": model.Stats.PierSkippedShort, "max_height_m": model.Stats.MaxPierHeightM, "spacing_m": job.PierSpacingM},
		BoundsCenterline: model.Stats.BoundsCenterline, BoundsModel: model.Stats.BoundsModel, BoundsDEM: model.Stats.BoundsDEM,
		LayerMapping: layerMappingNote(job),
		Meshes:       model.Stats.MeshSummary,
		GLBOrigin: map[string]any{"origin_easting_m": origin.E, "origin_northing_m": origin.N, "origin_up_m": origin.Z,
			"source": fmt.Sprintf("origin_up = floor(min model z %.3f) = %.0f (TWVD2001, see vertical.geoid_source)", bm.MinZ, origin.Z),
			"note":   "GLB vertices are local to this origin; node translation = (E, Z, -N). OBJ uses world coords in (E, Up, -N) axes."},
		KnownLimitations: limitations(),
	}
	if job.DesignProfileCSV != "" || job.CrossfallCSV != "" {
		man.Inputs["design_profile_csv"] = job.DesignProfileCSV
		man.Inputs["crossfall_csv"] = job.CrossfallCSV
		man.Inputs["design_covered_stations"] = model.Stats.DesignCoveredStations
		man.Inputs["crossfall_stations"] = model.Stats.CrossfallStations
	}
	if job.Exploded {
		man.Inputs["exploded"] = true
	}
	if job.CutWindow != nil {
		man.Inputs["cut_window"] = map[string]any{"from": job.CutWindow.From, "to": job.CutWindow.To}
	}
	if model.Stats.EdgeHasData {
		roadTop := map[string]any{
			"frac_below_minus_0_6m": model.Stats.EdgeRoadFracBelow06,
			"samples":               model.Stats.EdgeRoadSamples,
			"carved_samples":        model.Stats.EdgeRoadCarved,
		}
		if model.Stats.EdgeRoadSamples > 0 {
			roadTop["min_road_minus_terrain_m"] = model.Stats.EdgeRoadMinDiff
		}
		markTop := map[string]any{
			"frac_below_minus_0_6m": model.Stats.EdgeMarkFracBelow06,
			"samples":               model.Stats.EdgeMarkSamples,
			"carved_samples":        model.Stats.EdgeMarkCarved,
		}
		if model.Stats.EdgeMarkSamples > 0 {
			markTop["min_mark_minus_terrain_m"] = model.Stats.EdgeMarkMinDiff
		}
		man.Inputs["road_dem_clearance_edge"] = map[string]any{
			"widened_corridor_half_m": model.Stats.CorrHalfM,
			"road_top":                roadTop,
			"markings":                markTop,
			"method":                  "F §13 style sampling: road-top quad centroids + marking points vs terrain MESH surface (barycentric); frac denominator includes carved samples (over carved hole = not buried). Target frac(<-0.6m)<0.5%.",
		}
	}
	if model.Stats.HasRoadDemClearance {
		man.Inputs["road_dem_clearance"] = map[string]any{
			"min_road_minus_dem_m": model.Stats.MinRoadMinusDemM,
			"samples":              model.Stats.RoadDemSamples,
			"samples_road_below_dem": model.Stats.RoadBelowDemCount,
			"strategy": "corridor carve in-model: terrain vertices inside corridor lowered to roadZ-0.06 (same surfZ as road slab) and corridor-centroid terrain triangles skipped; road follows design profile where given (negative clearance = design cut below existing ground, legit) — no renderer displacement",
		}
	}
	for _, p := range []string{glbPath, objPath, mtlPath, svgPath} {
		h, sz := sha256File(p)
		kind := "glb"
		switch filepath.Ext(p) {
		case ".obj":
			kind = "obj"
		case ".mtl":
			kind = "mtl"
		case ".svg":
			kind = "section_svg"
		}
		man.Outputs = append(man.Outputs, map[string]any{"file": filepath.Base(p), "kind": kind, "bytes": sz, "sha256": h})
	}
	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return fmt.Errorf("manifest marshal: %w", err)
	}
	manPath := filepath.Join(outDir, "manifest.json")
	if err := os.WriteFile(manPath, mb, 0o644); err != nil {
		return err
	}
	fmt.Printf("sculta %s: %s\n", toolVersion, job.Name)
	fmt.Printf("  centerline: %.3f m, %d stations, spacing %.2f m, chainage_start %.2f\n", model.Stats.CenterlineLengthM, model.Stats.StationCount, job.StationSpacingM, job.ChainageStartM)
	fmt.Printf("  segments: road %.1f m, bridge %.1f m, tunnel %.1f m; piers %d (max %.2f m)\n", segLens[SegRoad], segLens[SegBridge], segLens[SegTunnel], model.Stats.PierCount, model.Stats.MaxPierHeightM)
	fmt.Printf("  dem: mode=%s out_of_range_samples=%d\n", model.Stats.DemMode, model.Stats.DemOutOfRange)
	for _, ms := range model.Stats.MeshSummary {
		fmt.Printf("  mesh %-15s verts %6d tris %6d mat %s\n", ms.Name, ms.Vertices, ms.Triangles, ms.Material)
	}
	fmt.Printf("  outputs -> %s\n", outDir)
	return nil
}

func (d *DEM) resolvePath(j *Job) string { return j.resolve(j.DemCSV) }

func demPointCount(d *DEM) int {
	if d == nil {
		return 0
	}
	return len(d.Points)
}

func frameMap(chain []ChainPoint, origin glbOrigin) map[string]any {
	az := 0.0
	if len(chain) >= 2 {
		dx := chain[len(chain)-1].X - chain[0].X
		dy := chain[len(chain)-1].Y - chain[0].Y
		az = math.Atan2(dx, dy) * 180 / math.Pi
		if az < 0 {
			az += 360
		}
	}
	return map[string]any{"name": "sculta site local frame (EPSG:3826)", "origin_epsg": 3826, "origin_e_m": origin.E, "origin_n_m": origin.N, "origin_h_m": origin.Z, "azimuth_deg": az}
}

// engLayers lists only REAL 26106 DWG layers (1151116, LibreDWG-verified)
// actually referenced by this model. Canonical names per SPEC §5; roles per
// LAYER-SEMANTICS KNOWN table. No tunnel/cantilever/dowel layer is claimed
// (absent in 26106 DWG — that geometry comes from structures.*).
func engLayers(job *Job, m *Model) []map[string]any {
	is26106 := strings.Contains(job.Name, "26106") || len(m.PierSites) > 0 ||
		(job.Structures != nil) || (job.Facilities != nil)
	if !is26106 {
		return nil
	}
	layers := []map[string]any{
		{"name": "C-ROAD-ALGN", "source_layer": "中心線", "role": "alignment", "entity_count": 1},
		{"name": "C-ROAD-PAVE", "source_layer": "97914AC路面", "role": "alignment", "entity_count": 102, "material": "asphalt"},
	}
	hasBridge := m.Stats.SegLengths[SegBridge] > 0 || len(m.PierSites) > 0
	if hasBridge {
		layers = append(layers,
			map[string]any{"name": "C-ROAD-BRIDGE", "source_layer": "橋墩位置", "role": "structure", "entity_count": 9, "material": "unknown"},
			map[string]any{"name": "C-ROAD-BRIDGE2", "source_layer": "LPD-_橋梁河道", "role": "structure", "entity_count": 21, "material": "unknown"},
		)
	}
	if m.Stats.SegLengths[SegCulvert] > 0 {
		layers = append(layers, map[string]any{"name": "C-STRM-STRC", "source_layer": "94431箱涵", "role": "drainage", "entity_count": 1})
	}
	if job.Structures != nil && job.Structures.WallExisting != nil {
		layers = append(layers, map[string]any{"name": "C-ROAD-RETWALL", "source_layer": "94433擋土牆", "role": "structure", "entity_count": 23, "material": "concrete"})
	}
	if job.Facilities != nil && job.Facilities.DrainageDitch != nil {
		layers = append(layers, map[string]any{"name": "C-STRM-STRC", "source_layer": "95116a露天溝、渠", "role": "drainage", "entity_count": 55})
	}
	if job.Facilities != nil && job.Facilities.Guardrail != nil {
		layers = append(layers, map[string]any{"name": "C-ROAD-FEAT", "source_layer": "94438紐澤西護欄", "role": "feature", "entity_count": 9})
	}
	return layers
}

func engModels(m *Model, origin glbOrigin) []map[string]any {
	matEnum := func(mat string) string {
		switch mat {
		case "asphalt":
			return "asphalt"
		case "steel":
			return "steel"
		case "terrain":
			return "soil"
		case "paint_white":
			return "other"
		default:
			return "concrete"
		}
	}
	layerOf := func(name string) string {
		switch name {
		case "bridge_deck", "piers", "abutments":
			return "C-ROAD-BRIDGE"
		case "retaining_wall":
			return "C-ROAD-RETWALL"
		case "cantilever_slab":
			return "C-ROAD-BRIDGE"
		case "ac_overlay":
			return "C-ROAD-PAVE"
		case "rebar_dowel":
			return "C-ROAD-FEAT"
		case "drainage_ditch":
			return "C-STRM-STRC"
		case "guardrail":
			return "C-ROAD-FEAT"
		case "tunnel_vault":
			return "C-ROAD-SHAP"
		case "terrain":
			return "C-TOPO-PNTS"
		case "lane_markings":
			return "C-ROAD-MARK"
		default:
			return "C-ROAD-PAVE"
		}
	}
	var out []map[string]any
	for _, mm := range m.Meshes {
		out = append(out, map[string]any{
			"name": mm.Name, "layer": layerOf(mm.Name), "material": matEnum(mm.Material),
			"origin_crs": 3826, "origin": map[string]any{"x": origin.E, "y": origin.N, "z": origin.Z},
			"rotation_euler_deg": []float64{0, 0, 0}, "scale": 1.0,
		})
	}
	return out
}

const dimProvenance = "AI-EngContract/examples/manifest.example.json declared dims (illustrative); 26106 DWG has NO such dimensions (A-road verified 0 hits for 懸臂/植筋 across 1151116/design_result/1151027/v3/xlsm) — DESIGN_NEW, not measured"

const wallMeasuredSource = "1151113_橫斷面圖.dwg (same content as 1151027_A5橫斷面圖*.bak, AC1018) 擋土牆圖層剖面實體 handle DC00 實測: 面高3.49 (y136.636->140.133=3.497)、頂厚0.50 (x44.099->43.599)、背坡總寬2.56 (至back toe x41.542); C路 LibreDWG + civilcad(acadrust) 雙引擎覆核同值, A第二輪 round-v111-A-r2/structures-measured.json — 實測真值 (VERIFIED)"

func engStructures(job *Job, m *Model) map[string]any {
	if job.Structures == nil {
		return nil
	}
	out := map[string]any{}
	// F §13-2: declaration must match built mesh — stage1 has no slab mesh,
	// so stage1 manifest omits slab_cantilever even though the job declares
	// the future slab dims (used internally for dowel protrusion formula).
	if s := job.Structures.SlabCantilever; s != nil && m.slabPresent() {
		mat := s.Material
		if mat == "" {
			mat = "concrete"
		}
		e := map[string]any{"cantilever_width_m": s.CantileverWidthM, "thickness_m": s.ThicknessM, "material": mat, "source": dimProvenance}
		if s.FromChainage != 0 || s.ToChainage != 0 {
			e["from_chainage"] = s.FromChainage
			e["to_chainage"] = s.ToChainage
		}
		out["slab_cantilever"] = e
	}
	if w := job.Structures.WallExisting; w != nil {
		mat := w.Material
		if mat == "" {
			mat = "concrete"
		}
		e := map[string]any{"height_m": w.HeightM, "thickness_m": w.ThicknessM, "material": mat, "source": wallMeasuredSource}
		if w.BackSlopeM > 0 {
			e["back_slope_m"] = w.BackSlopeM
		}
		if w.FaceOffsetM > 0 {
			e["face_offset_m"] = w.FaceOffsetM
		}
		out["wall_existing"] = e
	}
	if r := job.Structures.RebarDowel; r != nil {
		mat := r.Material
		if mat == "" {
			mat = "steel"
		}
		e := map[string]any{"diameter_mm": r.DiameterMM, "spacing_m": r.SpacingM, "embedment_m": r.EmbedmentM, "material": mat, "source": dimProvenance, "count": m.Stats.DowelCount}
		out["rebar_dowel"] = e
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func engCamera(job *Job, m *Model, origin glbOrigin) map[string]any {
	if job.Camera != nil {
		c := job.Camera
		epsg := c.OriginEPSG
		if epsg == 0 {
			epsg = 3826
		}
		fov := c.FOVVerticalDeg
		if fov == 0 {
			fov = 55
		}
		asp := c.Aspect
		if len(asp) != 2 {
			asp = []int{16, 9}
		}
		up := c.Up
		if len(up) != 3 {
			up = []float64{0, 0, 1}
		}
		return map[string]any{"origin_crs": epsg, "position": c.Position, "target": c.Target, "fov_vertical_deg": fov, "aspect": asp, "up": up}
	}
	b := m.Stats.BoundsModel
	ce, cn := (b.MinX+b.MaxX)/2, (b.MinY+b.MaxY)/2
	span := math.Max(b.MaxX-b.MinX, b.MaxY-b.MinY)
	return map[string]any{"origin_crs": 3826,
		"position": []float64{ce + span*0.7, cn - span*0.9, b.MaxZ + span*0.45},
		"target":   []float64{ce, cn, (b.MinZ+b.MaxZ)/2},
		"fov_vertical_deg": 55.0, "aspect": []int{16, 9}, "up": []float64{0, 0, 1}}
}

// layerMappingNote documents the layer->type mapping actually used, plus the
// F-road pre-check of the REAL 26106 DWG layers (橋墩位置 / LPD-_橋梁河道 are
// bridge; 26106 has no tunnel layer — TUNNEL is optional/generic).
func layerMappingNote(j *Job) map[string]any {
	r, b, t, c := j.Layers.list()
	return map[string]any{
		"configured": map[string][]string{"road": r, "bridge": b, "tunnel": t, "culvert": c},
		"real_26106_dwg": map[string]any{
			"road":    "CL (road-plan.dxf main centerline layer); DWG 1151116 equivalent canonical source_layer=中心線",
			"bridge":  "橋墩位置 (9 ent), LPD-_橋梁河道 (21 ent), 既有橋墩、橋台 (6 ent) — LibreDWG-verified in 1151116_plan_profile.dwg; matched by unicode name, LPD-_* prefix wildcard on raw Big5/ANSI_950 bytes, or big5:<hex> entry",
			"tunnel":  "none in 26106 — TUNNEL retained as optional generic name only; no tunnel layer is claimed in manifest layers[]",
			"culvert": "94431箱涵 (1 ent), 94432管涵 (213 ent) mapped to culvert segment type (road surface draped, counted in segment_lengths_m)",
		},
	}
}

func limitations() []string {
	return []string{
		"DXF: ASCII LWPOLYLINE/POLYLINE only; bulge arcs are straightened between vertices; non-UTF-8 (Big5 ANSI_950) layer names match only via ASCII-prefix wildcard (e.g. LPD-_*) or a big5:<hex> layer entry — pure-Chinese Big5 names need the hex form.",
		"Centerline stitching: longest classified fragment is the seed chain; other fragments attach only within 2.5 m of an end. Disconnected fragments are ignored and counted in manifest.",
		"Road surface: DEM-draped per offset by default; when design_profile_csv+crossfall_csv are given (real CivilCAD 26106_xsection_overlay data), centre grade follows the design profile (20 m parabola stations, linear interp) with real crossfall/superelevation formula. No earthwork balancing in v1.",
		"Bridge deck = straight grade between segment-end heights (+deck_lift_m); piers are parametric boxes at pier_spacing_m (skipped when buried), or DWG-measured pier solids when bridge_piers.csv is given.",
		"Wall dimensions are MEASURED (1151113 DWG handle DC00 section, double-engine verified); cantilever/dowel dims are job-declared DESIGN_NEW (EngContract example values; A-road verified no design dims exist in 1151116/design_result/1151027/v3/xlsm); guardrail height is ASSUMED job-declared. See structures.*.source in manifest.",
		"Tunnel road = straight grade between portal DEM heights; vault is a semicircular arch tube with portal collars, no lining/ventilation/lighting detail.",
		"Terrain mesh (if enabled) is a resampled context surface (terrain_grid), not a survey-grade TIN; road-corridor triangles are carved/lowered in-model so the road structure is never buried under coarse terrain facets.",
		"GLB vertices are origin-local float32 (node translation carries EPSG origin); OBJ carries full-precision world text coords but its Y is Up (-North in Z).",
	}
}

func main() {
	jobPath := flag.String("input", "", "job JSON (contract v1)")
	outDir := flag.String("out", "out", "output directory")
	ver := flag.Bool("version", false, "print version")
	flag.Parse()
	if *ver {
		fmt.Printf("sculta %s (AI-Sculta, Go stdlib only)\n", toolVersion)
		return
	}
	if *jobPath == "" && flag.NArg() >= 1 {
		*jobPath = flag.Arg(0)
	}
	if *jobPath == "" {
		fmt.Fprintln(os.Stderr, "usage: sculta -input job.json -out outdir")
		os.Exit(2)
	}
	if err := run(*jobPath, *outDir); err != nil {
		fmt.Fprintln(os.Stderr, "sculta:", err)
		os.Exit(1)
	}
}
