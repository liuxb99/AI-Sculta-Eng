# Rust Sculta Consumer Spike（round-v112/C-rust-consumer）

問題：Rust Sculta 能否讀 AI-Sculta-Eng 的 26106 GLB，用原生 `section`/`bisect` 做
1K+850 真剖切，取代位移 exploded 近似？結論：**可以（native binary 路徑），WASM 路徑不行**。

## 1. 冒煙（WASM）

- `npx -y sculta-3d eval`（node v24，套件 ~0.8 MB）：box−cyl 46 ms eval 成功，
  GLB/PNG/SVG 齊（樣本 `docs/rust-consumer/smoke.sculta`）。
- **但 WASM `load("*.glb")` 被 sandbox 禁用**（錯誤原文：
  `load(): filesystem import disabled in sandboxed mode; upload '26106-improved.glb' in request assets`）。
  官方 `docs/agent-setup.md` 亦載明 filesystem `load()` 需 native build。
  → consumer 路徑用 **native binary**，非 npx。

## 2. Native binary

- `wrong-nebula/sculta v0.4.7` 的 `sculta-linux-aarch64-musl.tar.gz`（3,349,907 B，
  sha256 `214a9b47…532d` 與 release 公告一致；本機 aarch64 實跑）。
- `liuxb99/AI-Sculta v0.4.7-rc1` release 無 binary assets，故用上游同版。

## 3. 載入 26106-improved.glb

- 整檔 `load()` + 默認 strict：**拒絕**（`non-manifold result … NM=293 B=4141`，自動 rollback）。
  原因：整檔合併為單一 part（2475 個重疊殼：路面/地形/護欄/標線互相穿插），非流形屬預期。
- `--no-strict` 可載入並 round-trip，但 part 為 invalid solid（WT/CW BAD），不適合作剖切輸入。
- **逐部件載入是正解**：以 trimesh 依 node 拆成單 mesh GLB（transform 烘焙），
  其中 watertight+winding 一致者 9 件（road/bridge_deck/piers/abutments/abutments_1/
  cantilever_slab/retaining_wall/guardrail/rebar_dowel）可在 Rust strict 下逐件操作；
  開殼件（terrain/lane_markings/drainage_ditch/ac_overlay）strict bisect 被拒：
  `The imported surface is open. Use | solidify(t)…`（terrain 已因路廊挖除而有洞，屬設計內）。

## 4. 1K+850 原生 `bisect` 真剖切（核心結果）

平面：法向取中心線在 abs 1850 的方向 (0.989886, −0.141868, 0)（E,N,Up 內部座標），
offset = n·P = −79523.514（P=(294808.822, 2617577.734)）。

| 測試 | 結果 | 耗時（eval 內） |
|---|---|---|
| road 單件 bisect（保留上游，含 cap） | OK，WT=ok，vol 3364.05，bbox 止於 E294809.4 | 38 ms |
| 7 件 watertight（排除橋台）合剖 | OK 7 parts 全 WT=ok，cap 齊 | 237 ms |
| 含橋台 9 件 | 首版 FAIL：`abutments self-intersecting…(294226,2617740)` | — |
| 修 Go 端蓋（耳切三角化，`c662453`）後 9 件 | OK 8 parts（`abutments_1` 整組在切除側 → `empty result` 錯誤，語義正確需排除，如實記錄） | 633 ms |
| 1850–1880 段體雙平面特寫（5 件） | OK，cap 雙側（`bisect_cap`），見 `seg1850.png` | 803 ms |

樣本：`docs/rust-consumer/cut-final.glb`（上游半場景 8 parts）、`seg1850.glb`（30 m 段體）、
對應 `.sculta` 腳本與 Rust studio render PNG。

## 5. 數值核對

- 剖切面量測（trimesh 讀 cut-final.glb，平面帶寬 0.05 m）：retaining_wall 前牆面
  **z 跨度 = 3.490 m**（109.495→112.985），與宣告牆高 3.49 **精確吻合**；
  前牆面 offset 6.308、背趾 8.836（宣告 6.207 / 8.767，差 ≤0.10 m，
  源於本次取樣用原始 CL 2 m 段方向近似 Go 站位框架，高度維度不受影響為精確值）。
- 橋台修復後：Go 端 trimesh `abutments wt=True wind=True vol=467.6`（兩座合計，
  23.38 m²×10 m×2），Rust 端 bisect WT=ok——首版 fan 端蓋缺陷已由本 spike 發現並修掉。

## 6. 精度 / 速度 / 手機可行性

- 精度：Rust kernel f64 watertight manifold；輸入是 Go 的 GLB（原點局部 f32，
  全廊 Δ2.3 mm 實測），剖切不引入新誤差，cap 平面由 kernel 精确求交。
  Rust 匯出 GLB 再讀回時 trimesh 顯示 wt=False——係匯出頂點未焊接＋世界座標 f32 量化，
  kernel 內部 WT=ok 為準（下游若需再 boolean，建議在 Rust 內一鏈完成，勿反覆 GLB 往返）。
- 速度（本機手機 aarch64）：載入+round-trip 0.39 s、路件 bisect 0.05 s、
  8 件場景剖切 eval 0.63 s（+render 1200px 全程 ~1.0 s）、段體特寫 0.62 s。
- 手機可行：native binary 3.1 MB 已實跑；WASM 1 MB 可生成但**不可 load 外部檔**，
  手機上 consumer 必須用 native（或 MCP/server asset 上傳模式，複雜度高不建議）。

## 7. 與 E Blender 路徑分工建議

- Rust Sculta（native）：工程剖切（真 cap）、同相機技術渲染（zero-GPU studio，產線驗證圖）、
  `section()` 數值查詢、STEP 匯出——E/F 驗收圖與量測走這條，快且確定性高。
- Blender（E）：展示級材質/光影/情境渲染（溝通圖）；不做幾何真值來源。
- Go exploded 位移模型保留為「分離示意」輔助，不再冒充剖切；正式剖切產線 = Go 產 GLB →
  Rust 逐件 bisect（watertight 件）→ GLB/PNG 交付，開殼件（地形/標線/溝/蓋面）在剖切圖中
  以 solidify 或排除＋註記處理（本次特寫已示範排除並於報告揭露）。

## 8. 限制與後續

- 整檔一次 load 在 strict 下必拒（多殼合併）——consumer 必須逐件載入；Go 側可選增產
  per-part GLB 供 Rust 直讀（後續輪評估，本輪不改碼）。
- `bisect` 對整件落在切除側的 part 報 `empty result` 錯誤（非靜默消失）——consumer 腳本
  需逐件 try 或預先用 manifest bbox 判斷相交。
- 開殼件 solidify 後再剖切未驗（地形 solidify 會改視覺厚度，建議剖切圖排除地形、
  以 Go 的 SVG 斷面補地形線）。
