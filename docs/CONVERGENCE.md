# 收斂建議：Go 工程管線（AI-Sculta-Eng）× Rust Sculta civil 管線

> 對象：Rust `liuxb99/AI-Sculta` 的 `tools/civil/civil_gen.py`（commit `f511ddd`，
> "contract-driven road+terrain sheet generator (26106 R5 verified)"）vs 本 repo Go `sculta`（`86ed03c`）。
> 依 Lead 裁示定位：**Go = 工程幾何+地形→GLB 產線前端；Rust = 3D 引擎（boolean 剖切/渲染）**。
> 本文件只提建議，不改任一生成器碼（待 D/E/F 對 Go 升級版驗收裁示後排程）。

## 1. 對照表

| 面向 | Rust `civil_gen.py`（Python 驅動 + Rust WASM 引擎） | Go `sculta`（本 repo） |
|---|---|---|
| 輸入契約 | TRI contract JSON（`26106-tri-contract.json`，**不在 Rust repo 內**，外部檔案）+ GeoEarth `terrain-grid.json`（SRTM 粗格網） | job JSON v1 + DXF 中心線 + DEM CSV + 設計縱斷面/橫坡 CSV + DWG 橋墩 CSV，全部在 repo 內可重現 |
| 幾何來源 | contract stations（local_x/y、azimuth、左右 offset 與三點高程）已是別人算好的斷面結果 | 直接吃原始 DXF/DEM/DWG 抽出物，斷面參數在 job 內宣告並於 manifest 揭露來源 |
| 元素覆蓋 | 路面帶（5 欄 sheet loft）+ 地形 sheet；**無橋/隧/牆/溝/護欄/植筋/橋台** | 全斷面掃掠：鋪面 slab、橋面、DWG 橋墩、懸臂式橋台、隧道拱、擋土牆、懸臂版、植筋、排水溝、護欄、AC 蓋面、車道線、地形（路廊挖除） |
| 高程模型 | 三點高程線性內插（centre↔左右邊），地形 SRTM 3×3 平滑後 sheet | 設計縱斷面逐樁（豎曲線）+ 橫坡/超高公式，或 DEM 雙線披覆；地形與路面**同一 `surfZ`** 且路廊挖除（埋地根因已修，F 實測 DEM MaxZ 120.575 > 路面 120.185 的問題在模型內解決） |
| 輸出 | `.sculta` pipe script、GLB、iso/top/front PNG（Rust studio renderer）、`expected-bbox.json` | GLB（手寫 binary glTF）+ OBJ/MTL + 橫斷面 SVG + `engcontract/v1` manifest（含 condition/stage/structures/camera） |
| 精度 | 引擎 f64 watertight manifold kernel；但 script 文字欄位只寫 mm（`.3f`）/地形 .1~.2，輸入已截斷 | 計算 f64；GLB 原點局部 f32（F §12 實測 Δ2.3 mm PASS）、OBJ 世界座標 mm 文字；封閉 mesh 經 trimesh 驗 watertight+winding 一致 |
| 語意/驗證 | 無圖層語意、無 condition/stage；驗收靠 expected bbox 比對 | DWG 真圖層對照（Big5 hex 逐層驗證）、D 驗證器 engcontract 全 PASS（manifest+GLB）、宣告尺寸逐項揭露 DESIGN_NEW/ASSUMED |
| 定位 | 通用 3D 引擎（boolean CSG、section 查詢、STEP、studio render、MCP）之上的薄驅動層，civil 只是範例應用 | 單一用途工程生產線：契約→真尺寸模型→交付物，無通用建模語言 |

## 2. 關鍵差異（影響裁示者）

1. **ribbon vs 真構造**：Rust 路目前是 F §12 判 PARTIAL 的「簡單帶狀模型」同類（sheet loft 路面帶＋地形），
   且地形用平滑後 SRTM 與路面不同源——正是埋地根因型態。Go 路已是四態真尺寸模型＋剖切。
2. **真值雙軌風險**：TRI contract 不在 Rust repo（`--contract ../contract/26106-tri-contract.json` 外部相對路徑，
   且預設 `--sculta-bin /root/workspace/AI-Sculta/bin/sculta.mjs` 指向本 workspace 的同名目錄），
   26106 真值目前散在 Go repo 的 testdata（DXF/DEM/設計 CSV/DWG 橋墩 CSV）才可重現。
3. **互補能力互不重疊**：Rust 強在 exact boolean（`section()`/cut）與同相機 studio render、STEP；
   Go 弱在無 boolean kernel（剖切用 exploded 位移近似）與無自有 renderer（matplotlib 預覽）。
   兩邊強項剛好是對方的缺口——這是分工而非二選一的理由。
4. **manifest 方向**：Go 已產出 D 驗證 PASS 的 engcontract/v1（structures/camera/condition 齊備）。
   Rust 路只有 `expected-bbox.json`，遠少於 E/F/D 驗收所需資訊。

## 3. 收斂建議（請 Lead 裁示）

1. **生產權威歸 Go**：AI-Sculta-Eng（Go）保留為唯一 civil 幾何生產線（DXF/DEM→真尺寸 GLB+manifest）。
   理由：已通過 D 驗證器與 F §12 數值互證、元素最齊、輸入全數入 repo 可重現。
2. **Rust 定位下游 kernel/renderer，不再維護第二套 civil generator**：
   `civil_gen.py` 的 ribbon 路徑退役（或降格為地形 sheet 工具）；Rust 側新增 engcontract **consumer**：
   讀 Go 的 GLB + manifest（`camera` 同視角、`cut_window`、`condition/stage`），用原生
   `section`/boolean 做真剖切（驗收2）與 studio render（E 產圖）、必要時 STEP。
   這比「把 Go manifest port 成 Rust 格式」更對方向——**是 Rust 讀 engcontract，不是 Go 遷就 TRI**。
3. **精度銜接**：短期以 Go GLB（原點局部 f32，實測 Δ2.3 mm）供 Rust 做剖切/渲染足夠；
   若未來需設計意圖級 CSG（extruded 斷面直接 boolean），選項是 Go 增 emit `.sculta` pipe
   （本輪不改碼，列後續選項評估：phi 欄位映射成本 vs 精度收益）。
4. **真值單軌**：TRI contract 退場或映射進 engcontract——Go 已支援內嵌點列＋設計剖面 CSV，
   TRI stations 可轉成 Go job 的 `centerline_points + design_profile_csv`，不需第二套格式。
   宣告尺寸（懸臂/牆/植筋/護欄高）A 第二輪真值回來後，**只改 Go job 一處**，Rust consumer 自動跟上。
5. **命名**：維持 `AI-Sculta-Eng`（Go 生產線）/ `AI-Sculta`（Rust 引擎）分工；Go 產出供 Rust 消費的
   介面契約就是 engcontract/v1 manifest + GLB（版本以 manifest `contract_version` 為準）。

## 4. 待裁示/風險

- W4 圖層命名由 D 修 SPEC（進行中）：Go manifest layers[] canonical 名稱須隨 SPEC 修訂同步，屬小幅欄位對齊。
- Rust boolean 直接吃 f32 GLB 頂點做剖切時，跨界精度以 mm 級為界；若 F 驗收要求 <1 mm，需走第 3 點 pipe 路徑。
- 雙 repo 雙 binary 的發行維護成本高於單一管線——收斂後 Rust civil 驅動層應儘早退役，避免雙軌真值再漂移。
