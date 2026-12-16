# AI-Sculta

Go stdlib-only 單一執行檔 `sculta`：接收 CivilCAD 工程幾何（DXF 中心線）+ GeoEarth
地形（DEM CSV），生成真尺寸三維工程模型（道路構造、橋梁/隧道、擋土牆、懸臂版、
植筋、排水溝、護欄沿中心線掃掠），輸出 binary GLB（手寫 glTF writer）+ OBJ +
橫斷面 SVG + 對齊 `engcontract/v1` 的 `manifest.json`。

> 本 repo 為新建（Sculta 此前不存在，AI-BIM ENGINE_MATRIX 僅提及 Forma/Sculta 不可得）。
> manifest 可直接以 AI-EngContract 驗證器檢驗（見下「驗證」）。

## 建置與執行

```sh
go build -o sculta .          # 無外部相依，僅 Go stdlib
go test ./...                 # 7 項測試（含圖層 Big5/萬用字元、結構階段邏輯）
./sculta -input testdata/job-26106-real.json     -out out-real      # 真實 26106（10.854m 寬 + DWG 橋墩/橋台）
./sculta -input testdata/job-26106-existing.json -out out-existing  # 現況
./sculta -input testdata/job-26106-stage1.json   -out out-stage1    # 施工一階段（既有牆保留 + 植筋外露）
./sculta -input testdata/job-26106-stage2.json   -out out-stage2    # 二階段（懸臂版完成）
./sculta -input testdata/job-26106-improved.json -out out-improved  # 改善後最終（AC 蓋面 + 護欄移至版緣）
./sculta -input testdata/job-26106-cut.json      -out out-cut       # 三維剖切 exploded（1K+850–880）
./sculta -input testdata/job-26106-layered.json  -out out           # 圖層分類示範（ROAD/BRIDGE/TUNNEL 分層 DXF）
./sculta -input testdata/job-taipei-grid.json    -out out-taipei    # 內嵌點列 + 真格網 DEM
```

驗證（D 路驗證器，manifest + GLB 分開跑；`--dwgread-json` 啟用真圖層檢查）：

```sh
python3 /root/workspace/AI-EngContract/tools/verify_contract.py out-real/manifest.json --dwgread-json <dwgread.json>
python3 /root/workspace/AI-EngContract/tools/verify_contract.py --glb out-real/26106-real.glb
```

## 輸入契約 v1（job JSON，向後相容增補）

```json
{
  "version": 1, "name": "26106-real",
  "centerline_dxf": "26106-road-plan.dxf",          // 或 centerline_points 二選一
  "dem_csv": "dem-26106-spot.csv",                   // x,y,h（格網雙線性 / 散點 IDW 自動偵測）
  "design_profile_csv": "design-elevations-26106.csv", // 選填：設計中心高程（縱曲線拋物線逐樁）
  "crossfall_csv": "crossfall-26106.csv",            // 選填：左右橫坡/超高逐樁公式
  "section": {"width": 10.854, "lane": 3.25, "shoulder": 0, "thickness": 0.5,
              "left_edge_m": 5.427, "right_edge_m": 5.427},
  "layers": {"road": "CL", "bridge": "BRIDGE,橋墩位置,LPD-_橋梁河道,LPD-_*,既有橋墩、橋台,big5:bef4bc5ba6ecb86d",
             "tunnel": "TUNNEL", "culvert": "94431*,94432*"},
  "crs": {"epsg": 3826, "unit": "m"},
  "chainage_start_m": 1000, "station_spacing_m": 5, "pier_spacing_m": 25, "deck_lift_m": 0,
  "segments": [{"from": 1245, "to": 1470, "type": "bridge"}, {"from": 2525, "to": 2625, "type": "bridge"}],
  "bridge_piers": {"csv": "dwg-piers-1151116.csv", "thickness_m": 1.2},
  "condition": "existing", "construction_stage": "stage1",
  "structures": {
    "slab_cantilever": {"cantilever_width_m": 1.5, "thickness_m": 0.25, "material": "concrete", "side": "right", "from_chainage": 1700, "to_chainage": 2100},
    "wall_existing":   {"height_m": 3.2, "thickness_m": 0.5, "material": "concrete", "side": "right", "face_offset_m": 6.207, "from_chainage": 1700, "to_chainage": 2100},
    "rebar_dowel":     {"diameter_mm": 16, "spacing_m": 0.2, "embedment_m": 0.3, "material": "steel", "side": "right", "from_chainage": 1700, "to_chainage": 2100}
  },
  "facilities": {
    "drainage_ditch": {"side": "right", "edge_offset_m": 5.427, "invert_offset_m": 5.817, "depth_m": 0.9, "outer_offset_m": 6.207},
    "guardrail":      {"side": "both", "height_m": 0.81, "inset_m": 0.35}
  },
  "final_state": true, "exploded": false, "cut_window": {"from": 1850, "to": 1880},
  "camera": {"origin_epsg": 3826, "position": [296200, 2616100, 700], "target": [294862, 2617601, 114], "fov_vertical_deg": 55, "aspect": [16, 9], "up": [0, 0, 1]},
  "include_terrain": true, "terrain_grid": 48
}
```

| 欄位 | 說明 |
|---|---|
| `centerline_dxf` / `centerline_points` | 二選一。DXF 僅 ASCII `LWPOLYLINE`/`POLYLINE+VERTEX`（手寫 parser，bulge 直線化）。內嵌點可 `[x,y]`/`[x,y,z]`/`{x,y,z,type}`。 |
| `dem_csv` | `x,y,h`（別名兼容）。規則格網→雙線性；散點→IDW(k=12)。可省略。 |
| `design_profile_csv`+`crossfall_csv` | 給了就用真實設計縱斷面（中心高程逐樁線性插值）+ 橫坡公式 `z(off)=centre ∓ pct%·off`（含超高分區）取代 DEM 披覆；範圍外站回退 DEM。 |
| `section` | `width/lane/shoulder/thickness`（對稱，v1）或 `left_edge_m/right_edge_m`（非對稱真模板）：offsets = [-L,-lane,0,+lane,+R]。 |
| `layers` | ASCII 不敏感；逗號多值；`前綴*` 萬用；`big5:<hex>` 原始位元比對。預設見圖層驗證表。 |
| `segments` | 絕對里程強制型態（road/bridge/tunnel/culvert），覆蓋圖層判定。 |
| `bridge_piers` | DWG 實測橋墩段 CSV（x1,y1,x2,y2,handle）→ 墩身實體 + 兩端懸臂式橋台（東富田橋真值，見下）。給了就不用參數柱列。 |
| `condition`/`construction_stage` | `existing\|improved` × `stage1\|stage2`（EngContract §7.3）。`final_state` 區分改善後最終態（蓋 AC + 護欄上版緣）。 |
| `structures.*` | 尺寸**全部由 job 宣告**，sculta 不自編預設（缺值直接拒絕執行）。出處見尺寸表。 |
| `facilities.*` | 排水溝（模板相對尺寸）、護欄（高度須宣告，來源標 ASSUMED）。 |
| `exploded`+`cut_window` | 剖切模型：只建窗口內構造，懸臂版上抬外移、牆下移、護欄再外移、植筋原位露出。 |
| `camera` | EngContract 共用相機；四模型給同一字面值即同視角。 |

中心線拼接：最長分類片段為主鏈（CL 主線 913 點），其餘僅端點 2.5 m 內拼接；
`FragmentsTotal` 口徑見 manifest `centerline_assembly.note`（230 = 全檔多段線，含 DESIGN 重複與 90 條站位 tick）。

## 真實尺寸出處（禁止自編）

| 元素 | 尺寸 | 來源（實測/宣告） |
|---|---|---|
| 路面總寬 | **10.854 m**（edge ±5.427） | F 路 §12 實測（1151116 DWG AC 路面量測）；CivilCAD 設計模板 edge −4.861/+4.946（9.807）為另一口徑，差異已在本表揭露，升級版採 F 實測總寬 |
| 車道 | 3.25 m ×2（lane 線 ±3.25） | AI-CivilCAD `26106_xsection_overlay/csv/design_surface_points.csv`（1151113 橫斷面模板） |
| 側溝（右） | edge 5.427 → 溝底 5.817（深 0.90）→ 外緣 6.207 | 同上模板相對尺寸（原 +4.946/+5.336/+5.726、深 0.90）平移至 10.854 寬口徑 |
| 縱斷面/超高 | 中心高程逐樁 + 左右橫坡%（含超高分區） | `design_elevations.csv`、`crossfall.csv`（CivilCAD 26106_xsection_overlay，豎曲線拋物線，QC 最大誤差 8e-7 m） |
| 橋墩位置 | 9 段 transverse 線（西 6：abs 1265/1305/1345/1380/1415/1450；東 3：2545/2575/2605） | 1151116 DWG 圖層 `橋墩位置` LibreDWG 抽出，handle 見 `testdata/dwg-piers-1151116.csv`；橋段窗口 1245–1470 / 2525–2625 由墩位 ±20 m 推得 |
| 橋台（懸臂式） | 總高 9.9（底版 2.5 + 台身 4.9 + 背牆 2.5×0.4）、趾/踵各 2.5、台身底寬 1.6、橫長 10、支承距背牆 0.45 | 東富田橋改建《橋台及基樁計算書1100112》via BridgeModeler `evidence/r19-real-case/source.md`（橋台設計 r34–48） |
| 懸臂版 | 外挑 1.5 m、厚 0.25、concrete | **DESIGN_NEW**：AI-EngContract `examples/manifest.example.json` 宣告值；DWG 內無此尺寸（A 路實查 0 命中），manifest `structures.*.source` 明示 |
| 既有擋土牆 | **面高 3.49、頂厚 0.50、背坡總寬 2.56**（梯形斷面：前牆面豎直、頂厚 0.5、背坡自頂背斜下至距牆面 2.56 的牆趾）、concrete、面 offset 6.207（溝外緣，job 宣告擺位） | **實測真值**：`1151113_橫斷面圖.dwg`（與 `1151027_A5橫斷面圖*.bak` 同內容，AC1018）`擋土牆` 圖層剖面實體 **handle DC00**（y136.636→140.133 面高 3.497、x44.099→43.599 頂厚 0.500、背趾 x41.542 總寬 2.557）；C 路以 LibreDWG + civilcad(acadrust) 雙引擎覆核同值，A 第二輪 `round-v111-A-r2/structures-measured.json` 同口徑（VERIFIED）。1151116 的 23 實體僅平面線（無斷面） |
| 植筋 | D16、間距 0.2、埋深 0.3、steel；外露長 = 懸臂寬−0.8（公式宣告） | 同上 EngContract 範例（DESIGN_NEW）；DWG 無植筋圖層/尺寸 |
| 護欄 | 高 0.81、edge 內縮 0.35、紐澤西型斷面近似 | **ASSUMED** job 宣告（DWG `94438紐澤西護欄` 9 實體僅平面，無型式高 DIMENSION）；待 D/Lead 給標準值 |
| 鋪面厚度 | slab 0.5（job 宣告）；AC 蓋面 0.05 於最終態 | 0.5 為 job 宣告值；「加鋪 0.05」見 1151113 QC 註記（CANDIDATE） |

### F-12 §7 尺寸鏈對照（範本 30.25 m 用地寬，1:200）

A 路權威來源 `docs/road-design/TEMPLATE_ANALYSIS.zh-TW.md §7`（METHOD+ESTIMATED）13 格：
側溝 1.0 / 綠帶邊界 2.0 / 慢車道 3.50 / 快車道 3.50 / 分向臺 0.50 / 分隔島 2.00 / 0.50 / 3.50 / 3.50 / 2.0 / 1.0 等合計 30.25 m。
26106（1151113 模板）對應關係：側溝 → 右側溝（上表，實測模板）；慢/快車道 → 3.25×2 雙車道（無機慢分離）；分向臺/分隔島/綠帶 → **26106 無此元素，標缺席不虛構**。七類著色對齊（F 驗收）：一般路段鋪面=`road`、橋梁=`bridge_deck`+`piers`+`abutments`、RC 懸臂版=`cantilever_slab`、擋土牆=`retaining_wall`、排水溝=`drainage_ditch`、護欄=`guardrail`、鋪面蓋層=`ac_overlay`（+植筋=`rebar_dowel`）。

## 圖層驗證表（26106 原始 DWG，LibreDWG dwgread -O JSON 抽取複驗）

母檔 `AI-CivilCAD/data/truth/1151116_plan_profile.dwg`（AC1018，197 層，exit 0）。
Big5 hex 以 classic Big5 編碼，三方一致（本表計算值 = AI-EngContract LAYER-SEMANTICS 值）。

| 真實層名 | Big5 hex | 實體數 | Sculta 對應 | 比對方式 |
|---|---|---|---|---|
| `中心線` | `a4a4a4dfbd75` | 1 | road（DWG 等效層；DXF 主線在 `CL`） | unicode 精確 |
| `橋墩位置` | `bef4bc5ba6ecb86d` | 9 | bridge seeds + `bridge_piers` 實體（handle 0-2-56456…56463, 0-3-88068） | unicode / `big5:bef4bc5ba6ecb86d`（預設含） |
| `LPD-_橋梁河道` | `4c50442d5fbef4b1e7aa65b944` | 21 | bridge | unicode / `LPD-_*` 前綴（Big5 原始位元亦可） |
| `既有橋墩、橋台` | `ac4aa6b3bef4bc5ba142bef4a578` | 6 | bridge | unicode 精確（預設已補，D 缺口④-2） |
| `94431箱涵` | `3934343331bd63b25b` | 1 | culvert | 前綴 `94431*` |
| `94432管涵` | `3934343332badeb25b` | 213 | culvert | 前綴 `94432*`（D 缺口④-1 已補） |
| `94433擋土牆` | `3934343333bed7a467c0f0` | 23 | 非 segment；`structures.wall_existing` 宣告幾何（manifest layers 引用此真層） | — |
| `94438紐澤西護欄` | `3934343338afc3bf41a6e8c540c4e6` | 9 | 非 segment；`facilities.guardrail` 宣告幾何 | — |
| `97914AC路面` | `39373931344143b8f4adb1` | 102 | pavement（section 參數決定，非分類） | — |
| `95116a露天溝、渠` | `393531313661c553a4d1b7bea142b4eb` | 55 | `facilities.drainage_ditch` 宣告（manifest layers 引用） | — |
| 隧道 / 懸臂版 / 植筋 | —（實測不存在） | 0 | **不宣稱任何圖層**；幾何一律走 `structures.*` 宣告（D L04 紅線） | manifest layers[] 不含此類層名 |

W4 合法化（2026-12-16，D 已修 SPEC §5 並合主線 `0d1b10c4`）：`C-ROAD-PAVE`/`C-ROAD-BRIDGE`/`C-ROAD-BRIDGE2`
為 Sculta 生成器專用典範層（§5「生成器圖層規則」），使用條件三項本 repo 皆滿足——每層具
`source_layer` 且存在於 DWG 層表（L05）、`entity_count` 為 DWG 實測計數、role/material 對齊
（PAVE←AC asphalt，BRIDGE/BRIDGE2 role=structure、material=`unknown` 不猜 RC/鋼）；
BRIDGE 與 BRIDGE2 語義域不同不合併。模型 mesh 的 layer 欄位亦全用 SPEC §5 合法名
（PAVE/BRIDGE/RETWALL/FEAT/STRM-STRC/MARK/SHAP/PNTS）。

## 四模型與剖切

| 產出 | condition/stage | 構造內容差異 |
|---|---|---|
| `out-existing`（現況） | existing / stage1 | 模板路面 + 右溝 + 既有牆 + 雙側護欄；無懸臂版/植筋 |
| `out-stage1`（一階段） | improved / stage1 | 既有牆保留、植筋自牆面外露（版未澆築）、舊護欄/溝 |
| `out-stage2`（二階段） | improved / stage2 | 懸臂版澆築完成（植筋埋入版內）、溝於版下範圍排除、護欄仍舊位 |
| `out-improved`（改善後） | improved / stage2 + final_state | 版上 AC 蓋面、護欄移至版緣 |
| `out-cut`（剖切） | improved / stage2 + final_state + exploded | 1K+850–880 窗口：版上抬外移、牆下移、護欄再外移、植筋原位露出（供 E 以 manifest camera 固定視角成圖） |

## 貼地策略與自檢（埋地修正，F §13 複驗後加寬）

路面與地形**不共用取樣就必埋**（F 實測 DEM MaxZ 120.575 > 路面 MaxZ 120.185；
§13 三角抽測 frac(<−0.6 m)=11.9%、最深 −2.75 m、標線 3.7%<−0.6 m）。
本版策略（擇一並寫明）：**路廊挖除加寬**——挖除半寬 = 路面最大邊 + 4.0 m
（10.854 m 寬 job 為 9.427 m，涵蓋路面外緣＋標線＋路肩銜接三角）；
terrain 頂點在挖除帶內一律壓到 `roadZ−0.06`（與路面同一個 `surfZ`），
且**任一角點落入挖除帶的三角面整面跳過**，全部在模型內完成、無渲染端位移。
manifest 雙自檢落盤：
- `inputs.road_dem_clearance`（vs DEM 函數）：設計縱斷面 job `min(roadZ−demZ)=−3.282 m`
  （574/1490 屬設計挖方/側坡）；純披覆 job `min=0.000`。
- `inputs.road_dem_clearance_edge`（vs terrain mesh，F §13 口徑）：路頂與標線抽樣
  `frac(<−0.6 m)=0.0%`（out-real：路頂 1188 樣本全數落在挖除孔洞、標線 1490 全數），
  目標 <0.5% 達標；`samples` 為孔洞外仍有地形三角面的樣本數（本版為 0）。
橋墩基礎高程取墩位 15×15 m 範圍 DEM 最低點（谷地資料存在，中心 IDW 會抹平）。

## 模型生成（摘要）

- 道路：設計高程（給定時）+橫坡公式或 DEM 雙線披覆，擠出 `thickness` 閉合 slab。
- 橋梁：段端高程直線坡度橋面；DWG 墩位實體（墩身 box 沿 DWG 段軸）或參數柱列；兩端懸臂式橋台。
- 隧道：洞口間直線坡度路面 + 半圓拱管 + 洞口 collar（26106 無隧道段，layered 示範用）。
- 設施：牆/版/護欄以封閉斷面沿站掃掠；溝為開放剖面帶；植筋為真直徑（D16）橫向 box 列。
- 地形：路廊挖除後的 context mesh（`terrain_grid`），非測量級 TIN。

輸出：GLB（手寫 binary glTF 2.0，局部座標 + node translation 原點；extras 含 condition/stage）
+ OBJ/MTL（世界座標，軸 X=E/Y=Up/Z=−N）+ 橫斷面 SVG + manifest（`engcontract/v1`：
schema/contract_version semver/units/crs/vertical(TWVD2001)/frame/layers/models/terrain/
bbox_twd97/condition/construction_stage/structures/camera，另含 sculta 統計與 sha256）。

## 測試資料（真實，含出處）

| 檔案 | 真實出處 |
|---|---|
| `testdata/26106-road-plan.dxf` | AI-CivilCAD `docs/evidence/road-scad-design-26106/road-plan.dxf`（CL 主線 913 點，1807.6 m） |
| `testdata/26106-layered.dxf` | 上檔真實幾何經 `tools/split_layers.py` 分層（僅圖層劃分是示範設計，座標全真實） |
| `testdata/dem-26106-spot.csv` | AI-CivilCAD `26106_integrated/survey/spot_elevations.csv`（1927 點，表頭改名） |
| `testdata/design-elevations-26106.csv`、`crossfall-26106.csv` | AI-CivilCAD `26106_xsection_overlay/csv/`（原檔複製） |
| `testdata/dwg-piers-1151116.csv` | 1151116 DWG `橋墩位置` 9 段 LibreDWG 抽出（含 handle） |
| `testdata/dem-taipei-grid.csv` | AI-GeoEarth `outputs/elevation/terrain-taipei-20m.csv`（20 m 格網，表頭改名） |
| `testdata/job-taipei-grid.json` | 內嵌 53 點抄自 GeoEarth `road-profile-taipei.csv`（4K+780–5K+820） |

## 預覽

```sh
python3 tools/preview.py out-improved/26106-improved.obj out-improved/preview.png
python3 tools/preview.py out-cut/26106-cut.obj out-cut/preview.png
```

matplotlib 軟體渲染 OBJ（固定 elev/azim、局部座標、z×3 誇大已標示），trimesh 驗證 GLB
（watertight 封閉 mesh 皆正體積 winding 一致）。PNG 為視覺輔助。

## Rust Sculta consumer 複跑（native binary，不入庫）

Go 產出的 GLB 可由 Rust Sculta（下游 kernel）以原生 `bisect` 做真剖切，spike 報告見
`docs/RUST-CONSUMER-SPIKE.md`、樣本腳本在 `docs/rust-consumer/`。WASM 版 `load()` 被 sandbox
禁用外部檔案，**必須用 native binary**。取得方式（官方 release，linux-aarch64-musl）：

```sh
# 版本 v0.4.7，tarball sha256 = 214a9b47ebfdcca1d7e2f16b012c8f73300663c81f85b783384d12f1ae4e532d
gh release download v0.4.7 -R wrong-nebula/sculta \
  -p "sculta-linux-aarch64-musl.tar.gz" -p "sculta-linux-aarch64-musl.sha256"
sha256sum -c sculta-linux-aarch64-musl.sha256   # 核對 tarball 行
mkdir -p rust-sculta && tar xzf sculta-linux-aarch64-musl.tar.gz -C rust-sculta
# rust-sculta/sculta 為 native binary（已 gitignore，勿入庫）；x86_64 機器改選 linux-x86_64-musl 版
```

複跑 1K+850 剖切（腳本以相對路徑 `parts/*.glb` 載入，須在工作目錄執行）：

```sh
cp out-improved/26106-improved.glb docs/rust-consumer/*.sculta /tmp/rust-repro/ 2>/dev/null || true
cd /tmp/rust-repro
python3 - <<'PY'
import trimesh, os
sc = trimesh.load("26106-improved.glb")
os.makedirs("parts", exist_ok=True)
for i, p in enumerate(sc.dump(concatenate=False)):
    name = (p.metadata or {}).get("name") or f"part{i}"
    p.export(f"parts/{name}.glb")
PY
/path/to/AI-Sculta-Eng/rust-sculta/sculta eval --scene --out cut-final.glb \
  --render cut-final.png --size 1200 --view iso cut-final.sculta   # 全場景上游剖切
/path/to/AI-Sculta-Eng/rust-sculta/sculta eval --scene --out seg1850.glb \
  --render seg1850.png --size 1200 --view iso seg1850.sculta       # 1850–1880 段體特寫
```

注意：整檔一次 `load()` 在 strict 下會因多殼合併被拒，須逐部件載入（上列拆分步驟）；
開殼件（terrain/標線/溝/蓋面）strict bisect 不受理，特寫/剖切圖以 watertight 件為準、
開殼件排除並於報告揭露。

## 已知限制

見 manifest `known_limitations`：bulge 直線化、Big5 純中文層需 hex/前綴形式、拼接容差與最長主鏈、
設計剖面 20 m 樁距線性插值（豎曲線拋物線以逐樁值表示）、橋面直線坡度、懸臂版/植筋尺寸為
DESIGN_NEW 宣告值（A 全域搜尋證實 DWG/xlsm 無設計尺寸，待 A 追查真值後統一替換）、護欄高 ASSUMED 待核、
隧道半圓拱無襯砌細節、terrain 為重採樣 context
（路廊已挖除）、GLB 局部 float32 / OBJ 世界座標軸向差異。
