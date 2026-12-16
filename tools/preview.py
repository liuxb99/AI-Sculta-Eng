#!/usr/bin/env python3
"""Render a preview PNG from a sculta OBJ (+ validate the sibling GLB).

Uses matplotlib 3D (software rendering of OBJ faces grouped by `o`),
which is available in this environment; trimesh is used only to verify
the GLB loads. This PNG is a visualization aid, not a geometric claim.
Usage: python3 tools/preview.py out/26106-model.obj out/preview.png
"""
import sys, os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
try:
    from mpl_toolkits.mplot3d.art3d import Poly3DCollection
except ImportError:
    from matplotlib.collections import Poly3DCollection
import numpy as np

COLORS = {
    "road": "#3a3a3c", "bridge_deck": "#b8b2a6", "piers": "#8a8a84",
    "tunnel_vault": "#b39b78", "lane_markings": "#ffffff", "terrain": "#7fae62",
    "retaining_wall": "#9a958c", "cantilever_slab": "#c9c2b2", "ac_overlay": "#3a3a3c",
    "rebar_dowel": "#8a3324", "drainage_ditch": "#6b7f8a", "guardrail": "#d8d8d2",
}
ALPHA = {"terrain": 0.35, "tunnel_vault": 0.85, "lane_markings": 0.9, "rebar_dowel": 0.95}

def load_obj(path):
    verts, groups, cur = [], None, None
    faces = {}
    for line in open(path):
        t = line.split()
        if not t: continue
        if t[0] == "o":
            cur = t[1]; faces.setdefault(cur, [])
        elif t[0] == "v":
            # OBJ axes: X=Easting, Y=Up, Z=-Northing -> store (E, N, Up)
            verts.append((float(t[1]), -float(t[3]), float(t[2])))
        elif t[0] == "f" and cur:
            idx = [int(w.split("/")[0]) - 1 for w in t[1:4]]
            faces[cur].append(idx)
    return np.array(verts), faces

def main():
    obj_path = sys.argv[1] if len(sys.argv) > 1 else "out/26106-model.obj"
    png_path = sys.argv[2] if len(sys.argv) > 2 else "out/preview.png"
    verts, faces = load_obj(obj_path)
    print("OBJ verts", len(verts), {k: len(v) for k, v in faces.items()})
    # GLB validation via trimesh if available
    glb = obj_path[:-4] + ".glb"
    if os.path.exists(glb):
        try:
            import trimesh
            sc = trimesh.load(glb)
            print("GLB loaded:", type(sc).__name__)
            if hasattr(sc, "geometry"):
                for name, g in sc.geometry.items():
                    print("  glb mesh", name, "verts", len(g.vertices), "faces", len(g.faces),
                          "watertight", g.is_watertight, "volume", round(float(g.volume), 2) if g.is_volume else "open")
        except Exception as e:
            print("GLB trimesh check failed:", e)
    # plot only vertices actually used by faces (cut models carry unused verts),
    # in local metres relative to the used bbox; z exaggerated x3 for visibility
    used = np.unique(np.concatenate([np.array(f).ravel() for f in faces.values() if len(f)]))
    sub = verts[used]
    lo = sub.min(axis=0)
    local = sub.copy()
    local[:, 0] -= lo[0]; local[:, 1] -= lo[1]; local[:, 2] = (local[:, 2] - lo[2]) * 3.0
    remap = {old: new for new, old in enumerate(used)}
    fig = plt.figure(figsize=(16, 9))
    views = [(32, -55, "oblique (from SE)"), (88, -90, "plan")]
    for k, (elev, azim, label) in enumerate(views):
        ax = fig.add_subplot(1, 2, k + 1, projection="3d")
        for name, fl in faces.items():
            if name == "terrain":
                fl = fl[::3]  # preview decimation only
            if not len(fl):
                continue
            idx = np.vectorize(remap.get)(np.array(fl))
            polys = local[idx]
            pc = Poly3DCollection(polys, alpha=ALPHA.get(name, 1.0),
                                  facecolor=COLORS.get(name, "#999999"),
                                  edgecolor="none", linewidths=0)
            ax.add_collection3d(pc)
        span = np.maximum(local.max(axis=0) - local.min(axis=0), 1)
        ax.set_xlim(0, span[0]); ax.set_ylim(0, span[1]); ax.set_zlim(0, span[2])
        try:
            ax.set_box_aspect(span / span.max())
        except Exception:
            pass
        ax.set_title(label)
        ax.set_xlabel("local E (m)"); ax.set_ylabel("local N (m)"); ax.set_zlabel("Up x3 (m)")
        ax.view_init(elev=elev, azim=azim)
    fig.suptitle("AI-Sculta preview (matplotlib software render of OBJ; same camera all variants; z x3)")
    plt.subplots_adjust(left=0.015, right=0.985, top=0.88, bottom=0.04, wspace=0.08)
    fig.savefig(png_path, dpi=110)
    print("wrote", png_path)

if __name__ == "__main__":
    main()
