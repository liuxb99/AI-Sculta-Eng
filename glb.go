package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
)

// Hand-written binary glTF 2.0 (GLB) writer, stdlib only.
// Coordinate mapping: glTF (X=East, Y=Up, Z=-North).
// Vertices are stored LOCAL (relative to origin Oe,On,Oz) to preserve
// float32 precision at EPSG:3826 coordinate magnitudes; the node
// translation carries the origin. Origin is exported in extras+manifest.

type glbOrigin struct {
	E float64
	N float64
	Z float64
}

func modelOrigin(m *Model) glbOrigin {
	b := m.Stats.BoundsModel
	return glbOrigin{
		E: (b.MinX + b.MaxX) / 2,
		N: (b.MinY + b.MaxY) / 2,
		Z: math.Floor(b.MinZ),
	}
}

var materialColors = map[string][4]float64{
	"asphalt":       {0.16, 0.16, 0.17, 1},
	"concrete":      {0.62, 0.62, 0.60, 1},
	"concrete_dark": {0.45, 0.45, 0.44, 1},
	"vault":         {0.55, 0.50, 0.42, 1},
	"paint_white":   {0.95, 0.95, 0.95, 1},
	"terrain":       {0.36, 0.48, 0.30, 1},
}

func writeGLB(m *Model) ([]byte, glbOrigin, error) {
	origin := modelOrigin(m)
	var bin bytes.Buffer
	type bv struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
	}
	type acc struct {
		BufferView int       `json:"bufferView"`
		Component  int       `json:"componentType"`
		Count      int       `json:"count"`
		Type       string    `json:"type"`
		Min        []float64 `json:"min,omitempty"`
		Max        []float64 `json:"max,omitempty"`
	}
	var bvs []bv
	var accs []acc
	addBV := func(data []byte) int {
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		bvs = append(bvs, bv{0, bin.Len(), len(data)})
		bin.Write(data)
		return len(bvs) - 1
	}
	// local ENU -> glTF local (x=E-Oe, y=Up-Oz, z=On-N)
	toLocal := func(v [3]float64) [3]float64 {
		return [3]float64{v[0] - origin.E, v[2] - origin.Z, origin.N - v[1]}
	}
	toLocalN := func(n [3]float64) [3]float64 {
		return [3]float64{n[0], n[2], -n[1]}
	}
	var meshes []map[string]any
	var nodes []map[string]any
	matIndex := map[string]int{}
	var mats []map[string]any
	getMat := func(name string) int {
		if i, ok := matIndex[name]; ok {
			return i
		}
		col, ok := materialColors[name]
		if !ok {
			col = [4]float64{0.7, 0.7, 0.7, 1}
		}
		ds := name == "vault"
		mat := map[string]any{
			"name": name,
			"pbrMetallicRoughness": map[string]any{
				"baseColorFactor": col,
				"metallicFactor":  0.0,
				"roughnessFactor": 0.95,
			},
		}
		if ds {
			mat["doubleSided"] = true
		}
		mats = append(mats, mat)
		matIndex[name] = len(mats) - 1
		return matIndex[name]
	}
	for _, mm := range m.Meshes {
		norm := mm.normals()
		pos := make([]float32, 0, len(mm.Verts)*3)
		nor := make([]float32, 0, len(mm.Verts)*3)
		mn := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		mx := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for i, v := range mm.Verts {
			l := toLocal(v)
			pos = append(pos, float32(l[0]), float32(l[1]), float32(l[2]))
			ln := toLocalN(norm[i])
			nor = append(nor, float32(ln[0]), float32(ln[1]), float32(ln[2]))
			for k := 0; k < 3; k++ {
				mn[k] = math.Min(mn[k], l[k])
				mx[k] = math.Max(mx[k], l[k])
			}
		}
		idx := make([]uint32, 0, len(mm.Faces)*3)
		for _, f := range mm.Faces {
			idx = append(idx, uint32(f[0]), uint32(f[1]), uint32(f[2]))
		}
		posB := new(bytes.Buffer)
		_ = binary.Write(posB, binary.LittleEndian, pos)
		norB := new(bytes.Buffer)
		_ = binary.Write(norB, binary.LittleEndian, nor)
		idxB := new(bytes.Buffer)
		_ = binary.Write(idxB, binary.LittleEndian, idx)
		pa := len(accs)
		accs = append(accs,
			acc{addBV(posB.Bytes()), 5126, len(mm.Verts), "VEC3", []float64{mn[0], mn[1], mn[2]}, []float64{mx[0], mx[1], mx[2]}},
			acc{addBV(norB.Bytes()), 5126, len(mm.Verts), "VEC3", nil, nil},
			acc{addBV(idxB.Bytes()), 5125, len(idx), "SCALAR", nil, nil},
		)
		mi := len(meshes)
		meshes = append(meshes, map[string]any{
			"name": mm.Name,
			"primitives": []map[string]any{{
				"attributes": map[string]int{"POSITION": pa, "NORMAL": pa + 1},
				"indices":    pa + 2,
				"material":   getMat(mm.Material),
				"mode":       4,
			}},
		})
		nodes = append(nodes, map[string]any{
			"name":        mm.Name,
			"mesh":        mi,
			"translation": []float64{origin.E, origin.Z, -origin.N},
		})
	}
	gltf := map[string]any{
		"asset": map[string]any{
			"version": "2.0",
			"generator": "AI-Sculta sculta (Go stdlib hand-written glTF writer)",
			"extras": map[string]any{
				"sculta_crs_epsg":          m.Job.CRS.EPSG,
				"sculta_unit":              m.Job.CRS.Unit,
				"origin_easting_m":         origin.E,
				"origin_northing_m":        origin.N,
				"origin_up_m":              origin.Z,
				"axis_mapping":             "glTF = (East, Up, -North); vertices local, node translation = origin",
			},
		},
		"scene":      0,
		"scenes":     []map[string]any{{"nodes": nodeIndices(len(nodes)), "name": "sculta"}},
		"nodes":      nodes,
		"meshes":     meshes,
		"materials":  mats,
		"accessors":  accs,
		"bufferViews": bvs,
		"buffers":    []map[string]any{{"byteLength": bin.Len()}},
	}
	if ex, ok := gltf["asset"].(map[string]any)["extras"].(map[string]any); ok {
		if m.Job.Condition != "" {
			ex["condition"] = m.Job.Condition
		}
		if m.Job.ConstructionStage != "" {
			ex["construction_stage"] = m.Job.ConstructionStage
		}
	}
	js, err := json.Marshal(gltf)
	if err != nil {
		return nil, origin, err
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	binBytes := bin.Bytes()
	for len(binBytes)%4 != 0 {
		binBytes = append(binBytes, 0)
	}
	var out bytes.Buffer
	hdr := struct {
		Magic   uint32
		Version uint32
		Length  uint32
	}{0x46546C67, 2, uint32(12 + 8 + len(js) + 8 + len(binBytes))}
	_ = binary.Write(&out, binary.LittleEndian, hdr)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(js)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x4E4F534A))
	out.Write(js)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(binBytes)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x004E4942))
	out.Write(binBytes)
	if out.Len() < 12 {
		return nil, origin, fmt.Errorf("glb write failed")
	}
	return out.Bytes(), origin, nil
}

func nodeIndices(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}
