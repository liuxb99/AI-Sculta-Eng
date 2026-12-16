package main

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
)

// Hand-written ASCII DXF reader (stdlib only).
// Supports LWPOLYLINE (codes 10/20 vertex pairs, 70 closed flag) and
// legacy POLYLINE + VERTEX + SEQEND. Bulges (42) are ignored in v1:
// vertices are connected straight. Layer from code 8.

type Vec2Z struct {
	X, Y, Z float64
	HasZ    bool
}

type Frag struct {
	Pts    []Vec2Z
	Layer  string
	Closed bool
	Kind   string // LWPOLYLINE or POLYLINE
}

type dxfPair struct {
	code int
	val  string
}

func readDXFPairs(path string) ([]dxfPair, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	pairs := make([]dxfPair, 0, len(lines)/2)
	for i := 0; i+1 < len(lines); i += 2 {
		code, err := strconv.Atoi(strings.TrimSpace(lines[i]))
		if err != nil {
			// Tolerate a stray line: skip one line and resync.
			i--
			continue
		}
		pairs = append(pairs, dxfPair{code, strings.TrimSpace(lines[i+1])})
	}
	return pairs, nil
}

func parseDXF(path string) ([]Frag, error) {
	pairs, err := readDXFPairs(path)
	if err != nil {
		return nil, err
	}
	var frags []Frag
	var cur *Frag
	var pendingX float64
	haveX := false
	flush := func() {
		if cur != nil && len(cur.Pts) >= 2 {
			frags = append(frags, *cur)
		}
		cur = nil
		haveX = false
	}
	for _, p := range pairs {
		switch p.code {
		case 0:
			if p.val == "VERTEX" && cur != nil && cur.Kind == "POLYLINE" {
				// vertex belongs to the open legacy POLYLINE: keep cur, reset pending xy
				haveX = false
				continue
			}
			flush()
			switch p.val {
			case "LWPOLYLINE":
				cur = &Frag{Layer: "0", Kind: "LWPOLYLINE"}
			case "POLYLINE":
				cur = &Frag{Layer: "0", Kind: "POLYLINE"}
			}
		}
		if cur == nil {
			continue
		}
		switch p.code {
		case 8:
			if cur.Kind == "LWPOLYLINE" || cur.Kind == "POLYLINE" {
				cur.Layer = p.val
			}
		case 70:
			if cur.Kind == "LWPOLYLINE" || cur.Kind == "POLYLINE" && len(cur.Pts) == 0 {
				if n, err := strconv.Atoi(p.val); err == nil && n&1 == 1 {
					cur.Closed = true
				}
			}
		case 10:
			if v, err := strconv.ParseFloat(p.val, 64); err == nil {
				pendingX = v
				haveX = true
			}
		case 20:
			if haveX {
				if v, err := strconv.ParseFloat(p.val, 64); err == nil {
					cur.Pts = append(cur.Pts, Vec2Z{X: pendingX, Y: v})
					haveX = false
				}
			}
		case 30:
			if len(cur.Pts) > 0 && !cur.Pts[len(cur.Pts)-1].HasZ {
				if v, err := strconv.ParseFloat(p.val, 64); err == nil {
					cur.Pts[len(cur.Pts)-1].Z = v
					cur.Pts[len(cur.Pts)-1].HasZ = true
				}
			}
		}
	}
	flush()
	return frags, nil
}

func fragLength(f Frag) float64 {
	L := 0.0
	for i := 1; i < len(f.Pts); i++ {
		L += math.Hypot(f.Pts[i].X-f.Pts[i-1].X, f.Pts[i].Y-f.Pts[i-1].Y)
	}
	return L
}

func dist2(a, b Vec2Z) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func distCP(a ChainPoint, b Vec2Z) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
