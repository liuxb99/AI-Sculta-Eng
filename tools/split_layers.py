#!/usr/bin/env python3
"""Derive a layered demo DXF from the REAL 26106 centerline.

Reads the longest LWPOLYLINE on layer CL from testdata/26106-road-plan.dxf
(real AI-CivilCAD geometry, 913 pts) and writes testdata/26106-layered.dxf
with that same geometry split by chainage fraction into layers
ROAD / BRIDGE / TUNNEL / ROAD. Only the layer assignment is synthetic
(demo design intent); every vertex coordinate is copied from the real
centerline. Boundary vertices are shared between adjacent fragments.
"""
import math, os, sys

SRC = os.path.join(os.path.dirname(__file__), "..", "testdata", "26106-road-plan.dxf")
DST = os.path.join(os.path.dirname(__file__), "..", "testdata", "26106-layered.dxf")
# (fraction_from, fraction_to, layer) — fractions chosen from the real DEM
# profile along this centerline: TUNNEL over the s~360-690 hill crest
# (DEM peak ~119 m), BRIDGE over s~1157-1500 where the straight grade chord
# rises up to ~2.9 m above the DEM valley (piers actually form there).
SPLIT = [(0.0, 0.20, "ROAD"), (0.20, 0.38, "TUNNEL"), (0.38, 0.64, "ROAD"), (0.64, 0.83, "BRIDGE"), (0.83, 1.0, "ROAD")]

def longest_cl(path):
    lines = open(path, errors="replace").read().splitlines()
    pairs = []
    i = 0
    while i + 1 < len(lines):
        try: code = int(lines[i].strip())
        except Exception: i += 1; continue
        pairs.append((code, lines[i+1].strip())); i += 2
    best, cur = [], None
    def flush():
        nonlocal cur, best
        if cur and cur[0] == "CL" and len(cur[1]) > len(best):
            best = cur[1]
        cur = None
    x = None
    for c, v in pairs:
        if c == 0:
            flush()
            if v == "LWPOLYLINE": cur = ["0", []]; x = None
        elif cur:
            if c == 8: cur[0] = v
            elif c == 10: x = float(v)
            elif c == 20 and x is not None:
                cur[1].append((x, float(v))); x = None
    flush()
    return best

def main():
    pts = longest_cl(SRC)
    assert len(pts) > 100, len(pts)
    cum = [0.0]
    for a, b in zip(pts, pts[1:]):
        cum.append(cum[-1] + math.hypot(b[0]-a[0], b[1]-a[1]))
    L = cum[-1]
    def at(s):
        import bisect
        i = bisect.bisect_left(cum, s)
        if i == 0: return pts[0]
        if i >= len(pts): return pts[-1]
        f = (s - cum[i-1]) / (cum[i]-cum[i-1])
        return (pts[i-1][0] + (pts[i][0]-pts[i-1][0])*f, pts[i-1][1] + (pts[i][1]-pts[i-1][1])*f)
    out = ["0","SECTION","2","HEADER","9","$ACADVER","1","AC1009","0","ENDSEC",
           "0","SECTION","2","ENTITIES"]
    for f0, f1, layer in SPLIT:
        s0, s1 = f0*L, f1*L
        seg = [at(s0)]
        # interior real vertices strictly inside, downsampled x3 + segment ends
        interior = [p for p, s in zip(pts, cum) if s0 < s < s1]
        seg += interior[::3]
        seg.append(at(s1))
        # dedupe consecutive
        clean = [seg[0]]
        for p in seg[1:]:
            if math.hypot(p[0]-clean[-1][0], p[1]-clean[-1][1]) > 1e-9: clean.append(p)
        out += ["0","LWPOLYLINE","8",layer,"70","0","90",str(len(clean))]
        for x, y in clean:
            out += ["10", f"{x:.4f}", "20", f"{y:.4f}"]
        print(layer, f"{s0:.1f}..{s1:.1f} m  npts={len(clean)}")
    out += ["0","ENDSEC","0","EOF"]
    open(DST, "w").write("\n".join(out) + "\n")
    print("total length", L, "->", DST)

if __name__ == "__main__":
    main()
