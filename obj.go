package main

import (
	"fmt"
	"strings"
)

// OBJ writer. Axes follow glTF convention for consistency:
// X=Easting(m), Y=Up(m), Z=-Northing(m), full world precision (text).
// A companion .mtl is written with the same base name.

func writeOBJ(m *Model, base string) (obj string, mtl string, err error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# AI-Sculta model: %s\n", m.Job.Name)
	fmt.Fprintf(&b, "# CRS EPSG:%d unit %s | axes: X=Easting(m) Y=Up(m) Z=-Northing(m) (glTF convention, world coords)\n", m.Job.CRS.EPSG, m.Job.CRS.Unit)
	fmt.Fprintf(&b, "# Source centerline length %.3f m, stations %d\n", m.Stats.CenterlineLengthM, m.Stats.StationCount)
	fmt.Fprintf(&b, "mtllib %s.mtl\n", base)
	offset := 1
	var mb strings.Builder
	for _, mm := range m.Meshes {
		fmt.Fprintf(&b, "o %s\n", mm.Name)
		fmt.Fprintf(&b, "usemtl %s\n", mm.Material)
		for _, v := range mm.Verts {
			// world glTF axes: (E, Up, -N)
			fmt.Fprintf(&b, "v %.3f %.3f %.3f\n", v[0], v[2], -v[1])
		}
		for _, f := range mm.Faces {
			fmt.Fprintf(&b, "f %d %d %d\n", offset+int(f[0]), offset+int(f[1]), offset+int(f[2]))
		}
		offset += len(mm.Verts)
		if _, done := materialColors[mm.Material]; done {
			col := materialColors[mm.Material]
			fmt.Fprintf(&mb, "newmtl %s\nKd %.4f %.4f %.4f\nd 1.0000\nillum 2\n\n", mm.Material, col[0], col[1], col[2])
		}
	}
	return b.String(), mb.String(), nil
}
