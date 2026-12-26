#!/usr/bin/env python3
"""
Compile pre-indexed offline server seed data for BOTH Windows (Go) and Android (Java)
from JP 5.1.0 Master CSVs + rescued TW/EN live server master_load_master_data & announcements.

Outputs in generated/seed/:
  - full_max_user_data.json     : Default v6 Full Maxed Mode account (439 playable chars,
                                  all stories/climax/engages/quests/items/BGs/BGMs unlocked,
                                  all missions & notices read -> zero red dots)
  - fresh_start_user_data.json  : Clean Lv.1 starter account for Fresh Start Mode
  - game_catalog.json           : Compact lookup tables for dynamic gameplay endpoints
                                  (gacha rolling, battle drops, character enhance, shop, etc.)
  - master_load_ja.json         : /v1/master/load_master_data (all official gachas extended to 9999 +
  - master_load_zh_tw.json        official JP 4.5-4.23 NPick gachas imported verbatim in Japanese)
  - master_load_en.json
  - announcements_ja.json       : /v1/announcement/get_all/{plat} with local URL placeholders
  - announcements_zh_tw.json
  - announcements_en.json
"""
import bisect
import csv
import html
import io
import json
import math
import os
import re
import time
import zipfile

from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = os.path.join(_archive_env if _archive_env else str(REPO.parent / "archive"), "server_data")
JP_MASTER_ZIP = os.path.join(ARCHIVE, "jp/master_jp_bc7b8e3c-061c-4342-9c53-29eface791f0.zip")
TW_MASTER_LOAD = os.path.join(ARCHIVE, "live_api_captures/master_load_master_data.json")
EN_MASTER_LOAD = os.path.join(ARCHIVE, "live_api_captures/en/master_load_master_data.json")
TW_ANN = os.path.join(ARCHIVE, "live_api_captures/announcement_get_all_dgs.json")
EN_ANN = os.path.join(ARCHIVE, "live_api_captures/en/announcement_get_all_dgs.json")
JP_ANN = str(REPO / "assets_rescued" / "jp_notifications" / "announcement_get_all_dgs.json")
JP_FILEINFO_DGS = os.path.join(ARCHIVE, "jp/fileInfo_dgs.json")
EN_MASTER_ZIP = os.path.join(ARCHIVE, "en/master_en_7228da0b-c556-4026-b1bc-a1b390d289e9.zip")
OUT_DIR = str(REPO / "generated" / "seed")
PW = b"ajR%Lv3x-_6W$c@E"

NOW_UNIX = 1797454104
FOREVER_UNIX = 253402214399  # 9999-12-30 23:59:59 UTC
FOREVER_STR = "9999-12-30 23:59:59"


def read_csv_dicts(zf, path):
    if path not in zf.namelist():
        return []
    rows = list(csv.reader(io.StringIO(zf.read(path, pwd=PW).decode("utf-8-sig", errors="replace"))))
    if len(rows) < 3:
        return []
    hdr = rows[1]
    out = []
    for r in rows[2:]:
        if not r or not any(c.strip() for c in r):
            continue
        d = {hdr[i]: (r[i] if i < len(r) else "") for i in range(len(hdr)) if hdr[i]}
        out.append(d)
    return out


def safe_int(v, default=0):
    try:
        return int(float(str(v).strip()))
    except Exception:
        return default


def safe_float(v, default=0.0):
    try:
        return float(str(v).strip())
    except Exception:
        return default


def half_up(x: float) -> int:
    return int(math.floor(x + 0.5))


STAT_KEYS = ("Hp", "PhysicalAttack", "PhysicalDefence", "MagicalAttack", "MagicalDefence", "Technique")
STAT_INIT_COLS = ("HP", "ATK", "DEF", "MATK", "MDEF", "DEX")
STAT_UP_COLS = ("UpHP", "UpATK", "UpDEF", "UpMATK", "UpMDEF", "UpDEX")
STAT_PER_COLS = ("UpHPPer", "UpATKPer", "UpDEFPer", "UpMATKPer", "UpMDEFPer", "UpDEXPer")
# Official SoldierType enum (verified against ClassUpLevelParameter.csv & 240 official server characters):
# 1=Soldier, 2=Lancer, 3=Rider, 4=Saint, 5=Sorcerer, 6=Shooter, 7=Aerial, 8=Assassin
SOLDIER_TO_MB_PAGE = {1: 1, 2: 1, 3: 2, 7: 2, 4: 3, 5: 3, 6: 4, 8: 4}


def build_status_block(hp, patk, pdef, matk, mdef, dex, pmatk=0):
    return {
        "Hp": hp,
        "PhysicalAttack": patk,
        "PhysicalDefence": pdef,
        "MagicalAttack": matk,
        "MagicalDefence": mdef,
        "Technique": dex,
        "PhysicalAndMagicalAttack": pmatk,
    }


def vec_to_status_block(v, pmatk=0):
    return {
        "Hp": int(v[0]),
        "PhysicalAttack": int(v[1]),
        "PhysicalDefence": int(v[2]),
        "MagicalAttack": int(v[3]),
        "MagicalDefence": int(v[4]),
        "Technique": int(v[5]),
        "PhysicalAndMagicalAttack": int(pmatk),
    }


def build_status_tables(zf, char_by_id, main_init, supp_init, all_main_ids, all_supp_ids):
    """Build exact official JP 5.1.0 progression & status tables from Master CSVs (0 error on 240 official chars)."""
    lv_main_csv = {r["CharacterID"]: r for r in read_csv_dicts(zf, "Character/MainCharacterLevelStatus.csv") if r.get("Code") == "ユーザ用1"}
    lv_supp_csv = {r["CharacterID"]: r for r in read_csv_dicts(zf, "Character/SupportCharacterLevelStatus.csv") if r.get("Code") == "ユーザ用サポート1"}
    bl_main_csv = {r["CharacterID"]: r for r in read_csv_dicts(zf, "Character/MainCharacterBreakLimitStatus.csv") if r.get("Code") == "ユーザ用1"}
    bl_supp_csv = {r["CharacterID"]: r for r in read_csv_dicts(zf, "Character/SupportCharacterBreakLimitStatus.csv") if r.get("Code") == "ユーザ用サポート1"}
    cls_up_csv = read_csv_dicts(zf, "ClassUp/ClassUpLevelParameter.csv")
    fav_set_csv = {r["ReleaseTag"]: r for r in read_csv_dicts(zf, "FavoriteStatus/FavoriteStatusSetting.csv") if r.get("ReleaseTag")}
    fav_cond_csv = read_csv_dicts(zf, "ReleaseTagCondition/FavoriteCondition.csv")
    tb_nodes_csv = read_csv_dicts(zf, "TrainingBoard/TrainingNode.csv")
    tb_nodetype_csv = read_csv_dicts(zf, "TrainingBoard/NodeType.csv")
    tb_main_csv = read_csv_dicts(zf, "TrainingBoard/MainParameterUp.csv")
    tb_supp_csv = read_csv_dicts(zf, "TrainingBoard/SupportParameterUp.csv")
    mb_nodes_csv = read_csv_dicts(zf, "MemoryBook/MemoryBookNode.csv")
    mb_up_csv = read_csv_dicts(zf, "MemoryBook/MemoryBookNodeUpStatus.csv")
    mr_bonus_csv = read_csv_dicts(zf, "MasterRank/MasterRankBonus.csv")
    lm_nodes_csv = read_csv_dicts(zf, "LegendMastery/LegendMastery.csv")
    lm_eff_csv = {r["LegendMasteryEffectID"]: r for r in read_csv_dicts(zf, "LegendMastery/LegendMasteryEffect.csv") if r.get("LegendMasteryEffectID")}
    lm_tenmei_csv = read_csv_dicts(zf, "LegendMastery/TenmeiMasteryGroup.csv")

    # 1. TrainingBoard node metadata & per-char Board 1-3 vs Board 4 sums + per-node deltas
    node_max_lv = {}
    for r in tb_nodetype_csv:
        nt = r.get("NodeType", "").strip()
        dct = r.get("DefaultCharacterType", "").strip()
        if nt and dct:
            node_max_lv[(nt, dct)] = max(1, safe_int(r.get("MaxLv"), 1))
    tb_node_meta = {}
    tree_node_types = {}  # tree_id -> [(node_type, board_type)]
    for r in tb_nodes_csv:
        nid = r.get("NodeId", "").strip()
        tid = r.get("TreeID", "").strip()
        nt = r.get("NodeType", "").strip()
        bt = safe_int(r.get("BoardType"), 1)
        if nid and nt:
            tb_node_meta[nid] = {"board": bt, "node_type": nt, "tree": tid}
            tree_node_types.setdefault(tid, []).append((nt, bt))

    # Map (cid, node_type) -> (val6, pct6)
    tb_param_main = {}
    main_tree_by_cid = {}
    for r in tb_main_csv:
        if r.get("Code") != "ユーザ用1":
            continue
        cid = r.get("CharacterID", "").strip()
        nt = r.get("NodeType", "").strip()
        tid = r.get("TreeId", "").strip()
        if cid and nt:
            if cid not in main_tree_by_cid and tid:
                main_tree_by_cid[cid] = tid
            val6 = [safe_int(r.get(c), 0) for c in STAT_UP_COLS]
            pct6 = [safe_int(r.get(c), 0) for c in STAT_PER_COLS]
            if any(val6) or any(pct6):
                tb_param_main[(cid, nt)] = (val6, pct6)

    tb_param_supp = {}
    supp_tree_by_cid = {}
    for r in tb_supp_csv:
        if r.get("Code") != "ユーザ用サポート1":
            continue
        cid = r.get("CharacterID", "").strip()
        nt = r.get("NodeType", "").strip()
        tid = r.get("TreeId", "").strip()
        if cid and nt:
            if cid not in supp_tree_by_cid and tid:
                supp_tree_by_cid[cid] = tid
            val6 = [safe_int(r.get(c), 0) for c in STAT_UP_COLS]
            pct6 = [safe_int(r.get(c), 0) for c in STAT_PER_COLS]
            if any(val6) or any(pct6):
                tb_param_supp[(cid, nt)] = (val6, pct6)

    # 2. ClassUp cumulative table: key "{ct}_{soldier}_{lv}" -> [6]int
    cls_raw = {}
    for r in cls_up_csv:
        ct = safe_int(r.get("CharacterType"), 0)
        st = safe_int(r.get("SoldierType"), 0)
        lv = safe_int(r.get("Level"), 0)
        if ct > 0 and st > 0 and lv > 0:
            cls_raw[(ct, st, lv)] = [safe_int(r.get(c), 0) for c in STAT_UP_COLS]
    class_up_cum = {}
    for ct in (1, 2):
        for st in range(1, 9):
            acc = [0] * 6
            for lv in range(1, 5):
                row = cls_raw.get((ct, st, lv), [0] * 6)
                acc = [acc[i] + row[i] for i in range(6)]
                class_up_cum[f"{ct}_{st}_{lv}"] = list(acc)

    # 3. Favorability step table: key "{ct}_{rarity}" -> [{"lv": int, "add": [6]int}]
    fav_steps = {}
    for r in fav_cond_csv:
        if r.get("ReleaseType") != "8":
            continue
        fkey = r.get("FavoriteCondition", "").strip()
        ct = safe_int(r.get("DefaultUnitType"), 0)
        rar = safe_int(r.get("Rarity"), 0)
        # Canonical source: Favorite_Jeanne for Rarity 6, Favorite_Startup for Rarity 2/3/4
        if (rar == 6 and fkey != "Favorite_Jeanne") or (rar != 6 and fkey != "Favorite_Startup"):
            continue
        fs = fav_set_csv.get(r.get("ReleaseTag", "").strip())
        if not fs:
            continue
        add6 = [safe_int(fs.get(c), 0) for c in STAT_UP_COLS]
        if any(add6):
            fav_steps.setdefault(f"{ct}_{rar}", []).append({"lv": safe_int(r.get("Lv"), 0), "add": add6})
    for k in fav_steps:
        fav_steps[k].sort(key=lambda x: x["lv"])

    # 4. MemoryBook nodes with cumulative percent per NodeLv 0..10
    mb_up_by_node = {}
    for r in mb_up_csv:
        nid = r.get("NodeId", "").strip()
        nlv = safe_int(r.get("NodeLv"), 0)
        if nid and nlv > 0:
            mb_up_by_node.setdefault(nid, {})[nlv] = [safe_int(r.get(c), 0) for c in STAT_PER_COLS]
    mb_nodes = []
    for r in mb_nodes_csv:
        nid = r.get("NodeId", "").strip()
        bid = r.get("BookId", "").strip()
        if not nid or not bid:
            continue
        lv_map = mb_up_by_node.get(nid, {})
        max_lv = max(lv_map.keys()) if lv_map else 10
        cum = [[0] * 6]
        acc = [0] * 6
        for lv_i in range(1, max_lv + 1):
            d = lv_map.get(lv_i, [0] * 6)
            acc = [acc[j] + d[j] for j in range(6)]
            cum.append(list(acc))
        mb_nodes.append({
            "id": nid,
            "ver": r.get("Version", "1.0.0").strip(),
            "book_id": bid,
            "page_type": safe_int(r.get("PageType"), 0),
            "max_lv": max_lv,
            "cum_pct": cum,
        })

    # 5. MasterRank cumulative AllStatsBoost % (index 0..20)
    mr_add = {safe_int(r.get("MasterRank"), 0): safe_int(r.get("AllStatsBoost"), 0) for r in mr_bonus_csv}
    mr_bonus = [0]
    acc_mr = 0
    for mr in range(1, 21):
        acc_mr += mr_add.get(mr, 0)
        mr_bonus.append(acc_mr)

    # 6. LegendMastery groups (1..3) exact percent totals & per-node table
    lm_groups = {}
    lm_nodes = []
    for r in lm_nodes_csv:
        gid = safe_int(r.get("LegendMasteryGroupID"), 0)
        nid = safe_int(r.get("LegendMasteryNodeID"), 0)
        mlv = max(1, safe_int(r.get("NodeLvMAX"), 5))
        eid = r.get("LegendMasteryEffectID", "").strip()
        ver = r.get("Version", "4.3.0").strip()
        eff = lm_eff_csv.get(eid, {})
        ct = safe_int(eff.get("CharacterType"), 0)
        st = safe_int(eff.get("SoldierType"), 0)
        bst = safe_int(eff.get("BasicStatusType"), 0)
        lv_vals = [0] + [safe_int(eff.get(f"LegendMasteryEffectValueLv{i}"), 0) for i in range(1, mlv + 1)]
        if gid > 0 and nid > 0:
            lm_nodes.append({
                "group": gid, "node": nid, "ver": ver, "ct": ct, "st": st, "bst": bst, "lv_vals": lv_vals,
            })
            g_entry = lm_groups.setdefault(str(gid), {"ver": ver, "main_pct": [0] * 6, "supp_pct": [0] * 6})
            # Group totals are verified identical across all SoldierTypes 1..8 (use st==1 to represent any class)
            max_v = lv_vals[mlv]
            if max_v > 0 and st in (1, 98):
                for target_ct, key in ((1, "main_pct"), (2, "supp_pct")):
                    if ct in (target_ct, 5):
                        if bst == 1:
                            g_entry[key][0] += max_v
                        elif bst == 8:
                            g_entry[key][1] += max_v
                            g_entry[key][3] += max_v
                        elif bst == 9:
                            g_entry[key][2] += max_v
                            g_entry[key][4] += max_v

    # 7. TenmeiMasteryGroup PowerUpValue curve (0..120, identical across all 6 Tenmei groups)
    tenmei_power = [0] * 121
    for r in lm_tenmei_csv:
        if safe_int(r.get("TenmeiMasteryGroup"), 0) == 1:
            lv = safe_int(r.get("TenmeiMasteryLevel"), 0)
            if 1 <= lv <= 120:
                tenmei_power[lv] = safe_int(r.get("PowerUpValue"), 0)

    # 8. Per-character exact curves & Board 1-3 vs Board 4 maxed sums
    chars_tbl = {}
    for is_main, id_list, init_map, lv_map, bl_map, tb_pmap, tree_map, def_tree in (
        (True, all_main_ids, main_init, lv_main_csv, bl_main_csv, tb_param_main, main_tree_by_cid, "1"),
        (False, all_supp_ids, supp_init, lv_supp_csv, bl_supp_csv, tb_param_supp, supp_tree_by_cid, "2"),
    ):
        dct = "1" if is_main else "2"
        for cid in id_list:
            cr = char_by_id[cid]
            in_r = init_map[cid]
            lv_r = lv_map.get(cid, {})
            bl_r = bl_map.get(cid, {})
            tid = tree_map.get(cid, def_tree)
            b13_val, b13_pct = [0] * 6, [0] * 6
            b4_val, b4_pct = [0] * 6, [0] * 6
            char_tb_nodes = {}
            for nt, bt in tree_node_types.get(tid, []):
                pr = tb_pmap.get((cid, nt))
                if not pr:
                    continue
                val6, pct6 = pr
                mlv = node_max_lv.get((nt, dct), 1)
                char_tb_nodes[nt] = val6 + pct6
                if bt <= 3:
                    for j in range(6):
                        b13_val[j] += val6[j] * mlv
                        b13_pct[j] += pct6[j] * mlv
                else:
                    for j in range(6):
                        b4_val[j] += val6[j] * mlv
                        b4_pct[j] += pct6[j] * mlv
            chars_tbl[cid] = {
                "is_main": is_main,
                "rarity": safe_int(cr.get("Rarity"), 4),
                "soldier_type": safe_int(cr.get("SoldierType"), 1),
                "force_type": safe_int(cr.get("ForceType"), 1),
                "support_type": safe_int(cr.get("SupportType"), 0),
                "attack_type": safe_int(cr.get("CharacterAttackType"), 1),
                "tenmei_type": safe_int(cr.get("TenmeiType"), 0),
                "tenmei_type2": safe_int(cr.get("TenmeiType2"), 0),
                "init": [safe_float(in_r.get(c), 0.0) for c in STAT_INIT_COLS],
                "lv_up": [safe_float(lv_r.get(c), 0.0) for c in STAT_UP_COLS],
                "bl_up": [safe_float(bl_r.get(c), 0.0) for c in STAT_UP_COLS],
                "tb_b13_val": b13_val,
                "tb_b13_pct": b13_pct,
                "tb_b4_val": b4_val,
                "tb_b4_pct": b4_pct,
                "tb_nodes": char_tb_nodes,
            }

    return {
        "chars": chars_tbl,
        "tb_node_meta": tb_node_meta,
        "class_up": class_up_cum,
        "fav_steps": fav_steps,
        "mb_nodes": mb_nodes,
        "mr_bonus": mr_bonus,
        "lm_groups": lm_groups,
        "lm_nodes": lm_nodes,
        "tenmei_power": tenmei_power,
    }


def _mb_matches(book_id, page_type, is_main, soldier_type, force_type, support_type):
    if book_id.startswith("Memory_Book_Class_Attribute"):
        return False
    if book_id.startswith("Memory_Book_Class_"):
        return SOLDIER_TO_MB_PAGE.get(soldier_type, 0) == page_type
    if book_id.startswith("Memory_Book_Symbol_"):
        return force_type == page_type
    if book_id.startswith("Memory_Book_Supporttype_"):
        return (not is_main) and support_type == page_type
    return False


def compute_exact_status(
    tables, cid, is_main, lv, bl, fav, cls_lv, mr,
    tb_max_board=4, mb_ver_limit="9.9.9", lm_max_group=3, tenmei_lv=120, is_engaged=False,
):
    """Compute exact official server StatusList and CombatPower (0 error verified on 240 official chars)."""
    ci = tables["chars"][cid]
    ct = 1 if is_main else 2
    lv_s = [half_up(ci["init"][i] + (lv - 1) * ci["lv_up"][i]) for i in range(6)]
    bl_s = [half_up(bl * ci["bl_up"][i]) for i in range(6)]

    # ClassUpStatus
    cls_s = list(tables["class_up"].get(f"{ct}_{ci['soldier_type']}_{cls_lv}", [0] * 6)) if cls_lv > 0 else [0] * 6

    # FavorabilityStatus
    fav_s = [0] * 6
    for step in tables["fav_steps"].get(f"{ct}_{ci['rarity']}", []):
        if step["lv"] <= fav:
            for i in range(6):
                fav_s[i] += step["add"][i]

    # TrainingBoardStatusValue / TrainingBoardStatusPercent
    if tb_max_board <= 0:
        tb_v, tb_p = [0] * 6, [0] * 6
    elif tb_max_board <= 3:
        tb_v, tb_p = list(ci["tb_b13_val"]), list(ci["tb_b13_pct"])
    else:
        tb_v = [ci["tb_b13_val"][i] + ci["tb_b4_val"][i] for i in range(6)]
        tb_p = [ci["tb_b13_pct"][i] + ci["tb_b4_pct"][i] for i in range(6)]

    # MemoryBookStatusPercent
    mb_p = [0] * 6
    if mb_ver_limit:
        lim_tup = parse_semver_tuple(mb_ver_limit)
        for mn in tables["mb_nodes"]:
            if parse_semver_tuple(mn["ver"]) > lim_tup:
                continue
            if _mb_matches(mn["book_id"], mn["page_type"], is_main, ci["soldier_type"], ci["force_type"], ci["support_type"]):
                top = mn["cum_pct"][mn["max_lv"]]
                for i in range(6):
                    mb_p[i] += top[i]

    # MasterRankStatusPercent
    mr_clamped = max(0, min(20, mr))
    mr_val = tables["mr_bonus"][mr_clamped]
    mr_p = [mr_val] * 6

    # LegendMasteryPercent
    lm_p = [0] * 6
    lm_key = "main_pct" if is_main else "supp_pct"
    for g in range(1, min(3, lm_max_group) + 1):
        ge = tables["lm_groups"].get(str(g))
        if ge:
            for i in range(6):
                lm_p[i] += ge[lm_key][i]

    # TenmeiMasteryEnhancementUpStatus (Main characters only; flat ATK & MATK bonus after percent)
    tm_val = 0
    if is_main and tenmei_lv > 0:
        tlv = max(0, min(120, tenmei_lv))
        if ci["tenmei_type"] > 0:
            tm_val += tables["tenmei_power"][tlv]
        if ci["tenmei_type2"] > 0 and ci["tenmei_type2"] != ci["tenmei_type"]:
            tm_val += tables["tenmei_power"][tlv]
    tm_s = [0, tm_val, 0, tm_val, 0, 0]

    base_tot = [lv_s[i] + bl_s[i] + tb_v[i] + fav_s[i] + cls_s[i] for i in range(6)]
    tot = [
        half_up(base_tot[i] * (100 + mb_p[i] + tb_p[i] + mr_p[i] + lm_p[i]) / 100.0) + tm_s[i]
        for i in range(6)
    ]

    # Official CombatPowerCalculation.csv weights
    atk_val = tot[3] if ci["attack_type"] == 2 else tot[1]
    base_cp = tot[0] * 0.05 + atk_val * 2.0 + tot[2] * 2.0 + tot[4] * 2.0
    mult = 1.0 + 0.1 * bl + 0.1 * cls_lv + (0.05 if is_engaged else 0.0)
    bp = max(1, half_up(base_cp * mult))

    if is_main:
        sl = {
            "TotalStatus": vec_to_status_block(tot),
            "CharacterLevelStatus": vec_to_status_block(lv_s),
            "CurrentBreakLimitStatus": vec_to_status_block(bl_s),
            "TrainingBoardStatusValue": vec_to_status_block(tb_v),
            "MemoryBookStatusPercent": vec_to_status_block(mb_p),
            "TrainingBoardStatusPercent": vec_to_status_block(tb_p),
            "MasterRankStatusPercent": vec_to_status_block(mr_p, mr_val),
            "LegendMasteryPercent": vec_to_status_block(lm_p),
            "FavorabilityStatus": vec_to_status_block(fav_s),
            "ClassUpStatus": vec_to_status_block(cls_s),
            "TenmeiMasteryEnhancementUpStatus": vec_to_status_block(tm_s, tm_val),
        }
    else:
        sl = {
            "TotalStatus": vec_to_status_block(tot),
            "CharacterLevelStatus": vec_to_status_block(lv_s),
            "CurrentBreakLimitStatus": vec_to_status_block(bl_s),
            "TrainingBoardStatusValue": vec_to_status_block(tb_v),
            "MemoryBookStatusPercent": vec_to_status_block(mb_p),
            "TrainingBoardStatusPercent": vec_to_status_block(tb_p),
            "MasterRankStatusPercent": vec_to_status_block(mr_p, mr_val),
            "LegendMasteryStatusPercent": vec_to_status_block(lm_p),
            "FavorabilityStatus": vec_to_status_block(fav_s),
            "ClassUpStatus": vec_to_status_block(cls_s),
            "total_base_status": vec_to_status_block(base_tot),
        }
    return sl, bp


def initial_star_for_rarity(rarity):
    # Official GroundRule.csv: StarInitialCountOfRarity_{N=1, R=1, SR=2, SSR=3, UR=3}
    if rarity >= 4:
        return 3
    if rarity == 3:
        return 2
    return 1


def parse_cost_items(raw):
    """Parse official multi-line 'Item:Item_Currency_Goldx2000' / 'ITEM:...' strings."""
    out = []
    if not raw:
        return out
    for line in str(raw).splitlines():
        s = line.strip()
        if not s:
            continue
        if ":" in s:
            s = s.split(":", 1)[1].strip()
        if "x" in s:
            iid, cnt_s = s.rsplit("x", 1)
            iid = iid.strip()
            cnt = safe_int(cnt_s, 0)
            if iid and cnt > 0:
                out.append({"item_id": iid, "count": cnt})
        else:
            out.append({"item_id": s, "count": 1})
    return out


def initial_equip_star_for_rarity(rarity, ground_rule_map):
    # Official EquipmentUseCase.GetEquipmentDefaultBreakLimitCount (Assembly-CSharp__88.cpp)
    # reads GroundRule StarInitialCountOfRarity_Equipment_{N,R,SR,SSR,UR} -> 1,1,1,2,2.
    key_map = {
        1: ("StarInitialCountOfRarity_Equipment_N", 1),
        2: ("StarInitialCountOfRarity_Equipment_R", 1),
        3: ("StarInitialCountOfRarity_Equipment_SR", 1),
        4: ("StarInitialCountOfRarity_Equipment_SSR", 2),
        5: ("StarInitialCountOfRarity_Equipment_UR", 2),
    }
    gkey, default_v = key_map.get(int(rarity), ("StarInitialCountOfRarity_Equipment_R", 1))
    return safe_int(ground_rule_map.get(gkey), default_v)


def calc_equip_status_at_level(meta, lv, include_pmatk=True):
    """Exact official JP 5.1.0 Equipment/Amulet status formula from EquipmentUseCase_GetDefaultStatus.

    StatusType mapping (Assembly-CSharp__88.cpp:18179-18290):
      1=Hp, 2=PhysicalAttack, 3=PhysicalDefence, 4=MagicalAttack, 5=MagicalDefence,
      6=Technique, 7=unused, 8=PhysicalAttack+MagicalAttack, 9=PhysicalDefence+MagicalDefence.
    Value = InitStatus + (lv - 1) * UpStatus, summed across Status1 & Status2, rounded half-up.
    """
    vals = [0.0] * 6
    dlv = max(0, int(lv) - 1)
    for st_k, init_k, up_k in (
        ("status_type_1", "init_status_1", "up_status_1"),
        ("status_type_2", "init_status_2", "up_status_2"),
    ):
        st = safe_int(meta.get(st_k), 0)
        v = safe_float(meta.get(init_k), 0.0) + dlv * safe_float(meta.get(up_k), 0.0)
        if v == 0.0:
            continue
        if st == 1:
            vals[0] += v
        elif st == 2:
            vals[1] += v
        elif st == 3:
            vals[2] += v
        elif st == 4:
            vals[3] += v
        elif st == 5:
            vals[4] += v
        elif st == 6:
            vals[5] += v
        elif st == 8:
            vals[1] += v
            vals[3] += v
        elif st == 9:
            vals[2] += v
            vals[4] += v
    block = {
        "Hp": half_up(vals[0]),
        "PhysicalAttack": half_up(vals[1]),
        "PhysicalDefence": half_up(vals[2]),
        "MagicalAttack": half_up(vals[3]),
        "MagicalDefence": half_up(vals[4]),
        "Technique": half_up(vals[5]),
    }
    if include_pmatk:
        block["PhysicalAndMagicalAttack"] = 0
    return block


def make_main_char(uid, cid, tables, engaged_set, maxed=True, rarity=4):
    if maxed:
        lv, exp, bl, fav, fav_exp, cls_lv = 120, 9670724, 6, 20, 90800, 4
        sl, bp = compute_exact_status(
            tables, cid, True, lv, bl, fav, cls_lv, mr=20,
            tb_max_board=4, mb_ver_limit="9.9.9", lm_max_group=3, tenmei_lv=120,
            is_engaged=(cid in engaged_set),
        )
    else:
        lv, exp, bl, fav, fav_exp, cls_lv = 1, 0, initial_star_for_rarity(rarity), 1, 0, 0
        sl, bp = compute_exact_status(
            tables, cid, True, lv, bl, fav, cls_lv, mr=0,
            tb_max_board=0, mb_ver_limit="", lm_max_group=0, tenmei_lv=0,
            is_engaged=False,
        )

    zero = build_status_block(0, 0, 0, 0, 0, 0)
    return {
        "id": uid,
        "player_account_id": 100001,
        "master_character_id": cid,
        "master_status_code": "ユーザ用1",
        "level": lv,
        "exp": exp,
        "DateOfAcquisition": NOW_UNIX,
        "break_limit": bl,
        "favorability_level": fav,
        "favorability_exp": fav_exp,
        "class_level": cls_lv,
        "is_new": False,
        "battle_join_count": 10 if maxed else 0,
        "skill_cost_limit": 6 if cls_lv >= 1 else 5,
        "StatusList": sl,
        "AdditionalStatus": zero,
        "TotalBattlePower": bp,
    }


def make_support_char(uid, cid, tables, maxed=True, rarity=4):
    if maxed:
        lv, exp, bl, fav, fav_exp, cls_lv = 120, 9670724, 6, 20, 90800, 4
        sl, bp = compute_exact_status(
            tables, cid, False, lv, bl, fav, cls_lv, mr=20,
            tb_max_board=4, mb_ver_limit="9.9.9", lm_max_group=3, tenmei_lv=0,
            is_engaged=False,
        )
    else:
        lv, exp, bl, fav, fav_exp, cls_lv = 1, 0, initial_star_for_rarity(rarity), 1, 0, 0
        sl, bp = compute_exact_status(
            tables, cid, False, lv, bl, fav, cls_lv, mr=0,
            tb_max_board=0, mb_ver_limit="", lm_max_group=0, tenmei_lv=0,
            is_engaged=False,
        )

    zero = build_status_block(0, 0, 0, 0, 0, 0)
    return {
        "id": uid,
        "player_account_id": 100001,
        "master_character_id": cid,
        "LinkedCharacterType": 0,
        "LinkedCharacterId": "",
        "master_status_code": "ユーザ用サポート1",
        "level": lv,
        "exp": exp,
        "break_limit": bl,
        "DateOfAcquisition": NOW_UNIX,
        "favorability_level": fav,
        "favorability_exp": fav_exp,
        "class_level": cls_lv,
        "is_new": False,
        "battle_join_count": 10 if maxed else 0,
        "StatusList": sl,
        "additional_status": zero,
        "CharaBattlePower": bp,
        "additional_link_soldier_type_list": [1, 2, 3, 4, 5, 6, 7, 8] if maxed else [],
    }


# Official JP 4.5.0-4.23.0 permanent SSR additions verified verbatim from official JP news
# (post_217/226/237: "新キャラピックアップガチャ", non-limited; all other 43 post-4.3 SSRs are limited/seasonal/collab/Abyss/Origin/Combi/welfare).
JP_45_TO_51_PERMANENT_SSRS = (
    "Ch019200105",  # v4.7.0 静御前 (Main, post_217)
    "Ch019300101",  # v4.7.0 源義経 (Main, post_217)
    "Ch002303106",  # v4.10.0 トリスタン (Main, post_226)
    "Ch002702102",  # v4.10.0 ガラハッド (Main, post_226)
    "Ch019800108",  # v4.13.0 ジャック・ザ・リッパー (Main, post_237)
    "Ch019900202",  # v4.13.0 シャーロック・ホームズ (Support, post_237)
)

# 14 rolling server-side permanent pool slots reused across v1.15..v4.4 (NEVER copy v4.3 capture verbatim onto early pools;
# always apply char.Version < pool_ver era cutoff). All other 80+ captured Second_* tables are frozen snapshots.
ROLLING_SECOND_SSR_TABLES = frozenset({
    "Second_Other_Premium_SSR_MAIN", "Second_Other_Premium_SSR_SUPPORT",
    "Second_Other_Premium_SSR_MAIN2", "Second_Other_Premium_SSR_SUPPORT2",
    "Second_Other_Premium_SSR_MAIN3", "Second_Other_Premium_SSR_SUPPORT3",
    "Second_Other_Premium_SSR_MAIN4", "Second_Other_Premium_SSR_SUPPORT4",
    "Second_Other_Premium_SSR_MAIN5", "Second_Other_Premium_SSR_SUPPORT5",
    "Second_Other_Premium_SSR_MAIN6", "Second_Other_Premium_SSR_SUPPORT6",
    "Second_Select_Pick_Default_SSR_MAIN", "Second_Select_Pick_Default_SSR_SUPPORT",
})

# Official 1.5x Legend Festival banners (6.0% SSR / 20.0% SR / 74.0% R, non-collab limited-inclusive pool)
FES_15X_GROUPS = frozenset({"Sp90002", "Sp90004", "Sp90011", "Sp90013", "Sp90022"})

# Special banners explicitly documented as containing limited SSRs (use 261 non-collab SSR pool gated by < pool_ver)
LIMITED_INCLUSIVE_GROUPS = frozenset({
    "Sp90002", "Sp90004", "Sp90009", "Sp90011", "Sp90013", "Sp90016", "Sp90022",
    "Sp90032", "Sp90033", "Sp90039_Step3", "Sp90040_Step3", "Sp90042",
    "Sp90055_Step3", "Sp90056_Step3", "Sp90062",
})


def _norm_gacha_date(s):
    s = (s or "").strip().replace("/", "-")
    m = re.match(r"^(\d{4})-(\d{1,2})-(\d{1,2})(?:\s+(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?", s)
    if not m:
        return s[:19]
    y, mo, d = int(m.group(1)), int(m.group(2)), int(m.group(3))
    hh = int(m.group(4) or 0)
    mm = int(m.group(5) or 0)
    ss = int(m.group(6) or 0)
    return f"{y:04d}-{mo:02d}-{d:02d} {hh:02d}:{mm:02d}:{ss:02d}"


def derive_gacha_pool_versions(ml_src, tw_mzip, jp_items_csv, char_versions, playable_set):
    """Single source of truth for exact version tuples (major, minor, patch) of all active gacha groups."""
    item_vers = {}
    for r in jp_items_csv:
        iid = (r.get("ItemId") or "").strip()
        v = (r.get("Version") or "").strip()
        if iid and v:
            try:
                item_vers[iid] = parse_semver_tuple(v)
            except ValueError:
                pass
    if tw_mzip and os.path.exists(tw_mzip):
        with zipfile.ZipFile(tw_mzip, "r") as zt:
            for r in read_csv_dicts(zt, "Item/ItemList.csv"):
                iid = (r.get("ItemId") or "").strip()
                v = (r.get("Version") or "").strip()
                if iid and v and iid not in item_vers:
                    try:
                        item_vers[iid] = parse_semver_tuple(v)
                    except ValueError:
                        pass

    raw_gid_to_gg = {
        (gs.get("gacha_id") or "").strip(): (gs.get("gacha_group_id") or "").strip()
        for gs in ml_src.get("gacha_group_setting", [])
        if gs.get("gacha_id") and gs.get("gacha_group_id")
    }
    base_ft_by_gid = {
        (b.get("gacha_id") or "").strip(): (b.get("first_table_id") or "").strip()
        for b in ml_src.get("gacha_base_info", [])
        if b.get("gacha_id") and b.get("first_table_id")
    }
    gg_fts = {}
    for gid, ggid in raw_gid_to_gg.items():
        ft = base_ft_by_gid.get(gid, "")
        if ft:
            gg_fts.setdefault(ggid, set()).add(ft)
    fbt_chars_by_ft = {}
    for row in ml_src.get("first_basic_table", []):
        ft = row.get("first_table_id", "")
        mid = row.get("reward_item_id", "")
        if ft and mid in playable_set:
            fbt_chars_by_ft.setdefault(ft, []).append(mid)

    raw_btn_item = {}
    for btn in ml_src.get("gacha_button_setting", []):
        bid = (btn.get("button_id") or btn.get("button_setting") or "").strip()
        pr = btn.get("price") or {}
        mid = (pr.get("master_id") or "").strip()
        if bid and mid:
            raw_btn_item[bid] = mid
    gg_items = {}
    item_gg_usage = {}
    skip_common_items = {"Item_Stone_Free", "Item_Stone_Paid", "Item_Gold", "Item_FriendPoint"}
    for di in ml_src.get("gacha_detail_info", []):
        gid = (di.get("gacha_id") or "").strip()
        ggid = raw_gid_to_gg.get(gid, "")
        if not ggid:
            continue
        bset = (di.get("button_setting") or "").strip()
        cand_items = []
        if bset in raw_btn_item:
            cand_items.append(raw_btn_item[bset])
        for br in (di.get("bonus_reward") or []):
            mid = (br.get("master_id") or "").strip()
            if mid:
                cand_items.append(mid)
        for mid in cand_items:
            if not mid or mid in skip_common_items:
                continue
            gg_items.setdefault(ggid, set()).add(mid)
            item_gg_usage.setdefault(mid, set()).add(ggid)

    jp45_ggids = set()
    for _bnum, ggid, _nm, _tab, _pus, medal_id, _sdt in JP_45_TO_51_OFFICIAL_GACHAS:
        jp45_ggids.add(ggid)
        if medal_id:
            gg_items.setdefault(ggid, set()).add(medal_id)
            item_gg_usage.setdefault(medal_id, set()).add(ggid)

    recs = []
    seen_gg = set()
    for gg in ml_src.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        if not ggid or ggid in ASSETLESS_GACHA_GROUPS:
            continue
        seen_gg.add(ggid)
        sd_norm = _norm_gacha_date(gg.get("start_date") or "")
        cids = []
        seen_c = set()
        for ft in sorted(gg_fts.get(ggid, ())):
            for cid in fbt_chars_by_ft.get(ft, ()):
                if cid not in seen_c:
                    seen_c.add(cid)
                    cids.append(cid)
        for cid in (gg.get("gacha_top_display_character_id_list") or []):
            if cid in playable_set and cid not in seen_c:
                seen_c.add(cid)
                cids.append(cid)
        for x in (gg.get("individual_introduction_id_list") or []):
            cid = (x.get("master_id") or "").strip()
            if cid in playable_set and cid not in seen_c:
                seen_c.add(cid)
                cids.append(cid)

        ggid_l = ggid.lower()
        is_ticket = "ticket" in ggid_l and "step" not in ggid_l and gg.get("gacha_type") != 3
        ver_tup = None
        is_anchor = False
        if ggid in ("Other_Normal", "Other_Normal1", "Other_Premium1", "Special_Chara1", "Other_Tutorial1"):
            ver_tup = (1, 0, 0)
        else:
            m_ver = re.search(r"_([1-4])_(\d{1,2})_(\d{1,2})(?:_0?[1-9])?$", ggid)
            if m_ver:
                ver_tup = (int(m_ver.group(1)), int(m_ver.group(2)), int(m_ver.group(3)))
                is_anchor = True
            elif ggid.startswith(("NPick", "FNPick", "HNPick")):
                c_vers = [parse_semver_tuple(char_versions[c]) for c in cids if c in char_versions]
                if c_vers:
                    ver_tup = max(c_vers)
                    is_anchor = True
            if ver_tup is None and is_ticket:
                spec_item_vers = [
                    item_vers[iid]
                    for iid in gg_items.get(ggid, ())
                    if iid in item_vers and item_vers[iid] > (1, 0, 0) and len(item_gg_usage.get(iid, ())) <= 3
                ]
                if spec_item_vers:
                    ver_tup = max(spec_item_vers)
        recs.append((ggid, sd_norm, ver_tup, is_anchor, False))

    for _bnum, ggid, _nm, _tab, pickups, _medal, start_dt in JP_45_TO_51_OFFICIAL_GACHAS:
        if ggid in seen_gg:
            continue
        c_vers = [parse_semver_tuple(char_versions[c]) for c in pickups if c in char_versions]
        ver_tup = max(c_vers) if c_vers else (4, 5, 0)
        recs.append((ggid, _norm_gacha_date(start_dt), ver_tup, True, True))

    date_ver_max = {}
    for _ggid, dt, vt, is_anchor, is_jp45 in recs:
        if is_anchor and not is_jp45 and vt and dt >= "2022-09-01" and dt < "2100-01-01":
            prev = date_ver_max.get(dt)
            if prev is None or vt > prev:
                date_ver_max[dt] = vt
    tl_dates, tl_vers = [], []
    run_max = (1, 0, 0)
    for dt in sorted(date_ver_max.keys()):
        vt = date_ver_max[dt]
        if vt > run_max:
            run_max = vt
        tl_dates.append(dt)
        tl_vers.append(run_max)

    out = {}
    for ggid, dt, vt, _is_anchor, _is_jp45 in recs:
        if vt is None:
            if dt and dt < "2100-01-01" and tl_dates:
                pos = bisect.bisect_right(tl_dates, dt) - 1
                vt = tl_vers[pos] if pos >= 0 else (1, 0, 0)
            else:
                vt = (1, 0, 0)
        out[ggid] = vt
    return out


def _char_name_tokens(cid, tw_names, jp_names):
    """Return ordered list of candidate display name tokens (longest first) for matching solo-focus pickup."""
    toks = []
    for raw in (tw_names.get(cid, ""), jp_names.get(cid, "")):
        if not raw:
            continue
        base = re.split(r"[（(]", raw)[0].strip()
        for t in (raw, base):
            if t and len(t) >= 2 and t not in toks:
                toks.append(t)
        for part in re.split(r"[・·\s]+", base):
            part = part.strip()
            if part and len(part) >= 2 and part not in toks:
                toks.append(part)
    toks.sort(key=len, reverse=True)
    return toks


def _find_solo_focus_pickup(pickups, name, desc, disp_chars, tw_names, jp_names, focus_pct_str):
    """Deterministically identify the single focus pickup character for 1.6%/0.8% and 1.5%/0.45% banners."""
    # 1. Exact rate line in official description (e.g. "加百列（泳裝）為<color=#ff4040>1.6%</color>" or "蘇爾（第2部）：<color=#ff4040>1.6%</color>")
    clean_desc = re.sub(r"<[^>]+>", "", desc or "")
    for seg in re.split(r"@@@|\n|，|,", clean_desc):
        if f"{focus_pct_str}%" in seg or f"{focus_pct_str}％" in seg:
            hits = []
            for cid in pickups:
                for tok in _char_name_tokens(cid, tw_names, jp_names):
                    if tok in seg:
                        hits.append((len(tok), cid))
                        break
            if len(hits) == 1:
                return hits[0][1]
            if len(hits) > 1:
                hits.sort(reverse=True)
                if hits[0][0] > hits[1][0]:
                    return hits[0][1]
    # 2. Banner title parenthetical / character name match
    hits_nm = []
    for cid in pickups:
        for tok in _char_name_tokens(cid, tw_names, jp_names):
            if tok in (name or ""):
                hits_nm.append((len(tok), cid))
                break
    if len(hits_nm) == 1:
        return hits_nm[0][1]
    if len(hits_nm) > 1:
        hits_nm.sort(reverse=True)
        if hits_nm[0][0] > hits_nm[1][0]:
            return hits_nm[0][1]
    # 3. Fallback to top display character #0 or pickups[0]
    for cid in (disp_chars or ()):
        if cid in pickups:
            return cid
    return pickups[0]


def compute_gacha_rate_profiles(
    ml_src,
    gacha_pools,
    ratios_bundle,
    group_to_first_tables,
    main_set,
    supp_set,
    tw_names,
    jp_names,
):
    """Compute authoritative official per-banner rate profiles shared identically by providing_ratio_display_parts & gameplay.go."""
    gg_meta = {}
    for gg in ml_src.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        if ggid and ggid not in ASSETLESS_GACHA_GROUPS:
            gg_meta[ggid] = {
                "gacha_type": safe_int(gg.get("gacha_type"), 1),
                "name": (gg.get("name") or "").strip(),
                "desc": (gg.get("description") or "").strip(),
                "disp": gg.get("gacha_top_display_character_id_list") or [],
            }
    for _bnum, ggid, jp_name, _tab, pickups, _medal, _start in JP_45_TO_51_OFFICIAL_GACHAS:
        gg_meta.setdefault(ggid, {
            "gacha_type": 1,
            "name": jp_name,
            "desc": "",
            "disp": list(pickups),
        })

    profiles = {}
    solo2_cnt = 0
    solo3_cnt = 0
    fes_cnt = 0
    ssr_only_cnt = 0
    for ggid, meta in gg_meta.items():
        if meta["gacha_type"] == 3:
            continue
        # Skip banners that already have an exact live-captured providing_ratio_item table
        fts = group_to_first_tables.get(ggid, ())
        has_cap = any(
            (ratios_bundle.get(ft) or ratios_bundle.get(ft[6:] if ft.startswith("First_") else ft) or {}).get("items")
            for ft in fts
        )
        if has_cap:
            continue

        pool = gacha_pools.get(ggid, {})
        ssr_list = list(pool.get("ssr") or [])
        sr_list = list(pool.get("sr") or [])
        r_list = list(pool.get("r") or [])
        ssr_set = set(ssr_list)
        # Only SSR pickups draw from the SSR PU budget (4 early Pick00017..20 also flag SR/R as is_pickup)
        pickups = [c for c in (pool.get("pickups") or []) if c in ssr_set]
        pu_set = set(pickups)
        npu_m = [c for c in ssr_list if c not in pu_set and c in main_set]
        npu_s = [c for c in ssr_list if c not in pu_set and c in supp_set]
        sr_m_cnt = sum(1 for c in sr_list if c in main_set)
        sr_s_cnt = sum(1 for c in sr_list if c in supp_set)
        r_m_cnt = sum(1 for c in r_list if c in main_set)
        r_s_cnt = sum(1 for c in r_list if c in supp_set)

        name = meta["name"]
        desc = meta["desc"]
        is_ssr_only = bool(ssr_list) and not sr_list and not r_list
        is_fes = (ggid in FES_15X_GROUPS) or ("1.5倍" in desc)

        pu_weights = {}
        if is_ssr_only:
            ssr_only_cnt += 1
            ssr_total = 100.0
            sr_m = sr_s = r_m = r_s = 0.0
            if pickups and not npu_m and not npu_s:
                each = round(100.0 / len(pickups), 5)
                for idx_p, cid in enumerate(pickups):
                    pu_weights[cid] = round(100.0 - each * (len(pickups) - 1), 5) if idx_p == len(pickups) - 1 else each
                non_pu_m = non_pu_s = 0.0
            elif pickups:
                pu_tot = 60.0
                each = round(pu_tot / len(pickups), 5)
                for idx_p, cid in enumerate(pickups):
                    pu_weights[cid] = round(pu_tot - each * (len(pickups) - 1), 5) if idx_p == len(pickups) - 1 else each
                rem = round(100.0 - sum(pu_weights.values()), 5)
                if npu_m and npu_s:
                    non_pu_m = round(rem / 2.0, 5)
                    non_pu_s = round(rem - non_pu_m, 5)
                elif npu_m:
                    non_pu_m, non_pu_s = rem, 0.0
                else:
                    non_pu_m, non_pu_s = 0.0, rem
            else:
                if npu_m and npu_s:
                    non_pu_m = round(100.0 * len(npu_m) / (len(npu_m) + len(npu_s)), 5)
                    non_pu_s = round(100.0 - non_pu_m, 5)
                elif npu_m:
                    non_pu_m, non_pu_s = 100.0, 0.0
                else:
                    non_pu_m, non_pu_s = 0.0, 100.0
        else:
            if is_fes:
                fes_cnt += 1
                ssr_total, sr_tot, r_tot = 6.0, 20.0, 74.0
            else:
                ssr_total, sr_tot, r_tot = 4.0, 22.0, 74.0

            # Allocate SR & R splits cleanly according to actual available roles
            if sr_m_cnt and sr_s_cnt:
                sr_m = sr_s = round(sr_tot / 2.0, 5)
            elif sr_m_cnt:
                sr_m, sr_s = sr_tot, 0.0
            elif sr_s_cnt:
                sr_m, sr_s = 0.0, sr_tot
            else:
                sr_m = sr_s = 0.0

            if r_m_cnt and r_s_cnt:
                r_m = r_s = round(r_tot / 2.0, 5)
            elif r_m_cnt:
                r_m, r_s = r_tot, 0.0
            elif r_s_cnt:
                r_m, r_s = 0.0, r_tot
            else:
                r_m = r_s = 0.0

            # If a banner somehow lacks SR or R completely, absorb into SSR so total stays 100.0
            ssr_total = round(100.0 - sr_m - sr_s - r_m - r_s, 5)

            has_16 = len(pickups) == 2 and ("1.6%" in desc or "1.6％" in desc) and ("0.8%" in desc or "0.8％" in desc)
            has_15 = len(pickups) == 3 and ("1.5%" in desc or "1.5％" in desc) and ("0.45%" in desc or "0.45％" in desc)
            if has_16 and abs(ssr_total - 4.0) < 1e-6:
                solo2_cnt += 1
                focus = _find_solo_focus_pickup(pickups, name, desc, meta["disp"], tw_names, jp_names, "1.6")
                for cid in pickups:
                    pu_weights[cid] = 1.6 if cid == focus else 0.8
                non_pu_m, non_pu_s = 0.8, 0.8
            elif has_15 and abs(ssr_total - 4.0) < 1e-6:
                solo3_cnt += 1
                focus = _find_solo_focus_pickup(pickups, name, desc, meta["disp"], tw_names, jp_names, "1.5")
                for cid in pickups:
                    pu_weights[cid] = 1.5 if cid == focus else 0.45
                non_pu_m, non_pu_s = 0.8, 0.8
            elif len(pickups) == 1 and abs(ssr_total - 4.0) < 1e-6:
                pu_weights[pickups[0]] = 1.0
                non_pu_m, non_pu_s = 1.5, 1.5
            elif len(pickups) >= 2 and abs(ssr_total - 4.0) < 1e-6:
                pu_tot = 2.4
                each = round(pu_tot / len(pickups), 5)
                for idx_p, cid in enumerate(pickups):
                    pu_weights[cid] = round(pu_tot - each * (len(pickups) - 1), 5) if idx_p == len(pickups) - 1 else each
                non_pu_m, non_pu_s = 0.8, 0.8
            elif pickups:
                pu_tot = round(min(ssr_total * 0.6, 2.4), 5)
                each = round(pu_tot / len(pickups), 5)
                for idx_p, cid in enumerate(pickups):
                    pu_weights[cid] = round(pu_tot - each * (len(pickups) - 1), 5) if idx_p == len(pickups) - 1 else each
                rem = round(ssr_total - sum(pu_weights.values()), 5)
                non_pu_m = round(rem / 2.0, 5)
                non_pu_s = round(rem - non_pu_m, 5)
            else:
                non_pu_m = round(ssr_total / 2.0, 5)
                non_pu_s = round(ssr_total - non_pu_m, 5)

            # Roll over non-PU SSR quota if one role has 0 non-PU SSRs (e.g. Main-only or Support-only banners)
            if not npu_m and npu_s:
                non_pu_s = round(non_pu_s + non_pu_m, 5)
                non_pu_m = 0.0
            elif npu_m and not npu_s:
                non_pu_m = round(non_pu_m + non_pu_s, 5)
                non_pu_s = 0.0
            elif not npu_m and not npu_s and pickups:
                extra = round((non_pu_m + non_pu_s) / len(pickups), 5)
                for idx_p, cid in enumerate(pickups):
                    if idx_p == len(pickups) - 1:
                        pu_weights[cid] = round(ssr_total - sum(pu_weights[c] for c in pickups[:-1]), 5)
                    else:
                        pu_weights[cid] = round(pu_weights[cid] + extra, 5)
                non_pu_m = non_pu_s = 0.0

        tot_check = round(sum(pu_weights.values()) + non_pu_m + non_pu_s + sr_m + sr_s + r_m + r_s, 5)
        assert abs(tot_check - 100.0) < 1e-3, f"[RateProfile] {ggid} sum={tot_check} != 100.0"
        profiles[ggid] = {
            "ssr_total": ssr_total,
            "sr_m": sr_m,
            "sr_s": sr_s,
            "r_m": r_m,
            "r_s": r_s,
            "pu_weights": pu_weights,
            "non_pu_ssr_m": non_pu_m,
            "non_pu_ssr_s": non_pu_s,
        }

    print(
        f"Rate profiles: total={len(profiles)}, solo_2(1.6/0.8)={solo2_cnt}, "
        f"solo_3(1.5/0.45)={solo3_cnt}, fes_1.5x(6%)={fes_cnt}, ssr_only(100%)={ssr_only_cnt}"
    )
    assert solo2_cnt == 32, f"Expected 32 solo-focus 1.6%/0.8% pools, got {solo2_cnt}"
    assert solo3_cnt == 48, f"Expected 48 solo-focus 1.5%/0.45% pools, got {solo3_cnt}"
    assert fes_cnt >= 5, f"Expected >=5 1.5x Fes (6%) pools, got {fes_cnt}"
    return profiles


# Official JP 4.5.0-4.23.0 NPick gachas (regular update imported verbatim in Japanese from official
# JP web news post_214..261, Shop/GoodsTable.csv Gacha Medals, and verified ui/gacha/banner/gch_npick00238..00298.png).
# Tuple: (banner_num, gacha_group_id, official_jp_name, tab_name, pickup_char_ids, medal_item_id, start_date)
JP_45_TO_51_OFFICIAL_GACHAS = [
    (238, "NPick00237", "クリスマスガチャ2025（イゾルデ/アンドロメダ）", "xmas2025", ["Ch016802106", "Ch012604103"], "Item_Gacha_Medal_0445", "2025/12/16 12:00:00"),
    (239, "NPick00238", "クリスマスガチャ2025（イゾルデ）", "xmas2025PU1", ["Ch016802106"], "Item_Gacha_Medal_0445", "2025/12/16 12:00:00"),
    (240, "NPick00239", "クリスマスガチャ2025（アンドロメダ）", "xmas2025PU2", ["Ch012604103"], "Item_Gacha_Medal_0445", "2025/12/16 12:00:00"),
    (241, "NPick00240", "深淵の来訪者ガチャ（ベルゼビュート）", "abyss_beelzebub", ["Ch018600108"], "Item_Gacha_Medal_0452", "2025/12/23 12:00:00"),
    (242, "NPick00241", "お正月ガチャ2026（ジークフリート/ソル/ブリュンヒルデ）", "newyear2026", ["Ch000408101", "Ch009604102", "Ch009804201"], "Item_Gacha_Medal_0450", "2025/12/31 00:00:00"),
    (243, "NPick00242", "お正月ガチャ2026（ジークフリート）", "newyear2026PU1", ["Ch000408101"], "Item_Gacha_Medal_0450", "2025/12/31 00:00:00"),
    (244, "NPick00243", "お正月ガチャ2026（ソル）", "newyear2026PU2", ["Ch009604102"], "Item_Gacha_Medal_0450", "2025/12/31 00:00:00"),
    (245, "NPick00244", "お正月ガチャ2026（ブリュンヒルデ）", "newyear2026PU3", ["Ch009804201"], "Item_Gacha_Medal_0450", "2025/12/31 00:00:00"),
    (246, "NPick00245", "新キャラピックアップガチャ（静御前/源義経）", "shizuka_yoshitsune", ["Ch019200105", "Ch019300101"], "Item_Gacha_Medal_0454", "2026/01/13 12:00:00"),
    (247, "NPick00246", "新キャラピックアップガチャ（静御前）", "shizukaPU", ["Ch019200105"], "Item_Gacha_Medal_0454", "2026/01/13 12:00:00"),
    (248, "NPick00247", "新キャラピックアップガチャ（源義経）", "yoshitsunePU", ["Ch019300101"], "Item_Gacha_Medal_0454", "2026/01/13 12:00:00"),
    (249, "NPick00248", "ましまろコラボガチャ（朝霞汐/エリザベート・バートリ/リヤナ）", "mashimaro2026", ["Ch019500104", "Ch001603105", "Ch015702205"], "Item_Gacha_Medal_0456", "2026/01/27 12:00:00"),
    (250, "NPick00249", "ましまろコラボガチャ（朝霞汐）", "mashimaroPU1", ["Ch019500104"], "Item_Gacha_Medal_0456", "2026/01/27 12:00:00"),
    (251, "NPick00250", "ましまろコラボガチャ（エリザベート・バートリ）", "mashimaroPU2", ["Ch001603105"], "Item_Gacha_Medal_0456", "2026/01/27 12:00:00"),
    (252, "NPick00251", "ましまろコラボガチャ（リヤナ）", "mashimaroPU3", ["Ch015702205"], "Item_Gacha_Medal_0456", "2026/01/27 12:00:00"),
    (253, "NPick00252", "バレンタインガチャ2026（クローデット/アナスタシア）", "valentine2026", ["Ch014804108", "Ch003008107"], "Item_Gacha_Medal_0458", "2026/02/10 12:00:00"),
    (254, "NPick00253", "バレンタインガチャ2026（アナスタシア）", "valentine2026PU1", ["Ch003008107"], "Item_Gacha_Medal_0458", "2026/02/10 12:00:00"),
    (255, "NPick00254", "バレンタインガチャ2026（クローデット）", "valentine2026PU2", ["Ch014804108"], "Item_Gacha_Medal_0458", "2026/02/10 12:00:00"),
    (256, "NPick00255", "新キャラピックアップガチャ（トリスタン（第2部）/ガラハッド（第2部））", "tristan_galahad", ["Ch002303106", "Ch002702102"], "Item_Gacha_Medal_0462", "2026/02/24 12:00:00"),
    (257, "NPick00256", "新キャラピックアップガチャ（トリスタン（第2部））", "tristanPU", ["Ch002303106"], "Item_Gacha_Medal_0462", "2026/02/24 12:00:00"),
    (258, "NPick00257", "新キャラピックアップガチャ（ガラハッド（第2部））", "galahadPU", ["Ch002702102"], "Item_Gacha_Medal_0462", "2026/02/24 12:00:00"),
    (259, "NPick00258", "れじぇくろ学園ガチャ2026前編（カティア/ガブリエル）", "school2026_1", ["Ch014905101", "Ch009405204"], "Item_Gacha_Medal_0464", "2026/03/10 12:00:00"),
    (260, "NPick00259", "れじぇくろ学園ガチャ2026前編（カティア）", "school2026_1PU1", ["Ch014905101"], "Item_Gacha_Medal_0464", "2026/03/10 12:00:00"),
    (261, "NPick00260", "れじぇくろ学園ガチャ2026前編（ガブリエル）", "school2026_1PU2", ["Ch009405204"], "Item_Gacha_Medal_0464", "2026/03/10 12:00:00"),
    (262, "NPick00261", "れじぇくろ学園ガチャ2026後編（ナディア/スネグーラチカ）", "school2026_2", ["Ch014104105", "Ch013403103"], "Item_Gacha_Medal_0469", "2026/03/24 12:00:00"),
    (263, "NPick00262", "れじぇくろ学園ガチャ2026後編（ナディア）", "school2026_2PU1", ["Ch014104105"], "Item_Gacha_Medal_0469", "2026/03/24 12:00:00"),
    (264, "NPick00263", "れじぇくろ学園ガチャ2026後編（スネグーラチカ）", "school2026_2PU2", ["Ch013403103"], "Item_Gacha_Medal_0469", "2026/03/24 12:00:00"),
    (265, "NPick00264", "コンビキャラガチャ（アンドロメダ＆カシオペア）", "combi_andro_cassio", ["Ch019700106"], "Item_Gacha_Medal_0472", "2026/04/07 12:00:00"),
    (266, "NPick00265", "新キャラピックアップガチャ（ジャック・ザ・リッパー/シャーロック・ホームズ）", "jack_holmes", ["Ch019800108", "Ch019900202"], "Item_Gacha_Medal_0473", "2026/04/07 12:00:00"),
    (267, "NPick00266", "新キャラピックアップガチャ（ジャック・ザ・リッパー）", "jackPU", ["Ch019800108"], "Item_Gacha_Medal_0473", "2026/04/07 12:00:00"),
    (268, "NPick00267", "新キャラピックアップガチャ（シャーロック・ホームズ）", "holmesPU", ["Ch019900202"], "Item_Gacha_Medal_0473", "2026/04/07 12:00:00"),
    (269, "NPick00268", "コンビキャラガチャ（ジョカ＆呂布）", "combi_joka_ryofu", ["Ch020000107"], "Item_Gacha_Medal_0476", "2026/04/21 12:00:00"),
    (270, "NPick00269", "原初の降臨者ガチャ（オーバーロード）", "origin_overlord", ["Ch020200104"], "Item_Gacha_Medal_0477", "2026/04/21 12:00:00"),
    (271, "NPick00270", "深淵の来訪者ガチャ（アルトリウス）", "abyss_artorius", ["Ch019400103"], "Item_Gacha_Medal_0478", "2026/04/21 12:00:00"),
    (272, "NPick00271", "指輪が導く絆の姿！新衣装キャラガチャ（シルドラ/ヤト）", "engage_syldra_yato", ["Ch013703106", "Ch013802102"], "Item_Gacha_Medal_0482", "2026/05/05 12:00:00"),
    (273, "NPick00272", "指輪が導く絆の姿！新衣装キャラガチャ（シルドラ）", "engage_syldraPU", ["Ch013703106"], "Item_Gacha_Medal_0482", "2026/05/05 12:00:00"),
    (274, "NPick00273", "指輪が導く絆の姿！新衣装キャラガチャ（ヤト）", "engage_yatoPU", ["Ch013802102"], "Item_Gacha_Medal_0482", "2026/05/05 12:00:00"),
    (275, "NPick00274", "新選組シェイプアップ列伝ガチャ（沖田総司/土方歳三）", "shinsengumi2026", ["Ch001304106", "Ch012103101"], "Item_Gacha_Medal_0486", "2026/05/19 12:00:00"),
    (276, "NPick00275", "新選組シェイプアップ列伝ガチャ（沖田総司）", "shinsengumiPU1", ["Ch001304106"], "Item_Gacha_Medal_0486", "2026/05/19 12:00:00"),
    (277, "NPick00276", "新選組シェイプアップ列伝ガチャ（土方歳三）", "shinsengumiPU2", ["Ch012103101"], "Item_Gacha_Medal_0486", "2026/05/19 12:00:00"),
    (278, "NPick00277", "深淵のジューンブライドガチャ（ニャルラトフィス/シグルド）", "bride2026", ["Ch017501107", "Ch017701108"], "Item_Gacha_Medal_0489", "2026/06/02 12:00:00"),
    (279, "NPick00278", "深淵のジューンブライドガチャ（ニャルラトフィス）", "bride2026PU1", ["Ch017501107"], "Item_Gacha_Medal_0489", "2026/06/02 12:00:00"),
    (280, "NPick00279", "深淵のジューンブライドガチャ（シグルド）", "bride2026PU2", ["Ch017701108"], "Item_Gacha_Medal_0489", "2026/06/02 12:00:00"),
    (281, "NPick00280", "時を超え、託す想いガチャ（ホーエンハイム/ヤマトタケル）", "hohen_yamato", ["Ch014404105", "Ch000807101"], "Item_Gacha_Medal_0494", "2026/06/16 12:00:00"),
    (282, "NPick00281", "時を超え、託す想いガチャ（ホーエンハイム）", "hohenPU", ["Ch014404105"], "Item_Gacha_Medal_0494", "2026/06/16 12:00:00"),
    (283, "NPick00282", "時を超え、託す想いガチャ（ヤマトタケル）", "yamatoPU", ["Ch000807101"], "Item_Gacha_Medal_0494", "2026/06/16 12:00:00"),
    (284, "NPick00283", "アクアリウム！ガチャ（リトリー/ルサルカ）", "aquarium2026", ["Ch017802104", "Ch006404207"], "Item_Gacha_Medal_0497", "2026/07/07 12:00:00"),
    (285, "NPick00284", "アクアリウム！ガチャ（リトリー）", "aquarium2026PU1", ["Ch017802104"], "Item_Gacha_Medal_0497", "2026/07/07 12:00:00"),
    (286, "NPick00285", "アクアリウム！ガチャ（ルサルカ）", "aquarium2026PU2", ["Ch006404207"], "Item_Gacha_Medal_0497", "2026/07/07 12:00:00"),
    (287, "NPick00286", "アクアリウム！ガチャ（ジャネット）", "aquarium2026PU3", ["Ch017401106"], "Item_Gacha_Medal_0498", "2026/07/14 12:00:00"),
    (288, "NPick00287", "魔法天使れじぇくろガチャ（ミカエル/ソロモン/ハデス）", "mahoutenshi2026", ["Ch004907101", "Ch001005103", "Ch011606206"], "Item_Gacha_Medal_0503", "2026/07/28 12:00:00"),
    (289, "NPick00288", "魔法天使れじぇくろガチャ（ソロモン）", "mahoutenshiPU1", ["Ch001005103"], "Item_Gacha_Medal_0503", "2026/07/28 12:00:00"),
    (290, "NPick00289", "魔法天使れじぇくろガチャ（ハデス）", "mahoutenshiPU2", ["Ch011606206"], "Item_Gacha_Medal_0503", "2026/07/28 12:00:00"),
    (291, "NPick00290", "魔法天使れじぇくろガチャ（ミカエル）", "mahoutenshiPU3", ["Ch004907101"], "Item_Gacha_Medal_0503", "2026/07/28 12:00:00"),
    (292, "NPick00291", "常夏の楽園に想いを馳せてガチャ（坂本龍馬/マスター・サフィー）", "paradise2026", ["Ch017201108", "Ch010704102"], "Item_Gacha_Medal_0507", "2026/08/11 12:00:00"),
    (293, "NPick00292", "常夏の楽園に想いを馳せてガチャ（坂本龍馬）", "paradise2026PU1", ["Ch017201108"], "Item_Gacha_Medal_0507", "2026/08/11 12:00:00"),
    (294, "NPick00293", "常夏の楽園に想いを馳せてガチャ（マスター・サフィー）", "paradise2026PU2", ["Ch010704102"], "Item_Gacha_Medal_0507", "2026/08/11 12:00:00"),
    (295, "NPick00294", "キミに熱いエールをガチャ（パーシヴァル/ヘルミィ）", "yell2026", ["Ch018701107", "Ch015203203"], "Item_Gacha_Medal_0512", "2026/08/25 12:00:00"),
    (296, "NPick00295", "キミに熱いエールをガチャ（パーシヴァル）", "yell2026PU1", ["Ch018701107"], "Item_Gacha_Medal_0512", "2026/08/25 12:00:00"),
    (297, "NPick00296", "キミに熱いエールをガチャ（ヘルミィ）", "yell2026PU2", ["Ch015203203"], "Item_Gacha_Medal_0512", "2026/08/25 12:00:00"),
    (298, "NPick00297", "遥けき時を想うガチャ（二コラ・フラメル）", "flamel2026", ["Ch020300105"], "Item_Gacha_Medal_0517", "2026/09/08 12:00:00"),
]


# 11 abnormal / assetless gacha groups that have zero banner or main visual assets across JP/TW/EN archives
ASSETLESS_GACHA_GROUPS = {
    "Sp10001", "Sp10002", "Sp90006", "Sp90008",
    "NPick00080", "Sp90026", "Sp90046",
    "Other_Ticket_Gacha_SR_01", "Other_Ticket_Gacha_SR_03",
    "Other_Ticket_Gacha_SR_04", "Other_Ticket_Gacha_SSR10_04",
}


# Official JP SoldierType names (verbatim from JP 5.1.0 ItemList.csv 選べる{Class}ピックアップガチャ)
JP_SOLDIER_NAMES = {
    1: "ソルジャー",
    2: "ランサー",
    3: "ライダー",
    4: "セイント",
    5: "ソーサラー",
    6: "シューター",
    7: "エアリアル",
    8: "アサシン",
}

# Official JP button_sales_text ribbons (verbatim from JP ItemList.csv / ShopProductList.csv / gacha_info.html / DMM JP)
JP_BUTTON_SALES_MAP = {
    "必出1隻SR以上角色": "SR以上1体確定",
    "每日限購1次": "1日1回限定",
    "期間中限購1次": "期間中1回限定",
    "限購1次": "1回限定",
    "限購1次！必出1隻SR以上角色": "1回限定！SR以上1体確定",
    "必出1隻SSR角色": "SSR1体確定",
    "必出1隻SSR校色": "SSR1体確定",
    "必出1隻SSR主戰角色": "SSRメイン1体確定",
    "必出1隻SSR後援角色": "SSRサポート1体確定",
    "必出SSR角色": "SSRキャラ確定",
    "必出SSR主戰角色": "SSRメイン確定",
    "必出SSR後援角色": "SSRサポート確定",
}

# Unambiguous Traditional-Chinese-only glyphs / TW-only gacha phrases (never valid in JP 5.1.0 gacha text)
_TW_ONLY_RE = re.compile(
    r"[轉蛋會嗎們這體獎發圖實與對戰經滿禮賣隻處勵寶從歐齊]|週年|精選|必出|限購|免費|魔寶石|主戰|後援|票券|角色|上升|為止|每天"
)


def load_official_jp_gacha_context(zf):
    """Load strictly official JP & EN reference datasets for zero-self-translation gacha localization."""
    jp_items = {
        (r.get("ItemId") or "").strip(): {
            "name": (r.get("Name") or "").strip(),
            "desc": (r.get("Description") or "").strip(),
        }
        for r in read_csv_dicts(zf, "Item/ItemList.csv")
        if (r.get("ItemId") or "").strip()
    }
    jp_char_rows = {
        (r.get("CharacterID") or "").strip(): r
        for r in read_csv_dicts(zf, "Character/Character.csv")
        if (r.get("CharacterID") or "").strip()
    }
    jp_tenmei = {
        safe_int(r.get("TenmeiType"), 0): (r.get("Name") or "").strip()
        for r in read_csv_dicts(zf, "ForceType/TenmeiType.csv")
        if safe_int(r.get("TenmeiType"), 0) > 0 and (r.get("Name") or "").strip()
    }
    jp_banner_set = set()
    if os.path.exists(JP_FILEINFO_DGS):
        fi = json.load(open(JP_FILEINFO_DGS, "r", encoding="utf-8"))
        jp_banner_set = {
            e["Name"].lower()
            for e in fi.get("List", [])
            if isinstance(e, dict) and (e.get("Name") or "").lower().startswith("ui/gacha/banner/")
        }
    wp_posts = []
    wp_dir = os.path.join(ARCHIVE, "web", "api_json")
    for idx in (1, 2, 3):
        fp = os.path.join(wp_dir, f"wp_posts_{idx}.json")
        if not os.path.exists(fp):
            continue
        for p in json.load(open(fp, "r", encoding="utf-8")):
            title = html.unescape(re.sub(r"<[^>]+>", "", (p.get("title") or {}).get("rendered", ""))).strip()
            raw = re.sub(r"<(script|style)[^>]*>.*?</\1>", "", (p.get("content") or {}).get("rendered", ""), flags=re.S | re.I)
            plain = html.unescape(re.sub(r"<[^>]+>", "\n", raw))
            lines = [re.sub(r"\s+", " ", ln).strip() for ln in plain.splitlines() if ln.strip()]
            wp_posts.append((p.get("id", 0), (p.get("date") or "")[:10], title, "\n".join(lines), lines))
    en_items = {}
    if os.path.exists(EN_MASTER_ZIP):
        with zipfile.ZipFile(EN_MASTER_ZIP) as ze:
            for r in read_csv_dicts(ze, "Item/ItemList.csv"):
                iid = (r.get("ItemId") or "").strip()
                if iid:
                    en_items[iid] = (r.get("Name") or "").strip()
    return {
        "jp_items": jp_items,
        "jp_char_rows": jp_char_rows,
        "jp_tenmei": jp_tenmei,
        "jp_banner_set": jp_banner_set,
        "wp_posts": wp_posts,
        "en_items": en_items,
    }


def _clean_jp_gacha_name_from_ticket(tname: str) -> str:
    s = (tname or "").strip()
    s = re.sub(r"[\s　]*(?:10連)?無料券\d*(?:（[^）]*）)?$", "", s)
    s = re.sub(r"[\s　]*ガチャチケット\d*(?:（[^）]*）)?$", "ガチャ", s)
    s = re.sub(r"[\s　]*チケット\d*(?:（[^）]*）)?$", "ガチャ", s)
    return s.strip()


def _clean_jp_gacha_name_from_button(bid: str) -> str:
    s = (bid or "").strip()
    if not s or s.startswith(("無償", "有償", "フレンド", "無料", "チュートリアル")):
        return ""
    s = re.sub(r"_(?:10回引く|1回引く|10連|1連|単発).*$", "", s)
    s = re.sub(r"_\d+\.\d+\.\d+.*$", "", s)
    s = re.sub(r"ガチャチケット$", "ガチャ", s)
    s = re.sub(r"チケット$", "ガチャ", s)
    s = re.sub(r"無料券$", "", s)
    s = s.strip("_ 　")
    if s and "ガチャ" not in s:
        s += "ガチャ"
    return s


def _clean_jp_ticket_desc(tdesc: str) -> str:
    s = (tdesc or "").strip()
    if not s:
        return ""
    s = re.sub(r"（[^）]*(?:期限付き|まで有効)）", "", s)
    s = re.sub(r"\([^)]*(?:期限付き|まで有効)\)", "", s)
    merged = []
    for raw_ln in s.splitlines():
        ln = raw_ln.strip()
        if not ln:
            continue
        if merged and not ln.startswith("※") and not merged[-1].endswith(("。", "！", "!", "」")):
            merged[-1] += ln
        else:
            merged.append(ln)
    return "@@@".join(merged[:3])


def _localize_jp_native_gachas(mg, jp_ctx, char_names_jp):
    """Localize all JP-banner pre-4.5 gachas in master_load_ja.json using strictly official JP archive sources,
    while preserving TW/Global-exclusive banners (no JP banner PNG) verbatim in TW for the trilingual union."""
    jp_items = jp_ctx["jp_items"]
    jp_char_rows = jp_ctx["jp_char_rows"]
    jp_tenmei = jp_ctx["jp_tenmei"]
    jp_banner_set = jp_ctx["jp_banner_set"]
    wp_posts = jp_ctx["wp_posts"]

    gs_to_gg = {
        (s.get("gacha_id") or "").strip(): (s.get("gacha_group_id") or "").strip()
        for s in mg.get("gacha_group_setting", [])
        if s.get("gacha_id") and s.get("gacha_group_id")
    }
    btn_by_id = {
        (b.get("button_id") or "").strip(): b
        for b in mg.get("gacha_button_setting", [])
        if b.get("button_id")
    }
    sel_by_gg = {}
    for row in mg.get("select_pick_character_list", []):
        ggid = (row.get("gacha_group_id") or "").strip()
        mid = (row.get("reward_item_id") or row.get("master_character_id") or "").strip()
        if ggid and mid in jp_char_rows:
            sel_by_gg.setdefault(ggid, []).append(mid)

    # Collect raw ticket items & button IDs per gacha_group_id BEFORE free-gacha button overwrite
    gg_tkts = {}
    gg_btns = {}
    for di in mg.get("gacha_detail_info", []):
        ggid = gs_to_gg.get((di.get("gacha_id") or "").strip(), "")
        if not ggid:
            continue
        bs = (di.get("button_setting") or "").strip()
        if bs:
            gg_btns.setdefault(ggid, []).append(bs)
            pr = (btn_by_id.get(bs, {}).get("price") or {}).get("master_id", "")
            if pr in jp_items and pr not in ("Item_Stone_Free", "Item_Stone_Paid", ""):
                gg_tkts.setdefault(ggid, []).append(pr)

    banner_to_tkt = {}
    for gg in mg.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        bid = (gg.get("banner_resource_id") or "").strip().lower()
        if bid and ggid in gg_tkts and bid not in banner_to_tkt:
            banner_to_tkt[bid] = gg_tkts[ggid][0]

    # Fixed verbatim official JP names/descriptions from jp_misc (7001/7002.html, gacha_info.html), ItemList.csv & wp_posts
    FIXED_JP = {
        "Other_Tutorial1": (
            "チュートリアルガチャ",
            "1回限定！無料10連ガチャ！",
        ),
        "Other_Normal1": (
            "ノーマルガチャ",
            "フレンドコインを使用してガチャを引くことで@@@アイテムやキャラを入手することができます。",
        ),
        "Other_Premium1": (
            "プレミアムガチャ",
            "魔宝石を使用してガチャを引くことで@@@キャラを入手することができます。",
        ),
        "Special_Chara1": (
            "リリース記念ガチャ",
            "リリース記念ガチャ@@@<color=#ff4040>10連目はSSRキャラが1体確定！</color>",
        ),
        "Sp00004": (
            "ハーフアニバーサリー記念 SSRメイン1体確定10連ガチャ",
            "<color=orange>ハーフアニバーサリー記念</color>@@@<color=#ff4040>SSRメインキャラが1体以上確定する10連ガチャ！</color>",
        ),
        "Sp00005": (
            "ハーフアニバーサリー記念 SSRサポート1体確定10連ガチャ",
            "<color=orange>ハーフアニバーサリー記念</color>@@@<color=#ff4040>SSRサポートキャラが1体以上確定する10連ガチャ！</color>",
        ),
        "Sp00007": (
            "リリース300日突破記念 SSR1体確定10連ガチャ",
            "<color=orange>リリース300日突破記念</color>@@@<color=#ff4040>SSRキャラが1体以上確定する10連ガチャ！</color>",
        ),
        "Sp00011": (
            "人気投票ピックアップガチャ",
            "<color=orange>人気投票ピックアップガチャ</color>@@@開催期間中はピックアップ対象キャラの出現率がアップします。",
        ),
        "Sp00013": (
            "リリース500日記念 SSR1体確定10連ガチャ",
            "<color=orange>リリース500日記念</color>@@@<color=#ff4040>SSRキャラが1体以上確定する10連ガチャ！</color>",
        ),
    }
    PITY_100_GGIDS = {"Sp00016", "Sp00019", "Sp00023", "Sp00026", "Sp00029", "Sp00033", "Sp00034"}

    def _find_wp_match(pickups):
        pnames = [
            char_names_jp[c].split("（")[0].strip()
            for c in pickups
            if c in char_names_jp and len(char_names_jp[c].split("（")[0].strip()) >= 2
        ]
        if not pnames:
            return "", ""
        req = pnames[:2]
        for _pid, _dt, _title, plain, lines in wp_posts:
            if "ガチャ" not in plain or not all(pn in plain for pn in req):
                continue
            gname = ""
            gdesc = ""
            for ln in lines:
                if not gname:
                    m = re.search(r"「([^「」]{4,45}ガチャ[^「」]{0,20})」", ln)
                    if m and not any(
                        bad in m.group(1)
                        for bad in ("無料", "キャンペーン", "1日1回", "最大", "チケット", "セット", "パック", "事前登録", "ログイン", "交換")
                    ):
                        gname = m.group(1)
                if not gdesc and 14 <= len(ln) <= 110 and not ln.startswith(("※", "・")):
                    if ("出現率がアップ" in ln or "出現率UP" in ln) and ("ガチャ" in ln or "出現率" in ln):
                        gdesc = ln
            if gname or gdesc:
                return gname, gdesc
        return "", ""

    jp_native_ggids = set()
    localized_cnt = 0
    for gg in mg.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        bid = (gg.get("banner_resource_id") or "").strip()
        if not bid or f"ui/gacha/banner/{bid.lower()}.png" not in jp_banner_set:
            continue  # TW/Global-exclusive union banner -> keep official TW verbatim
        jp_native_ggids.add(ggid)

        cur_name = (gg.get("name") or "").strip()
        cur_desc = (gg.get("description") or "").strip()
        already_pure_jp = (
            bool(re.search(r"[\u3040-\u309f]", cur_desc))
            and not _TW_ONLY_RE.search(cur_name)
            and not _TW_ONLY_RE.search(cur_desc)
        )
        if already_pure_jp:
            if _TW_ONLY_RE.search(gg.get("gacha_tab_name") or ""):
                gg["gacha_tab_name"] = cur_name[:24]
            continue

        if ggid in FIXED_JP:
            jp_name, jp_desc = FIXED_JP[ggid]
        else:
            intros = [
                (x.get("master_id") or "").strip()
                for x in (gg.get("individual_introduction_id_list") or [])
                if (x.get("master_id") or "").strip() in char_names_jp
            ]
            if not intros:
                intros = [
                    c for c in (gg.get("gacha_top_display_character_id_list") or [])
                    if c in char_names_jp
                ]
            direct_tkts = gg_tkts.get(ggid) or []
            shared_tkt = banner_to_tkt.get(bid.lower(), "")
            tkt_id = direct_tkts[0] if direct_tkts else shared_tkt
            tkt_info = jp_items.get(tkt_id) if tkt_id else None

            # 1. Determine official JP gacha name
            jp_name = ""
            if tkt_info and tkt_info["name"] and "ガチャ" in tkt_info["name"]:
                jp_name = _clean_jp_gacha_name_from_ticket(tkt_info["name"])
            if not jp_name:
                for bs in gg_btns.get(ggid, ()):
                    cand = _clean_jp_gacha_name_from_button(bs)
                    if cand:
                        jp_name = cand
                        break
            wp_name, wp_desc = ("", "")
            if not jp_name or (gg.get("gacha_type") != 3 and not ggid.startswith(("Sp", "Other_Ticket"))):
                wp_name, wp_desc = _find_wp_match(intros)
            if not jp_name and wp_name:
                jp_name = wp_name

            is_select = safe_int(gg.get("gacha_type"), 1) == 3
            if not jp_name:
                if is_select:
                    cands = sel_by_gg.get(ggid, [])
                    stypes = sorted({safe_int(jp_char_rows[c].get("SoldierType"), 0) for c in cands if c in jp_char_rows} - {0})
                    ttypes = sorted({safe_int(jp_char_rows[c].get("TenmeiType"), 0) for c in cands if c in jp_char_rows} - {0})
                    if len(stypes) == 1 and stypes[0] in JP_SOLDIER_NAMES:
                        jp_name = f"選べる{JP_SOLDIER_NAMES[stypes[0]]}ピックアップガチャ"
                    elif len(ttypes) == 1 and ttypes[0] in jp_tenmei:
                        jp_name = f"選べるピックアップガチャ（{jp_tenmei[ttypes[0]]}）"
                    else:
                        jp_name = "選べるピックアップガチャ"
                elif intros:
                    p_short = "/".join(char_names_jp[c].split("（")[0] for c in intros[:3])
                    jp_name = f"ピックアップガチャ（{p_short}）"
                else:
                    jp_name = "ピックアップガチャ"

            # 2. Determine official JP gacha description (zero self-translation)
            jp_desc = ""
            if ggid.startswith(("Other_Ticket", "Sp")) and direct_tkts and jp_items.get(direct_tkts[0], {}).get("desc"):
                jp_desc = _clean_jp_ticket_desc(jp_items[direct_tkts[0]]["desc"])
                if ggid in PITY_100_GGIDS and "100連目" not in jp_desc:
                    jp_desc += "@@@<color=#ff4040>100連目にはSSRキャラが1体確定で出現します！</color>"
            elif is_select:
                sel_lim = max(1, safe_int(gg.get("select_limit"), 2))
                lines_d = []
                if jp_name != "選べるピックアップガチャ":
                    lines_d.append(f"<color=orange>{jp_name}</color>")
                lines_d.append(f"ピックアップキャラを{sel_lim}体選択できるガチャです。")
                if intros and len(intros) <= 4:
                    pu_str = "・".join(char_names_jp[c] for c in intros[:4])
                    lines_d.append(f"<color=#ff4040>{pu_str}</color>")
                else:
                    lines_d.append("開催期間中は、選んだキャラの出現率がアップします！")
                jp_desc = "@@@".join(lines_d[:3])
            else:
                lines_d = [f"<color=orange>{jp_name}</color>"]
                if intros:
                    pu_str = "・".join(f"「{char_names_jp[c]}」" for c in intros[:3])
                    lines_d.append(f"ピックアップ対象：{pu_str}")
                lines_d.append(wp_desc or "開催期間中はピックアップ対象キャラの出現率がアップします。")
                jp_desc = "@@@".join(lines_d[:3])

        gg["name"] = jp_name
        gg["description"] = jp_desc
        if _TW_ONLY_RE.search(gg.get("gacha_tab_name") or ""):
            gg["gacha_tab_name"] = jp_name[:24]
        localized_cnt += 1

    # Replace TW button_sales_text with exact official JP ribbons on all JP-banner gachas
    sales_replaced = 0
    for di in mg.get("gacha_detail_info", []):
        ggid = gs_to_gg.get((di.get("gacha_id") or "").strip(), "")
        if ggid not in jp_native_ggids:
            continue
        st = (di.get("button_sales_text") or "").strip()
        if st in JP_BUTTON_SALES_MAP:
            di["button_sales_text"] = JP_BUTTON_SALES_MAP[st]
            sales_replaced += 1

    return jp_native_ggids, localized_cnt, sales_replaced


def load_official_jp_news_descriptions(char_names_jp):
    """Extract official verbatim JP gacha intro sentences from archived web/news/post_214..261.html."""
    news_dir = os.path.join(ARCHIVE, "web", "news")
    posts = []
    if os.path.isdir(news_dir):
        for fn in sorted(os.listdir(news_dir)):
            m = re.match(r"^post_(\d+)\.html$", fn)
            if not m or int(m.group(1)) < 210:
                continue
            raw = open(os.path.join(news_dir, fn), "r", encoding="utf-8", errors="replace").read()
            body_m = re.search(r"<main[^>]*>(.*?)</main>", raw, re.S | re.I) or re.search(r"<article[^>]*>(.*?)</article>", raw, re.S | re.I)
            body = body_m.group(1) if body_m else raw
            body = re.sub(r"<(script|style)[^>]*>.*?</\1>", "", body, flags=re.S | re.I)
            chunks = [
                re.sub(r"\s+", " ", html.unescape(re.sub(r"<[^>]+>", "", x))).strip()
                for x in re.findall(r"<(?:h[1-4]|p)[^>]*>.*?</(?:h[1-4]|p)>", body, re.S | re.I)
            ]
            chunks = [c for c in chunks if len(c) >= 12]
            posts.append((int(m.group(1)), "\n".join(chunks), chunks))

    desc_by_ggid = {}
    for _bnum, ggid, jp_name, _tab, pickups, _medal, _start in JP_45_TO_51_OFFICIAL_GACHAS:
        base_title = jp_name.split("（")[0].strip()
        p_names = [char_names_jp.get(c, "").split("（")[0].strip() for c in pickups if char_names_jp.get(c)]
        p_names = [n for n in p_names if len(n) >= 2]
        best = ""
        # 1. Exact banner title match in official JP post
        for _pnum, full_txt, chunks in posts:
            if base_title in full_txt or (p_names and all(pn in full_txt for pn in p_names)):
                for c in chunks:
                    if ("登場" in c or "開催" in c or "出現率がアップ" in c) and (
                        base_title in c or any(pn in c for pn in p_names)
                    ):
                        if len(c) <= 220:
                            best = c
                            break
                if best:
                    break
        if not best:
            # Official standard JP pickup banner wording using official JP banner title & character names
            pu_str = "・".join(f"「{char_names_jp.get(c, c)}」" for c in pickups)
            best = f"{jp_name}\nピックアップ対象：{pu_str}\n開催期間中はピックアップ対象キャラの出現率がアップします。"
        desc_by_ggid[ggid] = best
    return desc_by_ggid


def parse_semver_tuple(v: str):
    """Parse '1.7.0' or '4.24.0' into a comparable (major, minor, patch) tuple; raise on invalid."""
    s = (v or "").strip()
    m = re.fullmatch(r"(\d+)\.(\d+)(?:\.(\d+))?", s)
    if not m:
        raise ValueError(f"Unparseable Master CSV Version: {v!r}")
    return (int(m.group(1)), int(m.group(2)), int(m.group(3) or 0))


def prune_master_reward_for_client(mr):
    """Prune redundant client-side Reward_Drop/Reward_Dailydrop type=2 rows and orphan random_reward_table rows,
    plus exact-duplicate rows across all 4 subtables.
    Does NOT mutate `mr` or server-side JP CSV drop tables (`rew_rnd_map`).
    Conservative: keeps Reward_Drop/Reward_Dailydrop reward_ids that only have reward_type == 2 (no type=3 display).
    """
    def is_drop_prefix(s):
        return s.startswith("Reward_Drop") or s.startswith("Reward_Dailydrop")

    def dedup_exact(rows):
        seen = set()
        out = []
        for r in rows:
            k = json.dumps(r, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
            if k not in seen:
                seen.add(k)
                out.append(r)
        return out

    rl_orig = mr.get("reward_list", [])
    dec_orig = mr.get("decision_reward_table", [])
    rnd_orig = mr.get("random_reward_table", [])
    disp_orig = mr.get("display_reward_table", [])

    types_by_rid = {}
    for x in rl_orig:
        rid = (x.get("reward_id") or "").strip()
        types_by_rid.setdefault(rid, set()).add(safe_int(x.get("reward_type"), 0))

    drop_with_3 = {rid for rid, ts in types_by_rid.items() if is_drop_prefix(rid) and 3 in ts}
    rl_kept = [
        x for x in rl_orig
        if not (
            (x.get("reward_id") or "").strip() in drop_with_3
            and safe_int(x.get("reward_type"), 0) == 2
        )
    ]
    kept_rtids_type2 = {
        (x.get("reward_table_id") or "").strip()
        for x in rl_kept
        if safe_int(x.get("reward_type"), 0) == 2
    }
    rnd_kept = [
        x for x in rnd_orig
        if not (
            is_drop_prefix((x.get("reward_id") or "").strip())
            and (x.get("reward_id") or "").strip() not in kept_rtids_type2
        )
    ]

    rl_out = dedup_exact(rl_kept)
    dec_out = dedup_exact(dec_orig)
    rnd_out = dedup_exact(rnd_kept)
    disp_out = dedup_exact(disp_orig)

    # Safety assertions: non-drop reward families must remain completely intact.
    for prefix in ("Reward_Event_Story_115_", "Reward_BoardGame_027_Totalpoint_"):
        b_cnt = sum(1 for x in rl_orig if (x.get("reward_id") or "").startswith(prefix))
        a_cnt = sum(1 for x in rl_out if (x.get("reward_id") or "").startswith(prefix))
        assert b_cnt > 0 and a_cnt == b_cnt, f"[Reward Prune] {prefix} count changed: {b_cnt} -> {a_cnt}"
    ol_b = sum(1 for x in rnd_orig if "OracleLiberatorExplore" in (x.get("reward_id") or ""))
    ol_a = sum(1 for x in rnd_out if "OracleLiberatorExplore" in (x.get("reward_id") or ""))
    assert ol_a == ol_b, f"[Reward Prune] OracleLiberatorExplore random_reward_table count changed: {ol_b} -> {ol_a}"

    pruned_mr = dict(mr)
    pruned_mr["reward_list"] = rl_out
    pruned_mr["decision_reward_table"] = dec_out
    pruned_mr["random_reward_table"] = rnd_out
    pruned_mr["display_reward_table"] = disp_out
    stats = {
        "before": {
            "reward_list": len(rl_orig),
            "decision_reward_table": len(dec_orig),
            "random_reward_table": len(rnd_orig),
            "display_reward_table": len(disp_orig),
        },
        "after": {
            "reward_list": len(rl_out),
            "decision_reward_table": len(dec_out),
            "random_reward_table": len(rnd_out),
            "display_reward_table": len(disp_out),
        },
        "drop_with_3_ids": len(drop_with_3),
    }
    return pruned_mr, stats


def build_master_load_for_lang(
    src_path,
    lang,
    all_main_ids,
    all_supp_ids,
    char_names_jp,
    jp_news_descs,
    gacha_pools,
    ratios_bundle,
    valid_item_ids=None,
    fileinfo_paths=None,
    jp_reward_csvs=None,
    jp_gacha_ctx=None,
    gacha_rate_profiles=None,
    first_table_to_group=None,
):
    data = json.load(open(src_path, "r", encoding="utf-8"))
    mg = data["result"]["master_gacha"]
    playable_set = set(all_main_ids) | set(all_supp_ids)

    # 0. Filter out 11 abnormal assetless gacha pools (missing artwork across all regions)
    mg["gacha_group"] = [
        gg for gg in mg.get("gacha_group", [])
        if gg.get("gacha_group_id", "") not in ASSETLESS_GACHA_GROUPS
    ]

    # 0b. Language-specific official gacha text fixes (BEFORE free-gacha button overwrite so raw JP ticket IDs remain intact):
    #     - ja: localize all 790 JP-banner pre-4.5 gachas from strictly official JP sources (preserving 131 TW/Global-exclusive union pools)
    #     - en: fix official EN server's 2 leaked TW Chinese titles (NPick00070/NPick00071) from official EN ItemList.csv
    jp_native_ggids = set()
    jp_loc_cnt = 0
    jp_sales_cnt = 0
    if lang == "ja" and jp_gacha_ctx:
        jp_native_ggids, jp_loc_cnt, jp_sales_cnt = _localize_jp_native_gachas(mg, jp_gacha_ctx, char_names_jp)
    elif lang == "en" and jp_gacha_ctx:
        en_items = jp_gacha_ctx.get("en_items") or {}
        en_name_fixes = {
            "NPick00070": re.sub(r"\s*10x\s+Free\s+ticket$", "", en_items.get("Item_Ticket_Gacha_R10_69", ""), flags=re.I).strip(),
            "NPick00071": re.sub(r"\s*10x\s+Free\s+ticket$", "", en_items.get("Item_Ticket_Gacha_R10_70", ""), flags=re.I).strip(),
        }
        for gg in mg.get("gacha_group", []):
            ggid = gg.get("gacha_group_id", "")
            if ggid in en_name_fixes and en_name_fixes[ggid]:
                gg["name"] = en_name_fixes[ggid]

    # 1. Extend all gacha schedule dates to 9999/12/30 (preserving / vs -), unlock infinite SelectPick re-selects,
    #    and convert all top free gachas (originally is_free=True with invisible ticket costs & finite max_roll_number)
    #    into truly unlimited zero-cost free gachas (Item_Stone_Free x 0, clean official "免費/無料/Free" button, zero red dot).
    orig_free_ggids = {
        gg.get("gacha_group_id", "")
        for gg in mg.get("gacha_group", [])
        if gg.get("is_free") and gg.get("gacha_group_id")
    }
    gs_list = mg.get("gacha_group_setting", [])
    orig_free_gids = {
        s.get("gacha_id", "")
        for s in gs_list
        if s.get("gacha_group_id", "") in orig_free_ggids and s.get("gacha_id")
    }
    non_free_gids = {
        s.get("gacha_id", "")
        for s in gs_list
        if s.get("gacha_group_id", "") not in orig_free_ggids and s.get("gacha_id")
    }
    orig_free_btn_ids = {
        di.get("button_setting", "")
        for di in mg.get("gacha_detail_info", [])
        if di.get("gacha_id", "") in orig_free_gids and di.get("button_setting")
    }
    non_free_btn_ids = {
        di.get("button_setting", "")
        for di in mg.get("gacha_detail_info", [])
        if di.get("gacha_id", "") in non_free_gids and di.get("button_setting")
    }
    assert not (orig_free_btn_ids & non_free_btn_ids), (
        f"[Gacha Invariant] Free gacha buttons unexpectedly shared with paid/ticket banners: {orig_free_btn_ids & non_free_btn_ids}"
    )

    backfilled_blank = 0
    for gg in mg.get("gacha_group", []):
        for k in list(gg.keys()):
            kl = k.lower()
            if "end" in kl or "limit" in kl:
                if isinstance(gg[k], str) and re.match(r"^\d{4}[-/]", gg[k]):
                    gg[k] = "9999/12/30 23:59:59" if "/" in gg[k] else FOREVER_STR
                elif isinstance(gg[k], int) and gg[k] > 1_000_000_000:
                    gg[k] = FOREVER_UNIX
        if "is_end" in gg:
            gg["is_end"] = False
        # Unlock unlimited re-selection for ALL SelectPick (gacha_type == 3) banners (paired with wrap-around in gameplay.go)
        if safe_int(gg.get("gacha_type"), 1) == 3:
            gg["select_reset_limit"] = 999
        # Convert all originally is_free=True banners to truly unlimited zero-cost free banners
        if gg.get("gacha_group_id", "") in orig_free_ggids:
            gg["is_free"] = False
            gg["max_roll_number"] = 0
        # Permanently eliminate blank gacha pages: if BOTH display image AND display character list are empty,
        # backfill from this pool's official individual_introduction_id_list (or pickup pool).
        disp_img = (gg.get("gacha_top_display_image_id") or "").strip()
        disp_chars = gg.get("gacha_top_display_character_id_list") or []
        if not disp_img and not disp_chars:
            cands = []
            for intro in gg.get("individual_introduction_id_list") or []:
                mid = (intro.get("master_id") or "").strip()
                if mid in playable_set and mid not in cands:
                    cands.append(mid)
            if not cands:
                ggid = gg.get("gacha_group_id", "")
                for mid in (gacha_pools.get(ggid) or {}).get("pickups") or []:
                    if mid in playable_set and mid not in cands:
                        cands.append(mid)
            if cands:
                gg["gacha_top_display_character_id_list"] = cands[:3]
                gg["character_face_type_list"] = [3] * len(cands[:3])
                backfilled_blank += 1

    for di in mg.get("gacha_detail_info", []):
        if di.get("gacha_id", "") in orig_free_gids:
            # Clear "今日還剩{0}次" / "本日残り{0}回" so button cleanly shows official Free label with no finite counter
            di["button_sales_text"] = ""

    for btn in mg.get("gacha_button_setting", []):
        btn["buy_limit"] = False
        btn["only_once"] = False
        if lang == "ja" and btn.get("button_text") == "次":
            btn["button_text"] = "回"
        bid = btn.get("button_id") or btn.get("button_setting") or ""
        if bid in orig_free_btn_ids:
            btn["price"] = {"sheet_type": 1, "master_id": "Item_Stone_Free", "amount": 0}

    # 2. Import official JP 4.5-4.23 NPick gachas verbatim in Japanese (regular update; ZERO invention/translation)
    existing_gids = {g.get("gacha_group_id") for g in mg.get("gacha_group", [])}
    main_set = set(all_main_ids)
    supp_set = set(all_supp_ids)
    # Order ascending chronologically (latest 4.23 Flamel highest order so newest banners appear first)
    base_order = 10440
    for idx, (bnum, ggid, jp_name, tab_name, pickups, medal_id, start_dt) in enumerate(JP_45_TO_51_OFFICIAL_GACHAS):
        if ggid in existing_gids:
            continue
        banner_id = f"gch_NPick{bnum:05d}"
        gid = f"{ggid}_01"
        ft_id = f"First_{gid}"
        intro_list = [
            {"sheet_type": 2, "master_id": cid, "amount": 1}
            for cid in pickups
        ]
        mg["gacha_group"].insert(0, {
            "view_type": 1,
            "gacha_tab_name": tab_name,
            "gacha_group_id": ggid,
            "order": base_order + idx,
            "name": jp_name,
            "description": jp_news_descs.get(ggid, ""),
            "banner_resource_id": banner_id,
            "gacha_type": 1,
            "reset_setting": 0,
            "is_ratio": True,
            "individual_introduction_id_list": intro_list,
            "gacha_top_display_character_id_list": list(pickups),
            "character_face_type_list": [3] * len(pickups),
            "gacha_top_display_image_id": "",
            "character_render_priority_type": "",
            "release_condition": 0,
            "release_condition_value": {"sheet_type": 0, "master_id": "", "amount": 0},
            "start_date": start_dt,
            "end_date": "9999/12/30 23:59:59",
            "period": 0,
            "is_free": False,
            "max_roll_number": 0,
            "bg_resource_id": "",
            "select_limit": 0,
            "select_pick_button_color_type": 0,
            "select_reset_limit": 0,
            "is_display_character_introduction_button": True,
        })
        mg["gacha_group_setting"].insert(0, {
            "gacha_group_id": ggid,
            "appear_number": 1,
            "gacha_id": gid,
            "change_type": 1,
            "is_loop": True,
        })
        mg["gacha_base_info"].insert(0, {
            "gacha_id": gid,
            "main_visual_resource_id": banner_id,
            "first_table_id": ft_id,
        })
        for btn_name, b_order, m_amt in (
            ("有償魔宝石_1日1回割引_1回引く", 1000, 1),
            ("有償_10連_1500", 900, 10),
            ("無償魔宝石_1回引く", 100, 1),
            ("無償魔宝石_10回引く", 10, 10),
        ):
            mg["gacha_detail_info"].insert(0, {
                "gacha_id": gid,
                "button_setting": btn_name,
                "button_sales_text": "",
                "order": b_order,
                "bonus_reward": [{"sheet_type": 1, "master_id": medal_id, "amount": m_amt}],
            })
        for cid in pickups:
            mg["first_basic_table"].append({
                "gacha_type": 1,
                "resource_id": "",
                "sheet_type": 2,
                "name": char_names_jp.get(cid, cid),
                "is_pickup": True,
                "reward_item_id": cid,
                "count": 1,
                "is_reset_table": False,
                "first_table_id": ft_id,
            })
        for sec_id in (
            "Second_Other_Premium_SSR_MAIN",
            "Second_Other_Premium_SSR_SUPPORT",
            "Second_Other_Premium_SR_MAIN",
            "Second_Other_Premium_SR_SUPPORT",
            "Second_Other_Premium_R_MAIN",
            "Second_Other_Premium_R_SUPPORT",
        ):
            mg["first_basic_table"].append({
                "gacha_type": 1,
                "resource_id": "",
                "sheet_type": 3,
                "name": "",
                "is_pickup": False,
                "reward_item_id": sec_id,
                "count": 1,
                "is_reset_table": False,
                "first_table_id": ft_id,
            })

    # 3. Synthesize missing first_select_pick_table & providing_ratio_display_parts
    dp_list = mg.setdefault("providing_ratio_display_parts", [])
    fsp_list = mg.setdefault("first_select_pick_table", [])
    existing_dp_fts = {x.get("first_table_id", "") for x in dp_list if x.get("first_table_id")}
    existing_sp_dp_pairs = {}
    for x in dp_list:
        ft_x = x.get("first_table_id", "")
        lt_x = x.get("LotteryType", "")
        rt_x = safe_int(x.get("rarity_type"), 0)
        if ft_x and lt_x and rt_x > 0:
            existing_sp_dp_pairs.setdefault(ft_x, set()).add((lt_x, rt_x))
    existing_fsp_fts = {x.get("first_table_id", "") for x in fsp_list if x.get("first_table_id")}
    gid_to_group = {gs.get("gacha_id", ""): gs.get("gacha_group_id", "") for gs in mg.get("gacha_group_setting", [])}
    gtype_by_group = {gg.get("gacha_group_id", ""): gg.get("gacha_type", 1) for gg in mg.get("gacha_group", [])}
    select_limit_by_group = {
        gg.get("gacha_group_id", ""): int(gg.get("select_limit", 0) or 0)
        for gg in mg.get("gacha_group", [])
    }

    # Global fallback counts for split
    glob_ssr_m = sum(1 for c in all_main_ids)
    glob_ssr_s = sum(1 for c in all_supp_ids)

    synthesized_dp = 0
    synthesized_fsp = 0
    seen_ft = set()
    for bi in mg.get("gacha_base_info", []):
        ft = bi.get("first_table_id", "")
        gid = bi.get("gacha_id", "")
        if not ft or ft in seen_ft:
            continue
        seen_ft.add(ft)
        ggid = gid_to_group.get(gid, "")
        gtype = gtype_by_group.get(ggid, 1)

        if gtype == 3:
            sel_lim = select_limit_by_group.get(ggid, 2)
            if ft not in existing_fsp_fts:
                ltypes = (4, 5) if sel_lim == 1 else (1, 2, 3)
                for lt in ltypes:
                    for sec_id in (
                        "Second_Select_Pick_Default_SSR_MAIN",
                        "Second_Select_Pick_Default_SSR_SUPPORT",
                        "Second_Select_Pick_Default_SR_MAIN",
                        "Second_Select_Pick_Default_SR_SUPPORT",
                        "Second_Select_Pick_Default_R_MAIN",
                        "Second_Select_Pick_Default_R_SUPPORT",
                    ):
                        fsp_list.append({
                            "gacha_type": 3,
                            "first_table_id": ft,
                            "lottery_type": lt,
                            "sheet_type": 3,
                            "reward_item_id": sec_id,
                            "count": 1,
                        })
                existing_fsp_fts.add(ft)
                synthesized_fsp += 1

            if sel_lim == 1:
                sp_templates = (
                    ("Main", "2.70000", "1.30000"),
                    ("Support", "1.30000", "2.70000"),
                )
            else:
                sp_templates = (
                    ("MainSupport", "2.00000", "2.00000"),
                    ("MainMain", "3.20000", "0.80000"),
                    ("SupportSupport", "0.80000", "3.20000"),
                )
            got_pairs = existing_sp_dp_pairs.setdefault(ft, set())
            added_any_sp_dp = False
            for lt_name, ssr_m, ssr_s in sp_templates:
                for rar, m_r, s_r in (
                    (4, ssr_m, ssr_s),
                    (3, "11.00000", "11.00000"),
                    (2, "37.00000", "37.00000"),
                ):
                    if (lt_name, rar) in got_pairs:
                        continue
                    dp_list.append({
                        "gacha_type": 3,
                        "first_table_id": ft,
                        "LotteryType": lt_name,
                        "rarity_type": rar,
                        "gacha_display_type": 1,
                        "main_providing_ratio": m_r,
                        "support_providing_ratio": s_r,
                        "equipment_providing_ratio": "0.00000",
                        "item_providing_ratio": "0.00000",
                    })
                    got_pairs.add((lt_name, rar))
                    added_any_sp_dp = True
            if added_any_sp_dp:
                synthesized_dp += 1
            continue

        if ft in existing_dp_fts:
            continue

        # If we have an exact captured ratio JSON for this first_table_id, sum its exact rates!
        cap = ratios_bundle.get(ft) or ratios_bundle.get(ft[6:] if ft.startswith("First_") else ft)
        if cap and cap.get("items"):
            # Group captured providing_ratio by (rarity, is_main)
            sums = {4: [0.0, 0.0], 3: [0.0, 0.0], 2: [0.0, 0.0]}
            for it in cap["items"]:
                mid = (it.get("item_format") or {}).get("master_id", "")
                try:
                    rv = float(it.get("providing_ratio", "0"))
                except Exception:
                    rv = 0.0
                pt = int(it.get("gacha_display_parts_type", 31) or 31)
                rar = 4 if 31 <= pt <= 44 else (3 if 21 <= pt <= 24 else 2)
                idx_ms = 0 if mid in main_set else 1
                sums[rar][idx_ms] += rv
            for rar in (4, 3, 2):
                if sums[rar][0] > 0 or sums[rar][1] > 0:
                    dp_list.append({
                        "gacha_type": gtype,
                        "first_table_id": ft,
                        "rarity_type": rar,
                        "gacha_display_type": 1,
                        "main_providing_ratio": f"{sums[rar][0]:.5f}",
                        "support_providing_ratio": f"{sums[rar][1]:.5f}",
                        "equipment_providing_ratio": "0.00000",
                        "item_providing_ratio": "0.00000",
                    })
            synthesized_dp += 1
            continue

        # Derive providing_ratio_display_parts directly from the unified gacha_rate_profiles (0.00000% drift vs runtime detail/roll)
        rp_ggid = (first_table_to_group or {}).get(ft) or ggid
        rp = (gacha_rate_profiles or {}).get(rp_ggid) or (gacha_rate_profiles or {}).get(ggid)
        if rp:
            ssr_m = round(sum(w for c, w in (rp.get("pu_weights") or {}).items() if c in main_set) + rp.get("non_pu_ssr_m", 0.0), 5)
            ssr_s = round(sum(w for c, w in (rp.get("pu_weights") or {}).items() if c in supp_set) + rp.get("non_pu_ssr_s", 0.0), 5)
            sr_m = round(rp.get("sr_m", 0.0), 5)
            sr_s = round(rp.get("sr_s", 0.0), 5)
            r_m = round(rp.get("r_m", 0.0), 5)
            r_s = round(rp.get("r_s", 0.0), 5)
            for rar, m_pct, s_pct in ((4, ssr_m, ssr_s), (3, sr_m, sr_s), (2, r_m, r_s)):
                if m_pct > 0 or s_pct > 0:
                    dp_list.append({
                        "gacha_type": gtype,
                        "first_table_id": ft,
                        "rarity_type": rar,
                        "gacha_display_type": 1,
                        "main_providing_ratio": f"{m_pct:.5f}",
                        "support_providing_ratio": f"{s_pct:.5f}",
                        "equipment_providing_ratio": "0.00000",
                        "item_providing_ratio": "0.00000",
                    })
            synthesized_dp += 1
            continue

        # Fallback if no rate_profile (official 4.0% SSR / 22.0% SR / 74.0% R; 100.0% SSR for SSR-only)
        pool = gacha_pools.get(ggid, {})
        is_ssr_only_pool = bool(pool.get("ssr")) and not pool.get("sr") and not pool.get("r")
        tier_specs = ((4, 100.0, "ssr"),) if is_ssr_only_pool else ((4, 4.0, "ssr"), (3, 22.0, "sr"), (2, 74.0, "r"))
        for rar, tot_pct, pkey in tier_specs:
            plist = pool.get(pkey) or []
            n_m = sum(1 for c in plist if c in main_set)
            n_s = sum(1 for c in plist if c in supp_set)
            if n_m + n_s == 0:
                n_m, n_s = max(1, glob_ssr_m), max(1, glob_ssr_s)
            m_pct = round(tot_pct * (n_m / (n_m + n_s)), 5)
            s_pct = round(tot_pct - m_pct, 5)
            dp_list.append({
                "gacha_type": gtype,
                "first_table_id": ft,
                "rarity_type": rar,
                "gacha_display_type": 1,
                "main_providing_ratio": f"{m_pct:.5f}",
                "support_providing_ratio": f"{s_pct:.5f}",
                "equipment_providing_ratio": "0.00000",
                "item_providing_ratio": "0.00000",
            })
        synthesized_dp += 1

    # 4. Hard build-time invariant assertions across ALL gacha groups (zero blank pages / missing assets / missing items / missing tables)
    active_ggids = set()
    for gg in mg.get("gacha_group", []):
        ggid = gg.get("gacha_group_id", "")
        active_ggids.add(ggid)
        disp_img = (gg.get("gacha_top_display_image_id") or "").strip()
        disp_chars = gg.get("gacha_top_display_character_id_list") or []
        assert disp_img or len(disp_chars) > 0, f"[Gacha Invariant] Blank gacha page detected: {ggid} ({gg.get('name')})"
        for cid in disp_chars:
            assert cid in playable_set, f"[Gacha Invariant] Unknown display char {cid} in {ggid}"
        if fileinfo_paths:
            bid = (gg.get("banner_resource_id") or "").strip()
            if bid:
                bp = f"ui/gacha/banner/{bid.lower()}.png"
                assert bp in fileinfo_paths, f"[Gacha Invariant] Missing banner asset {bp} for {ggid}"
            if disp_img:
                # Some top display images live under ui/gacha/mainvisual/ or ui/gacha/banner/
                p1 = f"ui/gacha/mainvisual/{disp_img.lower()}.png"
                p2 = f"ui/gacha/banner/{disp_img.lower()}.png"
                p3 = f"ui/gacha/top/{disp_img.lower()}.png"
                assert (p1 in fileinfo_paths or p2 in fileinfo_paths or p3 in fileinfo_paths), \
                    f"[Gacha Invariant] Missing top display image {disp_img} for {ggid}"
            bg_id = (gg.get("bg_resource_id") or "").strip()
            if bg_id:
                bgl = bg_id.lower()
                assert (
                    f"ui/gacha/bg/{bgl}.png" in fileinfo_paths
                    or f"adv/bg/{bgl}.png" in fileinfo_paths
                    or f"ui/bg/{bgl}.png" in fileinfo_paths
                    or any(bgl in fp for fp in fileinfo_paths if fp.endswith(".png"))
                ), f"[Gacha Invariant] Missing gacha bg asset {bg_id} for {ggid}"

    # Verify every active gacha's first_table_id exists in first_basic_table or first_select_pick_table,
    # and every SelectPick (gacha_type==3) has required LotteryType display parts.
    active_gids = {gs["gacha_id"] for gs in mg.get("gacha_group_setting", []) if gs.get("gacha_group_id") in active_ggids}
    all_fbt_fts = {x.get("first_table_id", "") for x in mg.get("first_basic_table", []) if x.get("first_table_id")}
    all_fsp_fts = {x.get("first_table_id", "") for x in mg.get("first_select_pick_table", []) if x.get("first_table_id")}
    sp_dp_ltypes_by_ft = {}
    for dp in dp_list:
        ft_dp = dp.get("first_table_id", "")
        float(dp.get("main_providing_ratio", "0"))
        float(dp.get("support_providing_ratio", "0"))
        if dp.get("LotteryType"):
            sp_dp_ltypes_by_ft.setdefault(ft_dp, set()).add(dp["LotteryType"])
    for bi in mg.get("gacha_base_info", []):
        gid = bi.get("gacha_id", "")
        if gid not in active_gids:
            continue
        ft = bi.get("first_table_id", "")
        ggid = gid_to_group.get(gid, "")
        gtype = gtype_by_group.get(ggid, 1)
        assert ft in all_fbt_fts or ft in all_fsp_fts, f"[Gacha Invariant] Missing first_table_id {ft} ({ggid}) in fbt/fsp"
        if gtype == 3:
            assert ft in all_fsp_fts, f"[Gacha Invariant] SelectPick {ft} ({ggid}) missing from first_select_pick_table"
            req_lt = {"Main", "Support"} if select_limit_by_group.get(ggid, 2) == 1 else {"MainSupport", "MainMain", "SupportSupport"}
            got_lt = sp_dp_ltypes_by_ft.get(ft, set())
            assert req_lt.issubset(got_lt), f"[Gacha Invariant] SelectPick {ft} ({ggid}) missing LotteryTypes {req_lt - got_lt}"

    # Verify every active gacha's button cost items exist in ItemList.csv,
    # every SelectPick has select_reset_limit == 999, and all originally free banners are zero-cost unlimited.
    assert len(orig_free_ggids) == 29, f"[Gacha Invariant] Expected 29 top free gachas, got {len(orig_free_ggids)}"
    for gg in mg.get("gacha_group", []):
        ggid = gg.get("gacha_group_id", "")
        if safe_int(gg.get("gacha_type"), 1) == 3:
            assert gg.get("select_reset_limit") == 999, f"[Gacha Invariant] SelectPick {ggid} select_reset_limit={gg.get('select_reset_limit')}"
        if ggid in orig_free_ggids:
            assert gg.get("is_free") is False and gg.get("max_roll_number") == 0, (
                f"[Gacha Invariant] Free gacha {ggid} not converted to unlimited: is_free={gg.get('is_free')} max={gg.get('max_roll_number')}"
            )
    for di in mg.get("gacha_detail_info", []):
        if di.get("gacha_id", "") in orig_free_gids:
            assert di.get("button_sales_text") == "", f"[Gacha Invariant] Free gacha detail {di.get('gacha_id')} retained sales text"
    for btn in mg.get("gacha_button_setting", []):
        if lang == "ja":
            assert btn.get("button_text") != "次", f"[Gacha Invariant] JP button {btn.get('button_id')} retained Chinese unit '次'"
        bid = btn.get("button_id") or btn.get("button_setting") or ""
        if bid in orig_free_btn_ids:
            pr = btn.get("price") or {}
            assert pr.get("master_id") == "Item_Stone_Free" and safe_int(pr.get("amount"), -1) == 0, (
                f"[Gacha Invariant] Free gacha button {bid} price={pr}"
            )
    if valid_item_ids:
        used_btns = {di["button_setting"] for di in mg.get("gacha_detail_info", []) if di.get("gacha_id") in active_gids}
        for btn in mg.get("gacha_button_setting", []):
            bid = btn.get("button_id") or btn.get("button_setting") or ""
            if bid not in used_btns:
                continue
            ci = btn.get("price")
            if isinstance(ci, dict) and ci.get("sheet_type") == 1 and ci.get("master_id"):
                mid = ci["master_id"]
                assert mid in valid_item_ids, f"[Gacha Invariant] Missing cost item {mid} for button {bid}"

    # 5. Merge JP 5.1.0 official Reward/*.csv into master_reward so JP 4.4-5.1 events
    #    (e.g. Eve_Story_115) & Legeroku BoardGame_2026_10 totalpoint rewards never throw NRE.
    added_rl = added_dec = added_rnd = added_disp = 0
    if jp_reward_csvs:
        mr = data["result"].setdefault("master_reward", {})
        rl_list = mr.setdefault("reward_list", [])
        dec_list = mr.setdefault("decision_reward_table", [])
        rnd_list = mr.setdefault("random_reward_table", [])
        disp_list = mr.setdefault("display_reward_table", [])

        seen_rl = {
            (x.get("reward_id", ""), int(x.get("reward_type", 0) or 0), x.get("reward_table_id", ""))
            for x in rl_list
        }
        for r in jp_reward_csvs["reward_list"]:
            rid = (r.get("RewardId") or "").strip()
            rtid = (r.get("RewardTableId") or "").strip()
            rtype = safe_int(r.get("RewardType"), 1)
            if not rid or not rtid:
                continue
            k = (rid, rtype, rtid)
            if k not in seen_rl:
                seen_rl.add(k)
                rl_list.append({"reward_id": rid, "reward_type": rtype, "reward_table_id": rtid})
                added_rl += 1

        seen_dec_ids = {x.get("reward_id", "") for x in dec_list if x.get("reward_id")}
        for r in jp_reward_csvs["decision"]:
            rtid = (r.get("RewardTableId") or "").strip()
            mid = (r.get("RewardItemId") or "").strip()
            if not rtid or not mid or rtid in seen_dec_ids:
                continue
            act = (r.get("ActivateDateTime") or "").strip() or None
            dec_list.append({
                "reward_id": rtid,
                "reward": {
                    "sheet_type": safe_int(r.get("SheetType"), 1),
                    "master_id": mid,
                    "amount": safe_int(r.get("Count"), 1),
                    "activate": act,
                },
            })
            added_dec += 1

        seen_rnd_ids = {x.get("reward_id", "") for x in rnd_list if x.get("reward_id")}
        for r in jp_reward_csvs["random"]:
            rtid = (r.get("RewardTableId") or "").strip()
            mid = (r.get("RewardItemId") or "").strip()
            if not rtid or not mid or rtid in seen_rnd_ids:
                continue
            act = (r.get("ActivateDateTime") or "").strip() or None
            rnd_list.append({
                "reward_id": rtid,
                "reward": {
                    "sheet_type": safe_int(r.get("SheetType"), 1),
                    "master_id": mid,
                    "amount": safe_int(r.get("Count"), 1),
                    "activate": act,
                },
            })
            added_rnd += 1

        seen_disp_ids = {x.get("reward_id", "") for x in disp_list if x.get("reward_id")}
        for r in jp_reward_csvs["display"]:
            rtid = (r.get("RewardTableId") or "").strip()
            mid = (r.get("RewardItemId") or "").strip()
            if not rtid or not mid or rtid in seen_disp_ids:
                continue
            act = (r.get("ActivateDateTime") or "").strip() or None
            disp_list.append({
                "reward_id": rtid,
                "reward": {
                    "sheet_type": safe_int(r.get("SheetType"), 1),
                    "master_id": mid,
                    "amount": safe_int(r.get("Count"), 0),
                    "activate": act,
                },
            })
            added_disp += 1

        # Hard invariants for JP 4.4-5.1 event & Legeroku reward completeness (Bug #3 & #8)
        rl_tables_by_id = {}
        for x in rl_list:
            rl_tables_by_id.setdefault(x.get("reward_id", ""), []).append(x.get("reward_table_id", ""))
        all_dec_ids = {x.get("reward_id", "") for x in dec_list}
        for i in range(1, 6):
            bg_rid = f"Reward_BoardGame_027_Totalpoint_{i:03d}"
            tids = rl_tables_by_id.get(bg_rid, [])
            assert tids and all(t in all_dec_ids for t in tids), f"[Reward Invariant] Missing {bg_rid} -> {tids}"
        ev115_ids = [rid for rid in rl_tables_by_id if rid.startswith("Reward_Event_Story_115_")]
        assert len(ev115_ids) >= 50, f"[Reward Invariant] Missing Reward_Event_Story_115_* ({len(ev115_ids)})"

    # 6. Hard language-purity assertions for JP-banner gachas in ja & fixed EN titles
    if lang == "ja" and jp_gacha_ctx:
        jp_banner_set = jp_gacha_ctx["jp_banner_set"]
        all_jp_banner_ggids = {
            gg.get("gacha_group_id", "")
            for gg in mg.get("gacha_group", [])
            if f"ui/gacha/banner/{(gg.get('banner_resource_id') or '').strip().lower()}.png" in jp_banner_set
        }
        assert len(all_jp_banner_ggids) >= 850, f"[JP Gacha Invariant] Expected >=850 JP-banner gachas, got {len(all_jp_banner_ggids)}"
        for gg in mg.get("gacha_group", []):
            ggid = gg.get("gacha_group_id", "")
            if ggid not in all_jp_banner_ggids:
                continue
            for fld in ("name", "description"):
                val = (gg.get(fld) or "").strip()
                assert val, f"[JP Gacha Invariant] Empty {fld} on JP-banner gacha {ggid}"
                m_bad = _TW_ONLY_RE.search(val)
                assert not m_bad, f"[JP Gacha Invariant] TW char {m_bad.group(0)!r} leaked into {ggid}.{fld}={val!r}"
            if not ggid.startswith("Sp"):
                assert "無料券" not in gg["name"] and "キャンペーン" not in gg["name"] and "1日1回10連無料" not in gg["name"], (
                    f"[JP Gacha Invariant] Suspicious non-Sp banner title {ggid}: {gg['name']!r}"
                )
        gs_map_chk = {s.get("gacha_id", ""): s.get("gacha_group_id", "") for s in mg.get("gacha_group_setting", [])}
        for di in mg.get("gacha_detail_info", []):
            ggid = gs_map_chk.get(di.get("gacha_id", ""), "")
            if ggid not in all_jp_banner_ggids:
                continue
            st = (di.get("button_sales_text") or "").strip()
            m_bad = _TW_ONLY_RE.search(st)
            assert not m_bad, f"[JP Gacha Invariant] TW button_sales_text {st!r} leaked into {ggid}"
    elif lang == "en":
        gg_en_map = {gg.get("gacha_group_id", ""): gg.get("name", "") for gg in mg.get("gacha_group", [])}
        assert gg_en_map.get("NPick00070") == "Yin & Yang Cheering Squad Gacha", f"EN NPick00070 name={gg_en_map.get('NPick00070')!r}"
        assert gg_en_map.get("NPick00071") == "The Great Grand Wizard Gacha", f"EN NPick00071 name={gg_en_map.get('NPick00071')!r}"

    print(
        f"  [master_load/{lang}] groups={len(mg['gacha_group'])}, "
        f"jp_localized={jp_loc_cnt} (sales={jp_sales_cnt}), "
        f"backfilled_blank={backfilled_blank}, synthesized_fsp={synthesized_fsp}, "
        f"synthesized_display_parts={synthesized_dp}, "
        f"merged_rewards=+{added_rl}/+{added_dec}/+{added_rnd}/+{added_disp} (invariants PASS)"
    )
    return data


def build_announcements(src_path, lang):
    if not os.path.exists(src_path):
        return {"result": {"announce_list": {"announce_parts_list": [], "announce_banner_list": [], "announce_visual_list": []}}}
    data = json.load(open(src_path, "r", encoding="utf-8"))
    parts = data.get("result", {}).get("announce_list", {}).get("announce_parts_list", [])
    for p in parts:
        p["publish_end_at"] = FOREVER_UNIX
        p["read_flag"] = True  # default no red dots!
        u = p.get("url", "")
        if "cloudfront.net/" in u or "notification.legend-clover.net/" in u:
            # Rewrite to placeholder replaced at runtime by server base URL
            host_and_path = u.split("https://", 1)[-1]
            p["url"] = "{{BASE_URL}}/notification/" + lang + "/" + host_and_path
    return data


def build_gacha_index(
    zf,
    tw_mzip,
    en_mzip,
    ml_by_lang,
    gacha_pools,
    char_versions,
    char_by_id,
    jp_items_csv,
    pool_ver_by_gg=None,
):
    """Auto-derive trilingual + exact-version gacha finder index (gacha_index.json) from official data."""
    # 1. Load official trilingual character names (prefer generated master_*.zip, fallback to archive zips)
    def _load_char_names(gen_path, fallback_zf_or_path):
        out = {}
        if os.path.exists(gen_path):
            with zipfile.ZipFile(gen_path, "r") as z:
                for r in read_csv_dicts(z, "Character/Character.csv"):
                    cid = (r.get("CharacterID") or "").strip()
                    nm = (r.get("CharacterName") or "").strip()
                    if cid and nm:
                        out[cid] = nm
            return out
        if isinstance(fallback_zf_or_path, zipfile.ZipFile):
            for r in read_csv_dicts(fallback_zf_or_path, "Character/Character.csv"):
                cid = (r.get("CharacterID") or "").strip()
                nm = (r.get("CharacterName") or "").strip()
                if cid and nm:
                    out[cid] = nm
        elif fallback_zf_or_path and os.path.exists(fallback_zf_or_path):
            with zipfile.ZipFile(fallback_zf_or_path, "r") as z:
                for r in read_csv_dicts(z, "Character/Character.csv"):
                    cid = (r.get("CharacterID") or "").strip()
                    nm = (r.get("CharacterName") or "").strip()
                    if cid and nm:
                        out[cid] = nm
        return out

    gen_mdir = str(REPO / "generated" / "master")
    cn_ja = _load_char_names(os.path.join(gen_mdir, "master_ja.zip"), zf)
    cn_tw = _load_char_names(os.path.join(gen_mdir, "master_zh_tw.zip"), tw_mzip)
    cn_en = _load_char_names(os.path.join(gen_mdir, "master_en.zip"), en_mzip)

    # 2. Inspect original raw TW master_load_master_data for true is_free flags & shared pool versions
    raw_tw = json.load(open(TW_MASTER_LOAD, "r", encoding="utf-8"))
    raw_mg = raw_tw["result"]["master_gacha"]
    raw_orig_free = {
        (gg.get("gacha_group_id") or "").strip()
        for gg in raw_mg.get("gacha_group", [])
        if gg.get("is_free") and gg.get("gacha_group_id")
    }
    playable_char_set = set(char_by_id.keys())
    if pool_ver_by_gg is None:
        pool_ver_by_gg = derive_gacha_pool_versions(raw_mg, tw_mzip, jp_items_csv, char_versions, playable_char_set)

    # 3. Collect trilingual gacha_group maps from built master_load_*.json
    gg_ja_map = {(g.get("gacha_group_id") or "").strip(): g for g in ml_by_lang["ja"]["result"]["master_gacha"].get("gacha_group", [])}
    gg_tw_map = {(g.get("gacha_group_id") or "").strip(): g for g in ml_by_lang["zh-TW"]["result"]["master_gacha"].get("gacha_group", [])}
    gg_en_map = {(g.get("gacha_group_id") or "").strip(): g for g in ml_by_lang["en"]["result"]["master_gacha"].get("gacha_group", [])}

    built_mg = ml_by_lang["zh-TW"]["result"]["master_gacha"]
    built_gid_to_gg = {
        (gs.get("gacha_id") or "").strip(): (gs.get("gacha_group_id") or "").strip()
        for gs in built_mg.get("gacha_group_setting", [])
        if gs.get("gacha_id") and gs.get("gacha_group_id")
    }
    built_btn_price = {}
    for btn in built_mg.get("gacha_button_setting", []):
        bid = (btn.get("button_id") or btn.get("button_setting") or "").strip()
        pr = btn.get("price") or {}
        if bid:
            built_btn_price[bid] = ((pr.get("master_id") or "").strip(), safe_int(pr.get("amount"), 0))
    gg_btn_prices = {}
    for di in built_mg.get("gacha_detail_info", []):
        gid = (di.get("gacha_id") or "").strip()
        ggid = built_gid_to_gg.get(gid, "")
        bset = (di.get("button_setting") or "").strip()
        if ggid and bset in built_btn_price:
            gg_btn_prices.setdefault(ggid, []).append(built_btn_price[bset])

    def _fmt_ver(vt):
        return f"{vt[0]}.{vt[1]}.{vt[2]}"

    ver_counts = {}
    used_chars = set()
    pools_out = []
    for gg in built_mg.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        if not ggid or ggid == "Other_Tutorial1":
            continue
        sd_norm = _norm_gacha_date(gg.get("start_date") or "")
        if sd_norm >= "2100-01-01":
            continue

        cids = []
        seen_c = set()
        for src_list in (
            (gacha_pools.get(ggid) or {}).get("pickups") or [],
            gg.get("gacha_top_display_character_id_list") or [],
            [(x.get("master_id") or "").strip() for x in (gg.get("individual_introduction_id_list") or [])],
        ):
            for cid in src_list:
                if cid and cid in playable_char_set and cid not in seen_c:
                    seen_c.add(cid)
                    cids.append(cid)
        if not cids:
            for cid in ((gacha_pools.get(ggid) or {}).get("ssr") or [])[:3]:
                if cid and cid in playable_char_set and cid not in seen_c:
                    seen_c.add(cid)
                    cids.append(cid)

        gtype = safe_int(gg.get("gacha_type"), 1)
        prices = gg_btn_prices.get(ggid, [])
        all_zero_stone = bool(prices) and all(m == "Item_Stone_Free" and a == 0 for m, a in prices)
        ggid_l = ggid.lower()
        if ggid in ("Other_Normal", "Other_Normal1", "Other_Premium1"):
            cat = "other"
        elif ggid in raw_orig_free or all_zero_stone or "free" in ggid_l:
            cat = "free"
        elif gtype == 3:
            cat = "select"
        elif "step" in ggid_l:
            cat = "step"
        elif "ticket" in ggid_l:
            cat = "ticket"
        elif ggid.startswith(("NPick", "FNPick", "HNPick")):
            cat = "npick"
        elif ggid.startswith(("Pick", "Comeback_Pick")):
            cat = "pick"
        else:
            cat = "sp"

        vt = pool_ver_by_gg.get(ggid, (1, 0, 0))
        v_str = _fmt_ver(vt)
        v_num = vt[0] * 10000 + vt[1] * 100 + vt[2]
        ver_counts[v_str] = (v_num, ver_counts.get(v_str, (v_num, 0))[1] + 1)
        for c in cids:
            used_chars.add(c)

        n_ja = ((gg_ja_map.get(ggid) or {}).get("name") or "").strip()
        n_tw = ((gg_tw_map.get(ggid) or {}).get("name") or "").strip()
        n_en = ((gg_en_map.get(ggid) or {}).get("name") or "").strip()
        fallback_nm = n_tw or n_ja or n_en or ggid
        pools_out.append({
            "id": ggid,
            "order": safe_int(gg.get("order"), 0),
            "start_date": sd_norm[:10],
            "version": v_str,
            "ver_num": v_num,
            "major": vt[0],
            "cat": cat,
            "name_ja": n_ja or fallback_nm,
            "name_tw": n_tw or fallback_nm,
            "name_en": n_en or fallback_nm,
            "char_ids": cids,
        })

    # Keep canonical default order descending
    pools_out.sort(key=lambda x: (-x["order"], x["id"]))

    chars_out = {}
    for cid in sorted(used_chars):
        ja = cn_ja.get(cid) or cid
        tw = cn_tw.get(cid) or ja
        en = cn_en.get(cid) or ja
        chars_out[cid] = {"ja": ja, "tw": tw, "en": en}

    versions_out = [
        {"v": v_str, "c": cnt}
        for v_str, (_vnum, cnt) in sorted(ver_counts.items(), key=lambda kv: -kv[1][0])
    ]

    # Hard build-time assertions
    assert len(pools_out) >= 970, f"[GachaIndex] Expected >=970 active pools, got {len(pools_out)}"
    cat_counts = {}
    for p in pools_out:
        cat_counts[p["cat"]] = cat_counts.get(p["cat"], 0) + 1
        assert p["version"] and 1 <= p["major"] <= 4 and p["ver_num"] >= 10000, f"[GachaIndex] Bad version on {p['id']}: {p['version']}"
        assert p["name_ja"] and p["name_tw"] and p["name_en"], f"[GachaIndex] Missing trilingual name on {p['id']}"
        assert len(p["char_ids"]) >= 1, f"[GachaIndex] Missing char_ids on {p['id']}"
    for req_cat in ("free", "npick", "select", "pick", "step", "ticket", "sp", "other"):
        assert cat_counts.get(req_cat, 0) > 0, f"[GachaIndex] Empty category {req_cat}: {cat_counts}"
    v120 = [p["id"] for p in pools_out if p["version"] == "1.2.0"]
    v430 = [p["id"] for p in pools_out if p["version"] == "4.3.0"]
    v423 = [p["id"] for p in pools_out if p["version"] == "4.23.0"]
    assert "NPick00003" in v120 and len(v120) >= 3, f"[GachaIndex] Expected NPick00003 + Pick00001.. in v1.2.0, got {v120}"
    assert "NPick00230" in v430 and "SelectPick_Wisdom_4_3_0" in v430, f"[GachaIndex] Bad v4.3.0 set: {v430}"
    assert "NPick00297" in v423, f"[GachaIndex] Expected NPick00297 in v4.23.0, got {v423}"
    real_tw_names = sum(1 for cid, v in chars_out.items() if v["tw"] != cid and v["ja"] != cid and v["en"] != cid)
    assert real_tw_names >= 300, f"[GachaIndex] CharacterName extraction failed: only {real_tw_names}/{len(chars_out)} real names"
    print(
        f"Gacha index: pools={len(pools_out)}, chars={len(chars_out)}, versions={len(versions_out)}, "
        f"cats={cat_counts}, v1.2.0={len(v120)}, v4.3.0={len(v430)}, v4.23.0={len(v423)}"
    )
    return {
        "chars": chars_out,
        "versions": versions_out,
        "pools": pools_out,
    }


def _classify_editor_item(cat: int, mid: int, iid: str, is_stack: bool):
    """Map official ItemList.csv (ItemCategory, ItemMiddleType) into player-friendly stackable editor groups."""
    if iid == "Item_Stone_Paid":
        return None  # Paid stones are permanently locked at offline cap
    if cat == 6:
        return "currency"
    if cat == 5:
        return "currency"
    if cat in (10, 11, 12):
        return "ticket" if is_stack or iid.startswith(("Item_Ticket_", "Item_SelectTicket_", "Item_Gacha_Medal_", "Item_Eventticket_")) else None
    if cat == 1:
        if mid in (1, 2, 9, 10, 11, 12, 13, 15):
            return "enhance"
        if mid in (4, 5, 6, 7):
            return "board_book"
        if mid == 8:
            return "enchant"
        if mid in (3, 14):
            return "favor_engage"
        return "enhance"
    if cat == 3:
        return "fragment"
    if cat in (4, 20):
        return "other"
    if cat == 7 and is_stack:
        return "other"
    return None


def build_editor_catalog(
    zf,
    tw_mzip,
    en_mzip,
    all_main_ids,
    all_supp_ids,
    char_by_id,
    char_versions,
    engaged_set,
    rel_contents,
    jp_items_csv,
    frag_by_char,
):
    """Auto-derive authoritative trilingual catalog for the foolproof Save Progress Editor."""
    tw_char_names, en_char_names = {}, {}
    tw_mq_names, en_mq_names = {}, {}
    tw_rel_names, en_rel_names = {}, {}
    tw_item_names, en_item_names = {}, {}

    for mzip_path, c_map, mq_map, rel_map, it_map in (
        (tw_mzip, tw_char_names, tw_mq_names, tw_rel_names, tw_item_names),
        (en_mzip, en_char_names, en_mq_names, en_rel_names, en_item_names),
    ):
        if not mzip_path or not os.path.exists(mzip_path):
            continue
        with zipfile.ZipFile(mzip_path, "r") as zloc:
            for r in read_csv_dicts(zloc, "Character/Character.csv"):
                cid = (r.get("CharacterID") or "").strip()
                nm = (r.get("CharacterName") or "").strip()
                if cid and nm:
                    c_map[cid] = nm
            for r in read_csv_dicts(zloc, "Quest/MainQuest.csv"):
                qid = (r.get("QuestId") or "").strip()
                nm = (r.get("Name") or "").strip()
                if qid and nm:
                    mq_map[qid] = nm
            for r in read_csv_dicts(zloc, "ReleaseContentsSetting/ReleaseContentsSetting.csv"):
                no = safe_int(r.get("No"), 0)
                nm = (r.get("ContentName") or "").strip()
                if no > 0 and nm:
                    rel_map[no] = nm
            for r in read_csv_dicts(zloc, "Item/ItemList.csv"):
                iid = (r.get("ItemId") or "").strip()
                nm = (r.get("Name") or "").strip()
                if iid and nm:
                    it_map[iid] = nm

    # 1. Playable characters (all 439 Main + Support)
    chars_out = []
    char_names_by_lang = {"ja": {}, "tw": {}, "en": {}}
    for is_supp, id_list in ((False, all_main_ids), (True, all_supp_ids)):
        for cid in id_list:
            cr = char_by_id[cid]
            ja_nm = (cr.get("CharacterName") or cid).strip()
            tw_nm = tw_char_names.get(cid) or ja_nm
            en_nm = en_char_names.get(cid) or ja_nm
            char_names_by_lang["ja"][cid] = ja_nm
            char_names_by_lang["tw"][cid] = tw_nm
            char_names_by_lang["en"][cid] = en_nm
            chars_out.append({
                "id": cid,
                "is_support": is_supp,
                "rarity": safe_int(cr.get("Rarity"), 4),
                "soldier_type": safe_int(cr.get("SoldierType"), 1),
                "ver": char_versions.get(cid, "1.0.0"),
                "engageable": cid in engaged_set,
                "ja": ja_nm,
                "tw": tw_nm,
                "en": en_nm,
            })

    # 2. ReleaseContentsSetting milestones (all 36 official rules)
    rel_by_pc = {}
    release_milestones = []
    for r in rel_contents:
        no = safe_int(r.get("No"), 0)
        uc = safe_int(r.get("UnlockContent"), 0)
        if no <= 0 or uc <= 0:
            continue
        p = safe_int(r.get("PartId"), 0)
        c = safe_int(r.get("ChapterId"), 0)
        s = safe_int(r.get("SectionId"), 0)
        rk = safe_int(r.get("PlayerRank"), 0)
        ja_nm = (r.get("ContentName") or "").strip()
        tw_nm = tw_rel_names.get(no) or ja_nm
        en_nm = en_rel_names.get(no) or ja_nm
        release_milestones.append({
            "no": no,
            "part": p,
            "chapter": c,
            "section": s,
            "rank": rk,
            "unlock": uc,
            "ja": ja_nm,
            "tw": tw_nm,
            "en": en_nm,
        })
        if p > 0 and c > 0:
            rel_by_pc.setdefault((p, c), []).append(no)
    release_milestones.sort(key=lambda x: x["no"])

    # 3. MainQuest chapters (Part 1: 1..152, Part 2: 1..205) with exact NodeId & QuestId
    mq_rows = read_csv_dicts(zf, "Quest/MainQuest.csv")
    by_pc = {}
    for r in mq_rows:
        p_s = (r.get("Part") or "").strip()
        c_s = (r.get("Chapter") or "").strip()
        if not p_s.isdigit() or not c_s.isdigit():
            continue
        p, c = int(p_s), int(c_s)
        sec = safe_int(r.get("Section"), 1)
        qid = (r.get("QuestId") or "").strip()
        nid = (r.get("NodeId") or "").strip()
        ja_nm = (r.get("Name") or qid).strip()
        if qid:
            by_pc.setdefault((p, c), []).append((sec, qid, nid, ja_nm))

    main_chapters = []
    for (p, c) in sorted(by_pc.keys()):
        entries = sorted(by_pc[(p, c)], key=lambda x: (x[0], x[1]))
        qids = [e[1] for e in entries]
        last_qid = entries[-1][1]
        last_nid = entries[-1][2]
        ja_nm = entries[0][3]
        tw_nm = tw_mq_names.get(entries[0][1]) or ja_nm
        en_nm = en_mq_names.get(entries[0][1]) or ja_nm
        main_chapters.append({
            "part": p,
            "chapter": c,
            "node_id": last_nid,
            "quest_ids": qids,
            "ja": ja_nm,
            "tw": tw_nm,
            "en": en_nm,
            "unlock_nos": sorted(rel_by_pc.get((p, c), [])),
        })

    # 4. Official stackable items from ItemList.csv (with character fragment {0} placeholder resolved)
    char_by_frag = {fid: cid for cid, fid in frag_by_char.items()}
    items_out = []
    seen_item = set()
    for r in jp_items_csv:
        iid = (r.get("ItemId") or "").strip()
        if not iid or iid in seen_item:
            continue
        cat = safe_int(r.get("ItemCategory"), 0)
        mid = safe_int(r.get("ItemMiddleType"), 0)
        is_stack = (r.get("IsStack") or "").strip().lower() == "true"
        grp = _classify_editor_item(cat, mid, iid, is_stack)
        if not grp:
            continue
        seen_item.add(iid)
        ja_nm = (r.get("Name") or iid).strip()
        tw_nm = (tw_item_names.get(iid) or ja_nm).strip()
        en_nm = (en_item_names.get(iid) or ja_nm).strip()
        if iid in char_by_frag:
            fcid = char_by_frag[iid]
            if "{0}" in ja_nm:
                ja_nm = ja_nm.replace("{0}", char_names_by_lang["ja"].get(fcid, fcid))
            if "{0}" in tw_nm:
                tw_nm = tw_nm.replace("{0}", char_names_by_lang["tw"].get(fcid, fcid))
            if "{0}" in en_nm:
                en_nm = en_nm.replace("{0}", char_names_by_lang["en"].get(fcid, fcid))
        smax = safe_int(r.get("StackMax"), 9999999)
        if smax <= 0:
            smax = 9999999
        items_out.append({
            "id": iid,
            "cat": cat,
            "mid": mid,
            "group": grp,
            "rarity": safe_int(r.get("Rarity"), 1),
            "max": smax,
            "ja": ja_nm,
            "tw": tw_nm,
            "en": en_nm,
        })

    # Hard build-time assertions
    assert len(chars_out) == 439, f"editor_catalog expected 439 chars, got {len(chars_out)}"
    p1_chaps = [ch for ch in main_chapters if ch["part"] == 1]
    p2_chaps = [ch for ch in main_chapters if ch["part"] == 2]
    assert len(p1_chaps) == 152 and p1_chaps[-1]["node_id"] == "113", f"Unexpected Part 1 chapters: {len(p1_chaps)}"
    assert len(p2_chaps) == 205 and p2_chaps[-1]["node_id"] == "304", f"Unexpected Part 2 chapters: {len(p2_chaps)}"
    assert len(release_milestones) == 36, f"Expected 36 release milestones, got {len(release_milestones)}"
    assert any(it["id"] == "Item_Stone_Free" for it in items_out), "Missing Item_Stone_Free in editor items"
    assert any(it["id"] == "Item_Currency_Gold" for it in items_out), "Missing Item_Currency_Gold in editor items"
    assert not any(it["id"] == "Item_Stone_Paid" for it in items_out), "Item_Stone_Paid must not be editable"
    print(
        f"Editor catalog: chars={len(chars_out)}, chapters={len(main_chapters)} (P1={len(p1_chaps)}, P2={len(p2_chaps)}), "
        f"milestones={len(release_milestones)}, items={len(items_out)}"
    )
    return {
        "chars": chars_out,
        "main_chapters": main_chapters,
        "release_milestones": release_milestones,
        "items": items_out,
    }


def main():
    os.makedirs(OUT_DIR, exist_ok=True)
    zf = zipfile.ZipFile(JP_MASTER_ZIP)

    # 1. Load JP 5.1.0 Characters & InitStatus
    chars = read_csv_dicts(zf, "Character/Character.csv")
    init_rows = read_csv_dicts(zf, "Character/CharacterInitStatus.csv")
    stories = read_csv_dicts(zf, "Character/CharacterStory.csv")
    engages = read_csv_dicts(zf, "Engage/Engage.csv")
    items = read_csv_dicts(zf, "Item/ItemList.csv")
    # Also include TW/Global-exclusive items (tickets/medals merged into master_zh_tw.zip) in full_max_user_data.json
    gen_tw_items_zip = str(REPO / "generated" / "master" / "master_zh_tw.zip")
    if os.path.exists(gen_tw_items_zip):
        seen_item_ids = {r.get("ItemId", "").strip() for r in items if r.get("ItemId")}
        with zipfile.ZipFile(gen_tw_items_zip) as zti:
            for r in read_csv_dicts(zti, "Item/ItemList.csv"):
                iid_tw = (r.get("ItemId") or "").strip()
                cat_tw = (r.get("ItemCategory") or "").strip()
                if iid_tw and iid_tw not in seen_item_ids and cat_tw not in ("2", "16"):
                    items.append(r)
                    seen_item_ids.add(iid_tw)
    bgs = read_csv_dicts(zf, "Item/MyPageMemoryBackgroundList.csv")
    events = read_csv_dicts(zf, "Event/Event.csv")
    master_ranks = read_csv_dicts(zf, "MasterRank/MasterRankIndex.csv")
    master_rank_costs = read_csv_dicts(zf, "MasterRank/MasterRankCost.csv")
    mem_books = read_csv_dicts(zf, "MemoryBook/MemoryBook.csv")
    mem_pages = read_csv_dicts(zf, "MemoryBook/MemoryBookPage.csv")
    mem_nodes = read_csv_dicts(zf, "MemoryBook/MemoryBookNode.csv")
    mem_node_up = read_csv_dicts(zf, "MemoryBook/MemoryBookNodeUpStatus.csv")
    eq_lv_up = read_csv_dicts(zf, "Fusion/EquipmentLevelUp.csv")
    am_lv_up = read_csv_dicts(zf, "Fusion/AmuletLevelUp.csv")
    bg_detail_csv = read_csv_dicts(zf, "BoardGame/BoardGameDetailData.csv")
    bg_event_csv = read_csv_dicts(zf, "BoardGame/BoardGameEventData.csv")
    bg_total_reward_csv = read_csv_dicts(zf, "BoardGame/BoardGameTotalReward.csv")
    jp_reward_csvs = {
        "reward_list": read_csv_dicts(zf, "Reward/RewardList.csv"),
        "decision": read_csv_dicts(zf, "Reward/DecisionRewardTable.csv"),
        "random": read_csv_dicts(zf, "Reward/RandomRewardTable.csv"),
        "display": read_csv_dicts(zf, "Reward/DisplayRewardTable.csv"),
        "box": read_csv_dicts(zf, "Reward/RewardBoxTable.csv"),
    }
    user_rank_lv_csv = read_csv_dicts(zf, "Fusion/UserRankLevelUp.csv")
    char_lv_csv = read_csv_dicts(zf, "Fusion/CharacterLevelUp.csv")
    fav_lv_csv = read_csv_dicts(zf, "Fusion/FavoriteLevelUp.csv")
    mat_list_csv = read_csv_dicts(zf, "Item/MaterialList.csv")
    frag_list_csv = read_csv_dicts(zf, "Item/FragmentList.csv")
    frag_exch_csv = read_csv_dicts(zf, "Fusion/FragmentExchange.csv")
    pack_item_csv = read_csv_dicts(zf, "Item/PackItemList.csv")
    shop_goods_csv = read_csv_dicts(zf, "Shop/GoodsTable.csv")
    shop_ev_goods_csv = read_csv_dicts(zf, "Shop/EventGoodsTable.csv")
    shop_guild_goods_csv = read_csv_dicts(zf, "Shop/GuildGoodsTable.csv")
    # Use generated master_ja.zip ReEventGoodsTable.csv if present so newly appended Re-Event goods are included!
    gen_ja_mzip = str(REPO / "generated" / "master" / "master_ja.zip")
    if os.path.exists(gen_ja_mzip):
        with zipfile.ZipFile(gen_ja_mzip) as zgj:
            shop_re_goods_csv = read_csv_dicts(zgj, "Shop/ReEventGoodsTable.csv")
    else:
        shop_re_goods_csv = read_csv_dicts(zf, "Shop/ReEventGoodsTable.csv")
    norm_missions = read_csv_dicts(zf, "Mission/NormalMissionContent.csv")
    beg_missions = read_csv_dicts(zf, "Mission/BeginnerMissionContent.csv")
    beg_total_rewards = read_csv_dicts(zf, "Mission/BeginnerMissionTotalReward.csv")
    lim_mission_groups = read_csv_dicts(zf, "Mission/LimitedMission.csv")
    lim_missions = read_csv_dicts(zf, "Mission/LimitedMissionContent.csv")
    rel_contents = read_csv_dicts(zf, "ReleaseContentsSetting/ReleaseContentsSetting.csv")
    char_talents = read_csv_dicts(zf, "Character/CharacterTalentSkill.csv")
    tut_savepoints_csv = read_csv_dicts(zf, "Tutorial/TutorialSavePoint.csv")
    joined_rewards_csv = read_csv_dicts(zf, "JoinedReword/JoinedReword.csv")
    ground_rule_csv = read_csv_dicts(zf, "GroundRule/GroundRule.csv")
    eq_list_csv = read_csv_dicts(zf, "Item/EquipmentList.csv")
    am_list_csv = read_csv_dicts(zf, "Item/AmuletList.csv")
    guild_ex_sched_csv = read_csv_dicts(zf, "Guild/GuildQuestExSchedule.csv")
    guild_ex_cl_csv = read_csv_dicts(zf, "Guild/GuildQuestExChallengeLevel.csv")
    abyss_layers_csv = read_csv_dicts(zf, "AbyssalMaze/AbyssMazeLayer.csv")
    abyss_bcat_slot_csv = read_csv_dicts(zf, "AbyssalMaze/BattleCategorySlot.csv")
    abyss_bcat_gset_csv = read_csv_dicts(zf, "AbyssalMaze/BattleCategoryGroupSet.csv")
    abyss_bcat_grp_csv = read_csv_dicts(zf, "AbyssalMaze/BattleCategoryGroup.csv")
    abyss_quests_csv = read_csv_dicts(zf, "Quest/AbyssalMazeQuest.csv")
    abyss_buff_slot_csv = read_csv_dicts(zf, "AbyssalMaze/BuffEffectSlot.csv")
    abyss_buff_eff_csv = read_csv_dicts(zf, "AbyssalMaze/BuffEffect.csv")
    slot_rates_csv = read_csv_dicts(zf, "Slot/SlotRateSetting.csv")
    slot_designs_csv = read_csv_dicts(zf, "Slot/SlotDesignSetting.csv")
    slot_reels_csv = read_csv_dicts(zf, "Slot/SlotReelSetting.csv")

    # Read additional progression / red-dot / gacha tables
    daily_rewards_csv = read_csv_dicts(zf, "Quest/QuestDailyReward.csv")
    tb_nodes_csv = read_csv_dicts(zf, "TrainingBoard/TrainingNode.csv")
    tb_nodetype_csv = read_csv_dicts(zf, "TrainingBoard/NodeType.csv")
    tb_main_csv = read_csv_dicts(zf, "TrainingBoard/MainParameterUp.csv")
    tb_supp_csv = read_csv_dicts(zf, "TrainingBoard/SupportParameterUp.csv")
    lm_nodes_csv = read_csv_dicts(zf, "LegendMastery/LegendMastery.csv")
    lm_master_csv = read_csv_dicts(zf, "LegendMastery/MasterMastery.csv")
    lm_tenmei_csv = read_csv_dicts(zf, "LegendMastery/TenmeiMasteryGroup.csv")

    # Additional official JP 5.1.0 tables for D1, Q1, Q3, D5
    eq_bl_csv = read_csv_dicts(zf, "Fusion/EquipmentBreakLimit.csv")
    am_bl_csv = read_csv_dicts(zf, "Fusion/AmuletBreakLimit.csv")
    char_bl_csv = read_csv_dicts(zf, "Fusion/CharacterBreakLimit.csv")
    cls_up_cost_csv = read_csv_dicts(zf, "ClassUp/ClassUpCost.csv")
    cls_up_cost_tag_csv = read_csv_dicts(zf, "ClassUp/ClassUpCostTag.csv")
    cls_back_cost_csv = read_csv_dicts(zf, "ClassUp/ClassBackCost.csv")
    cls_back_cost_tag_csv = read_csv_dicts(zf, "ClassUp/ClassBackCostTag.csv")
    tb_node_lvup_csv = read_csv_dicts(zf, "TrainingBoard/NodeLevelUp.csv")
    tb_node_req_tag_csv = read_csv_dicts(zf, "TrainingBoard/NodeLevelUpRequestTag.csv")
    mb_node_cost_csv = read_csv_dicts(zf, "MemoryBook/MemoryBookNodeCostMaterialList.csv")
    lm_req_group_csv = read_csv_dicts(zf, "LegendMastery/LegendMasteryRequestGroup.csv")
    lm_req_node_csv = read_csv_dicts(zf, "LegendMastery/LegendMasteryRequestNode.csv")
    lm_tenmei_meta_csv = read_csv_dicts(zf, "LegendMastery/TenmeiMastery.csv")
    enchant_csv = read_csv_dicts(zf, "EquipmentEnchant/Enchant.csv")
    enchant_cost_csv = read_csv_dicts(zf, "EquipmentEnchant/EnchantCost.csv")
    enchant_status_csv = read_csv_dicts(zf, "EquipmentEnchant/EnchantStatus.csv")
    double_enchant_csv = read_csv_dicts(zf, "EquipmentEnchant/DoubleEnchantEffect.csv")
    quatro_enchant_csv = read_csv_dicts(zf, "EquipmentEnchant/QuatroEnchantEffect.csv")
    am_synth_cost_csv = read_csv_dicts(zf, "EquipmentEnchant/AmuletSynthesisCost.csv")
    am_grade_wt_csv = read_csv_dicts(zf, "EquipmentEnchant/AmuletGradeHitWeight.csv")
    am_rnd_ab_csv = read_csv_dicts(zf, "EquipmentEnchant/AmuletRandomAbility.csv")
    am_skill_val_csv = read_csv_dicts(zf, "EquipmentEnchant/AmuletSkillValue.csv")
    am_status_val_csv = read_csv_dicts(zf, "EquipmentEnchant/AmuletStatusValue.csv")
    quest_camp_csv = read_csv_dicts(zf, "QuestCampaign/QuestCampaign.csv")
    recv_frag_camp_csv = read_csv_dicts(zf, "ReceiveFragmentCampaign/ReceiveFragmentCampaign.csv")
    bg_camp_csv = read_csv_dicts(zf, "BoardGame/BoardGameCampaign.csv")
    login_bonus_list_csv = read_csv_dicts(zf, "LoginBonus/LoginBonusList.csv")
    login_bonus_set_csv = read_csv_dicts(zf, "LoginBonus/LoginBonusSetting.csv")
    quest_daily_limit_csv = read_csv_dicts(zf, "Quest/QuestDailyClearLimit.csv")
    invasion_daily_limit_csv = read_csv_dicts(zf, "Quest/InvasionQuestDailyLimit.csv")
    recv_frag_csv = read_csv_dicts(zf, "ReceiveFragment/ReceiveFragment.csv")

    ground_rule_map = {
        (r.get("RuleName") or "").strip(): (r.get("Value") or "").strip()
        for r in ground_rule_csv
        if (r.get("RuleName") or "").strip()
    }

    char_by_id = {c["CharacterID"]: c for c in chars if c.get("CharacterID")}
    char_names_jp = {cid: c.get("CharacterName", cid) for cid, c in char_by_id.items()}

    main_init = {}
    supp_init = {}
    for r in init_rows:
        cid = r.get("CharacterID", "")
        code = r.get("Code", "")
        if cid not in char_by_id:
            continue
        if code == "ユーザ用1" and cid not in main_init:
            main_init[cid] = r
        elif code == "ユーザ用サポート1" and cid not in supp_init:
            supp_init[cid] = r

    all_main_ids = sorted(main_init.keys())
    all_supp_ids = sorted(supp_init.keys())
    print(f"Playable JP 5.1.0 characters: Main={len(all_main_ids)}, Support={len(all_supp_ids)}")

    # Build exact official JP 5.1.0 StatusTables & character lists (0 error verified on 240 official chars)
    status_tables = build_status_tables(zf, char_by_id, main_init, supp_init, all_main_ids, all_supp_ids)
    engaged_set = {e["CharacterID"].strip() for e in engages if e.get("CharacterID", "").strip()}

    full_mains = [make_main_char(10000 + i, cid, status_tables, engaged_set, maxed=True, rarity=safe_int(char_by_id[cid].get("Rarity"), 4)) for i, cid in enumerate(all_main_ids)]
    full_supps = [make_support_char(20000 + i, cid, status_tables, maxed=True, rarity=safe_int(char_by_id[cid].get("Rarity"), 4)) for i, cid in enumerate(all_supp_ids)]

    # Starter characters for Fresh Start mode: official tutorial pair (Allen + Jeanne; Michael is granted by SAVEPOINT_4 / tutorial/skip)
    starter_mains_ids = [cid for cid in ["Ch000100101", "Ch000200102"] if cid in main_init]
    starter_supps_ids = []
    fresh_mains = [make_main_char(10000 + i, cid, status_tables, engaged_set, maxed=False, rarity=safe_int(char_by_id[cid].get("Rarity"), 4)) for i, cid in enumerate(starter_mains_ids)]
    fresh_supps = [make_support_char(20000 + i, cid, status_tables, maxed=False, rarity=safe_int(char_by_id[cid].get("Rarity"), 4)) for i, cid in enumerate(starter_supps_ids)]

    # Build all_character_max_status_list (for character encyclopedia / gacha preview)
    all_char_max_status = []
    for mc in full_mains:
        all_char_max_status.append({
            "character_id": mc["master_character_id"],
            "code": "ユーザ用1",
            "battle_power": mc["TotalBattlePower"],
            "status": mc["StatusList"]["TotalStatus"],
        })
    for sc in full_supps:
        all_char_max_status.append({
            "character_id": sc["master_character_id"],
            "code": "ユーザ用サポート1",
            "battle_power": sc["CharaBattlePower"],
            "status": sc["StatusList"]["TotalStatus"],
        })

    # Build SetSkillList from Character.csv InitialSkillId
    set_skills = []
    sk_uid = 50000
    for cid in all_main_ids + all_supp_ids:
        init_sk = char_by_id[cid].get("InitialSkillId", "").strip()
        if init_sk:
            for s in re.split(r"[,;\s]+", init_sk):
                if s:
                    set_skills.append({"id": sk_uid, "player_account_id": 100001, "master_character_id": cid, "master_skill_id": s})
                    sk_uid += 1

    # Build Equipment, Amulets, and AllItemList using official JP 5.1.0 formulas & break limit tables
    equip_list = []
    amulet_list = []
    all_items_full = []
    all_eq_max_status = []
    equipment_catalog = {}
    amulet_catalog = {}
    mypage_bg_ids = []
    mypage_bgm_ids = []
    eq_uid = 300000
    am_uid = 400000

    eq_meta_by_id = {
        (r.get("ItemId") or "").strip(): r
        for r in eq_list_csv
        if (r.get("ItemId") or "").strip()
    }
    am_meta_by_id = {
        (r.get("ItemId") or "").strip(): r
        for r in am_list_csv
        if (r.get("ItemId") or "").strip()
    }

    # Index EquipmentBreakLimit.csv: specific ItemId override first, then generic (PartsType, Rarity)
    eq_bl_spec = {}
    eq_bl_gen = {}
    for r in eq_bl_csv:
        bl_t = safe_int(r.get("BreakLimitType"), 0)
        mlv = safe_int(r.get("MaxLevel"), 0)
        if bl_t <= 0 or mlv <= 0:
            continue
        entry = {
            "max_level": mlv,
            "cost": parse_cost_items(r.get("Cost")),
            "substitutable_cost": parse_cost_items(r.get("SubstitutableCost")),
        }
        spec_iid = (r.get("ItemId") or "").strip()
        if spec_iid:
            eq_bl_spec.setdefault(spec_iid, {})[bl_t] = entry
        else:
            dt = safe_int(r.get("DefaultEquipmentType"), 0)
            rar = safe_int(r.get("Rarity"), 0)
            eq_bl_gen.setdefault((dt, rar), {})[bl_t] = entry

    # Index AmuletBreakLimit.csv: specific ItemId override first, then generic Rarity
    am_bl_spec = {}
    am_bl_gen = {}
    for r in am_bl_csv:
        bl_t = safe_int(r.get("BreakLimitType"), 0)
        mlv = safe_int(r.get("MaxLevel"), 0)
        if bl_t <= 0 or mlv <= 0:
            continue
        entry = {
            "max_level": mlv,
            "cost": parse_cost_items(r.get("Cost")),
            "substitutable_cost": parse_cost_items(r.get("SubstitutableCost")),
        }
        spec_iid = (r.get("ItemId") or "").strip()
        if spec_iid:
            am_bl_spec.setdefault(spec_iid, {})[bl_t] = entry
        else:
            rar = safe_int(r.get("Rarity"), 0)
            am_bl_gen.setdefault(rar, {})[bl_t] = entry

    # Index EnchantIDs eligible per EquipmentPartsType (0 = all parts)
    enchant_pool_by_part = {}
    for r in enchant_csv:
        eid = (r.get("EnchantID") or "").strip()
        pt = safe_int(r.get("EquipmentPartsType"), 0)
        if eid:
            enchant_pool_by_part.setdefault(pt, []).append(eid)

    # Compute true Lv 1..50 cumulative exp tables per rarity from EquipmentLevelUp.csv & AmuletLevelUp.csv
    eq_need_by_rar_lv = {}
    for r in eq_lv_up:
        rar = safe_int(r.get("Rarity"), 0)
        lv = safe_int(r.get("Lv"), 0)
        if rar > 0 and 1 <= lv <= 50:
            eq_need_by_rar_lv.setdefault(rar, {})[lv] = safe_int(r.get("NeedExp"), 0)
    eq_lv_exp_by_rarity = {}
    eq_max_exp_by_rarity = {}
    for rar, lv_map in sorted(eq_need_by_rar_lv.items()):
        cum = 0
        arr = []
        for lv in range(1, 51):
            cum += lv_map.get(lv, 0)
            arr.append(cum)
        eq_lv_exp_by_rarity[str(rar)] = arr
        eq_max_exp_by_rarity[rar] = cum

    am_need_by_rar_lv = {}
    am_lv_cost_by_rar_lv = {}
    for r in am_lv_up:
        rar = safe_int(r.get("Rarity"), 0)
        lv = safe_int(r.get("Lv"), 0)
        if rar > 0 and 1 <= lv <= 50:
            am_need_by_rar_lv.setdefault(rar, {})[lv] = safe_int(r.get("NeedExp"), 0)
            c_items = parse_cost_items(r.get("Cost"))
            if c_items:
                am_lv_cost_by_rar_lv.setdefault(str(rar), {})[str(lv)] = c_items
    am_lv_exp_by_rarity = {}
    am_max_exp_by_rarity = {}
    for rar, lv_map in sorted(am_need_by_rar_lv.items()):
        cum = 0
        arr = []
        for lv in range(1, 51):
            cum += lv_map.get(lv, 0)
            arr.append(cum)
        am_lv_exp_by_rarity[str(rar)] = arr
        am_max_exp_by_rarity[rar] = cum

    eq_limit_max_gr = safe_int(ground_rule_map.get("EquipmentLimitBrakeMax"), 5)
    eq_lv_max_gr = safe_int(ground_rule_map.get("EquipmentLvMax"), 50)

    for it in items:
        iid = it.get("ItemId", "").strip()
        cat = it.get("ItemCategory", "").strip()
        if not iid:
            continue
        if cat == "2":  # Equipment
            rarity = safe_int(it.get("Rarity"), 3)
            em = eq_meta_by_id.get(iid, {})
            parts_type = safe_int(em.get("PartsType"), 0)
            eq_type = safe_int(em.get("EquipmentType"), 0)
            is_sp_bl = (it.get("IsSpecialBreakLimit") or "").strip().lower() == "true"
            bl_tbl = eq_bl_spec.get(iid) or eq_bl_gen.get((parts_type, rarity)) or eq_bl_gen.get((parts_type, 2)) or {}
            max_bl = max(bl_tbl.keys()) if bl_tbl else eq_limit_max_gr
            max_lv = max((v["max_level"] for v in bl_tbl.values()), default=eq_lv_max_gr)
            init_bl = initial_equip_star_for_rarity(rarity, ground_rule_map)
            max_lv_by_bl = {str(k): v["max_level"] for k, v in sorted(bl_tbl.items())}
            bl_costs = {
                str(k): {"cost": v["cost"], "substitutable_cost": v["substitutable_cost"]}
                for k, v in sorted(bl_tbl.items())
                if v["cost"] or v["substitutable_cost"]
            }
            exp_tbl = eq_lv_exp_by_rarity.get(str(rarity), [])
            max_exp = eq_max_exp_by_rarity.get(rarity, exp_tbl[-1] if exp_tbl else 0)
            meta_entry = {
                "item_id": iid,
                "rarity": rarity,
                "parts_type": parts_type,
                "equipment_type": eq_type,
                "is_special_break_limit": is_sp_bl,
                "initial_break_limit": init_bl,
                "max_break_limit": max_bl,
                "max_level": max_lv,
                "status_type_1": safe_int(em.get("StatusType1"), 0),
                "init_status_1": safe_float(em.get("InitStatus1"), 0.0),
                "up_status_1": safe_float(em.get("UpStatus1"), 0.0),
                "status_type_2": safe_int(em.get("StatusType2"), 0),
                "init_status_2": safe_float(em.get("InitStatus2"), 0.0),
                "up_status_2": safe_float(em.get("UpStatus2"), 0.0),
                "max_level_by_break_limit": max_lv_by_bl,
                "break_limit_costs": bl_costs,
                "exp_table": exp_tbl,
                "max_exp": max_exp,
                "sell_price": parse_cost_items(em.get("SellPrice")),
                "skill_group_id": (em.get("SkillGroupId") or "").strip(),
                "soldier_type_condition": (em.get("SoldierTypeCondition") or "").strip(),
                "character_condition": (em.get("CharacterCondition") or "").strip(),
                "equipment_level_up_type": safe_int(em.get("EquipmentLevelUp"), 1),
                "is_not_auto_equip": (em.get("IsNotAutoEquip") or "").strip().lower() == "true",
                "is_normal_item": (em.get("IsNormalItemFlag") or "").strip().lower() == "true",
                "is_not_transmutation": (em.get("IsNotTransmutationItemFlag") or "").strip().lower() == "true",
                "enchant_pool": (enchant_pool_by_part.get(0, []) + enchant_pool_by_part.get(parts_type, [])) if parts_type in (1, 2, 3, 4) else [],
            }
            max_st_block = calc_equip_status_at_level(meta_entry, max_lv, include_pmatk=True)
            meta_entry["max_status"] = max_st_block
            equipment_catalog[iid] = meta_entry

            st1 = dict(max_st_block, type=1)
            stz = {"type": 2, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0, "PhysicalAndMagicalAttack": 0}
            st3 = dict(stz, type=3)
            equip_list.append({
                "Id": eq_uid,
                "MasterEquipmentId": iid,
                "MaxLevel": max_lv,
                "CurrentLevel": max_lv,
                "MaxExp": max_exp,
                "CurrentExp": max_exp,
                "MaxBreakLimitCount": max_bl,
                "break_limit": max_bl,
                "OwnerCharacterCategory": 0,
                "OwnerCharacterId": None,
                "currentEnchantId": "Enchant_04",
                "previewEnchantId": None,
                "HasLocked": False,
                "DateOfAcquisition": NOW_UNIX,
                "statusList": [st1, stz, st3],
                "enchantList": [
                    {"currentType": 1, "currentValue": 10, "currentMaxValue": 10, "alterType": 0, "alterValue": 0, "alterMaxValue": 0},
                    {"currentType": 2, "currentValue": 10, "currentMaxValue": 10, "alterType": 0, "alterValue": 0, "alterMaxValue": 0},
                    {"currentType": 3, "currentValue": 10, "currentMaxValue": 10, "alterType": 0, "alterValue": 0, "alterMaxValue": 0},
                ],
            })
            all_eq_max_status.append({"item_id": iid, "max_status": dict(max_st_block)})
            eq_uid += 1
        elif cat == "16":  # Amulet
            rarity = safe_int(it.get("Rarity"), 3)
            am = am_meta_by_id.get(iid, {})
            is_sp_bl = (it.get("IsSpecialBreakLimit") or "").strip().lower() == "true"
            bl_tbl = am_bl_spec.get(iid) or am_bl_gen.get(rarity) or {}
            max_bl = max(bl_tbl.keys()) if bl_tbl else eq_limit_max_gr
            max_lv = max((v["max_level"] for v in bl_tbl.values()), default=eq_lv_max_gr)
            init_bl = initial_equip_star_for_rarity(rarity, ground_rule_map)
            max_lv_by_bl = {str(k): v["max_level"] for k, v in sorted(bl_tbl.items())}
            bl_costs = {
                str(k): {"cost": v["cost"], "substitutable_cost": v["substitutable_cost"]}
                for k, v in sorted(bl_tbl.items())
                if v["cost"] or v["substitutable_cost"]
            }
            exp_tbl = am_lv_exp_by_rarity.get(str(rarity), [])
            am_max_exp = am_max_exp_by_rarity.get(rarity, exp_tbl[-1] if exp_tbl else 0)
            am_meta = {
                "item_id": iid,
                "rarity": rarity,
                "amulet_type": safe_int(am.get("AmuletType"), 1),
                "is_special_break_limit": is_sp_bl,
                "initial_break_limit": init_bl,
                "max_break_limit": max_bl,
                "max_level": max_lv,
                "status_type_1": safe_int(am.get("StatusType1"), 0),
                "init_status_1": safe_float(am.get("InitStatus1"), 0.0),
                "up_status_1": safe_float(am.get("UpStatus1"), 0.0),
                "status_type_2": safe_int(am.get("StatusType2"), 0),
                "init_status_2": safe_float(am.get("InitStatus2"), 0.0),
                "up_status_2": safe_float(am.get("UpStatus2"), 0.0),
                "max_level_by_break_limit": max_lv_by_bl,
                "break_limit_costs": bl_costs,
                "exp_table": exp_tbl,
                "max_exp": am_max_exp,
                "level_up_costs": am_lv_cost_by_rar_lv.get(str(rarity), {}),
                "sell_price": parse_cost_items(am.get("SellPrice")),
                "equip_support_type": safe_int(am.get("EquipSupportType"), 0),
                "equip_soldier": safe_int(am.get("EquipSoldier"), 0),
                "equip_character_id": (am.get("EquipCharacterId") or "").strip(),
                "ability_group_id_1": (am.get("AbilityGroupId1") or "").strip(),
                "ability_group_id_2": (am.get("AbilityGroupId2") or "").strip(),
            }
            max_st_am = calc_equip_status_at_level(am_meta, max_lv, include_pmatk=False)
            am_meta["max_status"] = max_st_am
            amulet_catalog[iid] = am_meta

            st1 = dict(max_st_am, type=1)
            st2 = {"type": 2, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0}
            st3 = dict(st2, type=3)
            amulet_list.append({
                "id": am_uid,
                "master_amulet_id": iid,
                "max_level": max_lv,
                "current_level": max_lv,
                "max_exp": am_max_exp,
                "current_exp": am_max_exp,
                "max_break_limit_count": max_bl,
                "break_limit": max_bl,
                "owner_character_category": 0,
                "owner_character_id": None,
                "has_locked": False,
                "date_of_acquisition": NOW_UNIX,
                "skill_id": None,
                "skill_effect_value": 0,
                "skill_effect_grade": 0,
                "status_type": 2,
                "status_effect_value": 10,
                "status_effect_grade": 5,
                "status_list": [st1, st2, st3],
            })
            am_uid += 1
        else:
            if cat == "17":
                mypage_bg_ids.append(iid)
            elif cat == "19":
                mypage_bgm_ids.append(iid)
            # Determine generous offline stack quantity
            stack_max = safe_int(it.get("StackMax"), 999999)
            if cat in ("15", "17", "18", "19"):
                amt = 1
            elif iid in ("Item_Stone_Free", "Item_Stone_Paid"):
                amt = 9_999_999
            elif iid == "Item_Currency_Gold":
                amt = 999_999_999
            elif iid.startswith("Item_Dice_"):
                # Cap Legeroku dice at 9999 ("9,999") so 5-char single-line count never wraps in UI
                amt = 9999
            else:
                amt = min(99999, max(999, stack_max)) if stack_max > 0 else 9999
            mid_type = it.get("ItemMiddleType", "").strip()
            needs_exp = mid_type in ("350", "353") or iid.startswith(("Item_Ticket_", "Item_Dice_"))
            all_items_full.append({
                "master_item_id": iid,
                "amount": amt,
                "has_expired_at": needs_exp,
                "expired_at": FOREVER_UNIX if needs_exp else 0,
                "has_locked": False,
            })

    # Also unlock all Character Stories (all 1,294 including Climax / H-scenes!)
    char_stories_full = []
    for idx, st_row in enumerate(stories):
        cid = st_row.get("CharacterID", "").strip()
        sid = st_row.get("StoryID", "").strip()
        if cid and sid:
            char_stories_full.append({
                "Id": 800000 + idx,
                "PlayerAccountId": 100001,
                "MasterCharacterId": cid,
                "StoryId": sid,
                "IsRead": True,
                "IsConfirmed": True,
            })

    # Engaged character IDs (all 244 engageable characters)
    engaged_ids = sorted({e["CharacterID"].strip() for e in engages if e.get("CharacterID", "").strip()})

    # Map QuestGroupId -> EventId & ReEventFlag so event quests credit event points & achievements accurately
    ev_by_qgroup = {}
    reev_qgroups = set()
    for e in events:
        qg = (e.get("QuestGroupId") or "").strip()
        eid = (e.get("EventId") or "").strip()
        if qg and eid:
            ev_by_qgroup[qg] = eid
        if qg and (e.get("ReEventFlag") or "").strip().lower() == "true":
            reev_qgroups.add(qg)

    # Parse Battle/*.csv, BattleCondition/{DefaultCondition,TrialCondition}.csv, and
    # SimulationEvent/{SimulationEvent,SimulationEventOther}.csv to derive authoritative
    # AchievementList (3 stars), TrialList (challenges), and userQuestTreasureBox (secret chests).
    battle_cond_map = {}
    for bname in sorted(n for n in zf.namelist() if n.startswith("Battle/Battle_") and n.endswith(".csv")):
        for r in read_csv_dicts(zf, bname):
            if (r.get("VerID") or "").strip().lower() == "dummy":
                continue
            bid = (r.get("BattleID") or "").strip()
            if not bid or bid.isdigit():
                continue
            ach_id = (r.get("AchievementConditionIId") or r.get("AchievementConditionId") or "").strip()
            tri_raw = (r.get("TrialConditionId") or "").strip()
            if ach_id or tri_raw:
                battle_cond_map[bid] = (ach_id, tri_raw)

    ach_def_indices = {}
    for r in read_csv_dicts(zf, "BattleCondition/DefaultCondition.csv"):
        if (r.get("Type") or "").strip() == "4":
            cid = (r.get("BattleConditionID") or "").strip()
            idx_v = safe_int(r.get("Index"), 0)
            if cid:
                ach_def_indices.setdefault(cid, []).append(idx_v)
    for r in read_csv_dicts(zf, "BattleCondition/AchievementCondition.csv"):
        cid = (r.get("BattleID") or "").strip()
        idx_v = safe_int(r.get("Index"), 0)
        if cid:
            ach_def_indices.setdefault(cid, []).append(idx_v)

    tri_cond_indices = {}
    for r in read_csv_dicts(zf, "BattleCondition/TrialCondition.csv"):
        tid = (r.get("BattleID") or "").strip()
        idx_v = safe_int(r.get("Index"), 0)
        if tid:
            tri_cond_indices.setdefault(tid, []).append(idx_v)

    secret_box_ids = {
        (r.get("EventID") or "").strip()
        for r in read_csv_dicts(zf, "SimulationEvent/SimulationEventOther.csv")
        if (r.get("EventCategory") or "").strip() == "1" and (r.get("EventID") or "").strip()
    }
    battle_to_boxes = {}
    for r in read_csv_dicts(zf, "SimulationEvent/SimulationEvent.csv"):
        cv = (r.get("ContentValue") or "").strip()
        bid = (r.get("BattleId") or "").strip()
        if bid and cv in secret_box_ids:
            lst = battle_to_boxes.setdefault(bid, [])
            if cv not in lst:
                lst.append(cv)

    # All Quests across all quest tables unlocked & cleared
    quest_tables = [
        (1, "Quest/MainQuest.csv", "QuestId"),
        (2, "Quest/SubQuest.csv", "QuestId"),
        (3, "Quest/InvasionQuest.csv", "QuestId"),
        (4, "Quest/SpQuest.csv", "QuestId"),
        (5, "Quest/QuestCharacterQuest.csv", "QuestId"),
        (6, "Quest/TowerQuest.csv", "QuestId"),
        (8, "Quest/EventQuest.csv", "QuestId"),
        (9, "Quest/GuildQuest.csv", "QuestId"),
        (10, "Quest/MasterQuest.csv", "QuestId"),
        (11, "Quest/StarForceQuest.csv", "QuestId"),
        (14, "Quest/OtherWorldCorridor.csv", "QuestId"),
        (15, "Quest/ClassChallengeQuest.csv", "QuestId"),
        (16, "Quest/RecollectionTower.csv", "QuestId"),
        (17, "Quest/AbyssalMazeQuest.csv", "QuestId"),
        (18, "Quest/OracleLiberatorQuest.csv", "QuestId"),
    ]
    user_quests_full = []
    achievements_full = []
    trials_full = []
    treasure_boxes_full = []
    quest_catalog = {}
    seen_q = set()
    seen_ach = set()
    seen_tri = set()
    seen_box = set()
    for qtype, qcsv, idcol in quest_tables:
        for r in read_csv_dicts(zf, qcsv):
            qid = r.get(idcol) or r.get("QuestID") or ""
            qid = qid.strip()
            if not qid or (qtype, qid) in seen_q:
                continue
            seen_q.add((qtype, qid))
            user_quests_full.append({
                "MasterQuestId": qid,
                "MasterQuestType": qtype,
                "TotalClearCount": 1,
                "DailyClearCount": 0,
                "DailySkipCount": 0,
                "DailyItemUseCount": 0,
            })
            qg = (r.get("QuestGroupId") or "").strip()
            bid = (r.get("BattleId") or r.get("BattleID") or r.get("BattleIdList") or "").strip()
            q_entry = {
                "type": qtype,
                "group_id": qg,
                "battle_id": bid,
                "stamina": safe_int(r.get("ConsumeStamina"), 0),
                "player_exp": safe_int(r.get("AcquirePlayerRankExp"), 0),
                "chara_exp": safe_int(r.get("AcquireExp"), 0),
                "gold": safe_int(r.get("AcquireGold"), 0),
            }
            drid = (r.get("DropRewardId") or "").strip()
            frid = (r.get("FirstClearRewardId") or "").strip()
            dyrid = (r.get("DailyRewardId") or "").strip()
            if drid:
                q_entry["drop_reward_id"] = drid
            if frid:
                q_entry["first_reward_id"] = frid
            if dyrid:
                q_entry["daily_reward_id"] = dyrid
            if qtype == 1:
                q_entry["part"] = safe_int(r.get("Part"), 0)
                q_entry["chapter"] = safe_int(r.get("Chapter"), 0)
                q_entry["section"] = safe_int(r.get("Section"), 0)
            if qg and qg in ev_by_qgroup:
                q_entry["event_id"] = ev_by_qgroup[qg]
            quest_catalog[qid] = q_entry

            # Populate authoritative achievements (3 stars), trials (challenges), and secret treasure boxes
            reward_qt = qtype
            if qtype == 5:
                # Official QuestGroup.csv & DefaultCondition.csv use QuestType=6 for CharacterQuest
                reward_qt = 6
            elif qtype == 8 and qg in reev_qgroups:
                reward_qt = 12
            if bid and bid in battle_cond_map:
                ach_id, tri_raw = battle_cond_map[bid]
                if ach_id:
                    for idx_v in ach_def_indices.get(ach_id, [0, 1, 2]):
                        ak = (qid, ach_id, idx_v)
                        if ak not in seen_ach:
                            seen_ach.add(ak)
                            achievements_full.append({
                                "quest_type": reward_qt,
                                "MasterQuestId": qid,
                                "MasterAchievementId": ach_id,
                                "BattleId": bid,
                                "AchievementIndex": idx_v,
                            })
                if tri_raw:
                    for line in tri_raw.splitlines():
                        line = line.strip()
                        if not line:
                            continue
                        tid = line.split(":", 1)[0].strip()
                        if not tid:
                            continue
                        for idx_v in tri_cond_indices.get(tid, [0]):
                            tk = (qid, tid, idx_v)
                            if tk not in seen_tri:
                                seen_tri.add(tk)
                                trials_full.append({
                                    "quest_type": reward_qt,
                                    "MasterQuestId": qid,
                                    "MasterTrialId": tid,
                                    "BattleId": bid,
                                    "TrialIndex": idx_v,
                                })
            if bid and bid in battle_to_boxes:
                for box_id in battle_to_boxes[bid]:
                    bk = (qid, box_id)
                    if bk not in seen_box:
                        seen_box.add(bk)
                        treasure_boxes_full.append({
                            "quest_type": reward_qt,
                            "master_quest_id": qid,
                            "master_secret_treasure_id": box_id,
                        })

    # Hard build-time assertions matching official JP 5.1.0 Master CSVs & live server captures
    _sub_ach_cnt = sum(1 for a in achievements_full if a["quest_type"] == 2)
    _sub_tri_cnt = sum(1 for t in trials_full if t["quest_type"] == 2)
    _sub_box_cnt = sum(1 for b in treasure_boxes_full if b["quest_type"] == 2)
    _main_box_cnt = sum(1 for b in treasure_boxes_full if b["quest_type"] == 1)
    _guild_ach_cnt = sum(1 for a in achievements_full if a["quest_type"] == 9)
    assert _sub_ach_cnt == 504, f"Expected 504 SubQuest achievements (12ch x 2diff x 7 x 3★), got {_sub_ach_cnt}"
    assert _sub_tri_cnt == 336, f"Expected 336 SubQuest trials (12ch x 2diff x 7 x 2), got {_sub_tri_cnt}"
    assert _sub_box_cnt == 120, f"Expected 120 SubQuest secret boxes (12ch x 2diff x 5), got {_sub_box_cnt}"
    assert _main_box_cnt == 109, f"Expected 109 MainQuest secret boxes, got {_main_box_cnt}"
    assert _guild_ach_cnt == 162, f"Expected 162 GuildQuest achievements, got {_guild_ach_cnt}"

    # All Missions marked Achieved + Received (ZERO red dots while keeping top-left entrances intact!)
    # Official IL2CPP UserAssetMissionDataStore.UpdateUserMissionList:
    #   MissionType == 3 -> _userMissionBeginnerDictionary; 1/2 -> _userMissionNormalDictionary
    missions_full = []
    seen_m = set()
    for mtype, mrows in [(3, beg_missions), (2, norm_missions)]:
        for r in mrows:
            mid = r.get("MissionId", "").strip()
            if not mid or mid in seen_m:
                continue
            seen_m.add(mid)
            missions_full.append({
                "MissionId": mid,
                "Progress": 9999,
                "IsAchieved": True,
                "IsReceived": True,
                "MissionType": mtype,
            })

    # Limited Missions (TemporaryLimitedMissionProgress schema) all Achieved + Received
    # Official IL2CPP DTO: group_id is int32_t; start_at/end_at/reward_limit_at are DateTime.Parse() strings!
    # Populate the 3 curated active 9999-extended trilingual LimitedMission groups (49/50/51).
    active_lm_ids = {"LimitedMission_49", "LimitedMission_50", "LimitedMission_51"}
    lm_group_meta = {}
    for r in lim_mission_groups:
        gid = r.get("MissionGroupId", "").strip()
        if gid:
            m_num = re.search(r"(\d+)$", gid)
            lm_group_meta[gid] = {
                "mission_type": safe_int(r.get("LimitedMissionType"), 1),
                "group_num": int(m_num.group(1)) if m_num else 1,
                "start_at": (r.get("StartDateTime") or "").strip() or "2026/07/01 0:00:00",
            }
    limited_missions_full = []
    seen_lm = set()
    for r in lim_missions:
        mid = r.get("MissionId", "").strip()
        gid = r.get("MissionGroupId", "").strip()
        if not mid or mid in seen_lm or gid not in active_lm_ids:
            continue
        seen_lm.add(mid)
        gm = lm_group_meta.get(gid, {"mission_type": 1, "group_num": 49, "start_at": "2026/07/01 0:00:00"})
        limited_missions_full.append({
            "mission_type": gm["mission_type"],
            "group_id": gm["group_num"],
            "mission_id": mid,
            "start_at": gm["start_at"],
            "end_at": "9999/12/30 23:59:59",
            "reward_limit_at": "9999/12/30 23:59:59",
            "mission_content_type": safe_int(r.get("MissionContentType"), 1),
            "progress": 9999,
            "is_achieved": True,
            "is_received": True,
        })

    # Beginner Mission Total Rewards (TemporaryMissionTotalRewardList schema) all Received
    mission_total_rewards_full = []
    for r in beg_total_rewards:
        trid = r.get("BeginnerMissionTotalRewardId", "").strip()
        if trid:
            mission_total_rewards_full.append({
                "beginner_mission_total_reward_id": trid,
                "is_received": True,
            })

    # Shop Services (TemporaryShopServiceAvailableInfo schema; int32-safe expired_at = 2114380799)
    # Activates top-left Shop Service indicator (刻戻しの灯火 9x + monthly pass services)
    shop_services_full = [
        {"service_id": "Service_0001", "service_type": 1, "target_id": "", "available_count": 9, "start_at": 1700000000, "expired_at": 2114380799},
        {"service_id": "ShopStoneService_FreeStone_Daily_100_30", "service_type": 5, "target_id": "Item_Stone_Free", "available_count": 100, "start_at": 1700000000, "expired_at": 2114380799},
        {"service_id": "ShopStoneService_SP_EXP_DailyBonus_1_30", "service_type": 2, "target_id": "SP_EXP", "available_count": 1, "start_at": 1700000000, "expired_at": 2114380799},
        {"service_id": "ShopStoneService_SP_Equipment_DailyBonus_1_30", "service_type": 2, "target_id": "SP_Equipment", "available_count": 1, "start_at": 1700000000, "expired_at": 2114380799},
        {"service_id": "ShopStoneService_SP_Favorite_DailyBonus_1_30", "service_type": 2, "target_id": "SP_Favorite", "available_count": 1, "start_at": 1700000000, "expired_at": 2114380799},
    ]

    # MemoryBook maxed (true max NodeLv from MemoryBookNodeUpStatus.csv -> Lv 10 across all 144 nodes!)
    mb_max_lv_by_node = {}
    for r in mem_node_up:
        nid = r.get("NodeId", "").strip()
        nlv = safe_int(r.get("NodeLv"), 0)
        if nid and nlv > mb_max_lv_by_node.get(nid, 0):
            mb_max_lv_by_node[nid] = nlv
    mb_pages = []
    for r in mem_pages:
        bid = r.get("BookId", "").strip()
        ptype = safe_int(r.get("PageType"), 1)
        if bid:
            mb_pages.append({"master_book_id": bid, "master_page_type": ptype, "complete_ranking": 1, "complete_at": NOW_UNIX})
    mb_nodes = []
    for r in mem_nodes:
        nid = r.get("NodeId", "").strip()
        if nid:
            mb_nodes.append({"master_node_id": nid, "level": max(1, mb_max_lv_by_node.get(nid, 10))})

    # MasterRank canonical 20-jewel catalog & full/fresh jewel_list (all 20 jewels + 181 cost_id entries)
    mr_costs_by_jid = {}
    for r in master_rank_costs:
        jid = (r.get("MasterRankId") or "").strip()
        cid = (r.get("CostId") or "").strip()
        req = (r.get("RequiredCost") or "").strip()
        if jid and cid:
            mr_costs_by_jid.setdefault(jid, []).append({
                "cost_id": cid,
                "required_cost": req,
            })
    master_rank_jewels = []
    jewel_list = []
    jewel_list_fresh = []
    for r in master_ranks:
        jid = r.get("MasterRankId", "").strip()
        if not jid:
            continue
        costs = mr_costs_by_jid.get(jid, [])
        master_rank_jewels.append({
            "jewel_id": jid,
            "costs": costs,
        })
        jewel_list.append({
            "jewel_id": jid,
            "released": True,
            "released_at": NOW_UNIX,
            "completed_count": len(costs),
            "release_cost_list": [{"cost_id": c["cost_id"], "completed": True} for c in costs],
        })
        jewel_list_fresh.append({
            "jewel_id": jid,
            "released": False,
            "released_at": 0,
            "completed_count": 0,
            "release_cost_list": [{"cost_id": c["cost_id"], "completed": False} for c in costs],
        })
    assert len(master_rank_jewels) == 20, f"Expected 20 master_rank_jewels, got {len(master_rank_jewels)}"
    assert sum(len(j["costs"]) for j in master_rank_jewels) == 181, "Expected 181 total MasterRankCost rows"

    # All 15 active Daily Reward quest_group_set_ids marked received (eliminates MyPage red badge "15")
    daily_reward_received_full = []
    seen_dr = set()
    for r in daily_rewards_csv:
        if r.get("IsDisplay", "").strip().lower() != "true":
            continue
        # Skip retired legacy rows with explicit past EndAt (e.g. COOP_001, old 2022 SP)
        if r.get("EndAt", "").strip():
            continue
        for qgid in re.split(r"[\r\n,;\s]+", r.get("TargetQuestGroupSetIdList", "").strip()):
            qgid = qgid.strip()
            if qgid and qgid not in seen_dr:
                seen_dr.add(qgid)
                daily_reward_received_full.append({
                    "quest_group_set_id": qgid,
                    "daily_reward_received_count": 99,
                })

    # Complete TrainingNode list for all playable characters (schema: MasterCharacterId, MasterStatusCode, NodeId, BoardType, NodeMassX, NodeMassY, Level)
    node_max_lv = {}
    for r in tb_nodetype_csv:
        nt = r.get("NodeType", "").strip()
        dct = r.get("DefaultCharacterType", "").strip()
        if nt and dct:
            node_max_lv[(nt, dct)] = max(1, safe_int(r.get("MaxLv"), 1))
    nodes_by_tree = {}
    for r in tb_nodes_csv:
        tid = r.get("TreeID", "").strip()
        nid = r.get("NodeId", "").strip()
        nt = r.get("NodeType", "").strip()
        btype = safe_int(r.get("BoardType"), 1)
        mass = r.get("NodeMass", "1,1").strip().split(",")
        mx = safe_int(mass[0], 1) if len(mass) >= 1 else 1
        my = safe_int(mass[1], 1) if len(mass) >= 2 else 1
        if tid and nid:
            nodes_by_tree.setdefault(tid, []).append((nid, nt, btype, mx, my))
    main_tree = {}
    for r in tb_main_csv:
        cid = r.get("CharacterID", "").strip()
        tid = r.get("TreeId", "").strip()
        if cid and tid and cid not in main_tree:
            main_tree[cid] = tid
    supp_tree = {}
    for r in tb_supp_csv:
        cid = r.get("CharacterID", "").strip()
        tid = r.get("TreeId", "").strip()
        if cid and tid and cid not in supp_tree:
            supp_tree[cid] = tid

    training_nodes_full = []
    for cid in all_main_ids:
        tid = main_tree.get(cid, "1")
        for nid, nt, btype, mx, my in nodes_by_tree.get(tid, []):
            training_nodes_full.append({
                "MasterCharacterId": cid,
                "MasterStatusCode": "ユーザ用1",
                "NodeId": nid,
                "BoardType": btype,
                "NodeMassX": mx,
                "NodeMassY": my,
                "Level": node_max_lv.get((nt, "1"), 1),
            })
    for cid in all_supp_ids:
        tid = supp_tree.get(cid, "2")
        for nid, nt, btype, mx, my in nodes_by_tree.get(tid, []):
            training_nodes_full.append({
                "MasterCharacterId": cid,
                "MasterStatusCode": "ユーザ用サポート1",
                "NodeId": nid,
                "BoardType": btype,
                "NodeMassX": mx,
                "NodeMassY": my,
                "Level": node_max_lv.get((nt, "2"), 1),
            })

    # Complete Legend Mastery (legend_enhance_info_list + master_enhance_info + tenmei_enhance_info_list)
    # Keep Group 1 & 2 Node 40 (next-group unlock gates), but skip ONLY the final group's unimplemented gate
    # (Group 3 Node 40, EffectID=999999999) so official LegendMasteryPageBehaviour.OnUpdateState()
    # FirstOrDefault() returns Group 3 instead of 0 (preventing NRE while keeping all 119 active nodes maxed).
    max_lm_group = max([safe_int(r.get("LegendMasteryGroupID"), 0) for r in lm_nodes_csv] or [3])
    legend_enh_full = []
    for r in lm_nodes_csv:
        gid = safe_int(r.get("LegendMasteryGroupID"), 0)
        nid = safe_int(r.get("LegendMasteryNodeID"), 0)
        eid = (r.get("LegendMasteryEffectID") or "").strip()
        mlv = max(1, safe_int(r.get("NodeLvMAX"), 5))
        if gid == max_lm_group and eid == "999999999":
            continue
        if gid > 0 and nid > 0:
            legend_enh_full.append({
                "legend_mastery_group_id": gid,
                "legend_mastery_node_id": nid,
                "legend_mastery_node_level": mlv,
            })
    max_master_mastery_lv = max([safe_int(r.get("MasterMasteryLevel"), 0) for r in lm_master_csv] or [40])
    tenmei_max_by_group = {}
    for r in lm_tenmei_csv:
        gid = safe_int(r.get("TenmeiMasteryGroup"), 0)
        lv = safe_int(r.get("TenmeiMasteryLevel"), 0)
        if gid > 0 and lv > tenmei_max_by_group.get(gid, 0):
            tenmei_max_by_group[gid] = lv
    tenmei_enh_full = [
        {"tenmei_mastery_group_id": gid, "tenmei_mastery_level": lv}
        for gid, lv in sorted(tenmei_max_by_group.items())
    ]

    # Release contents all read (single authoritative UnlockContent ID space per UserAssetContentsReleaseDataStore.IsContentRelease)
    rel_read_unlock_ids = sorted({safe_int(r.get("UnlockContent")) for r in rel_contents if safe_int(r.get("UnlockContent")) > 0})
    event_info = [{"event_id": e["EventId"].strip(), "total_point": 999999} for e in events if e.get("EventId", "").strip()]

    default_formation = {
        "battle_formation": all_main_ids[:4],
        "action_priority": [1, 2, 3, 4],
        "formation_id": ["A02", "A03", "A04", "A05"],
    }
    fresh_formation = {
        "battle_formation": starter_mains_ids,
        "action_priority": [1, 2][:len(starter_mains_ids)],
        "formation_id": ["A02", "A03"][:len(starter_mains_ids)],
    }

    def make_user_payload(maxed=True):
        return {
            "result": {
                "UserData": {
                    "id": 100001,
                    "name": "隊長",
                    "profileMessage": "Legend Clover X Offline" if maxed else "",
                    "profileCharacterMasterId": all_main_ids[0] if all_main_ids else "Ch000100101",
                    "profileFrameMasterId": "Item_PlayerIconFrame_0000",
                    "activeLegendPass": maxed,
                    "level": 100 if maxed else 1,
                    "exp": 120312 if maxed else 0,
                    "master_rank": len(jewel_list) if maxed else 0,
                    "maxStamina": 240 if maxed else 100,
                    "stamina": 9999,
                    "lastStaminaRecoverUnixTime": NOW_UNIX,
                    "recoverGemDailyCount": 0,
                    "cheatOffSetTime": 0,
                    "loginTime": NOW_UNIX,
                    "accountCreatedTime": NOW_UNIX,
                    "worldMapNodeId": "263" if maxed else "1",
                    "coopQuestClearDifficulty": 0,
                    "coopQuestItemDropCount": 0,
                    "last_battle_formation": default_formation if maxed else fresh_formation,
                    "createdAt": "2026-10-28 00:00:00",
                    "lastLoginTime": "2026-12-17 00:00:00",
                    "isDeleted": False,
                    "tutorialStage": 100 if maxed else 0,
                    "tutorialCheck": True if maxed else False,
                },
                "master_rank_data": {
                    "master_rank": len(jewel_list) if maxed else 0,
                    "jewel_list": jewel_list if maxed else jewel_list_fresh,
                    "completed": maxed,
                },
                "TutorialProgress": {"Stage": 100, "TutorialEndTime": NOW_UNIX} if maxed else {"Stage": 0, "TutorialEndTime": 0},
                "FavoriteUserCharacter": all_main_ids[:5] if maxed else starter_mains_ids[:1],
                "engaged_character_id_list": engaged_ids if maxed else [],
                "CharacterList": {
                    "mainCharacterList": full_mains if maxed else fresh_mains,
                    "supportCharacterList": full_supps if maxed else fresh_supps,
                    "characterProfileVoiceHistoryList": [],
                    "characterTextStoryHistoryList": [],
                },
                "TrainingNode": training_nodes_full if maxed else [],
                "SetSkillList": set_skills if maxed else [s for s in set_skills if s["master_character_id"] in set(starter_mains_ids + starter_supps_ids)],
                "ItemList": {
                    "EquipmentList": equip_list if maxed else [],
                    "amulet_list": amulet_list if maxed else [],
                    "AllItemList": all_items_full if maxed else [
                        {"master_item_id": "Item_Stone_Free", "amount": 0, "has_expired_at": False, "expired_at": 0, "has_locked": False},
                        {"master_item_id": "Item_Stone_Paid", "amount": 999999, "has_expired_at": False, "expired_at": 0, "has_locked": False},
                        {"master_item_id": "Item_Currency_Gold", "amount": 0, "has_expired_at": False, "expired_at": 0, "has_locked": False},
                        {"master_item_id": "Item_MyPageBackground_0000", "amount": 1, "has_expired_at": False, "expired_at": 0, "has_locked": False},
                    ],
                },
                "UserCharacterStoryList": char_stories_full if maxed else [],
                "UserLoginBonusList": [],
                "UserQuestList": user_quests_full if maxed else [],
                "WeeklySkipQuestList": [],
                "daily_reward_received_list": daily_reward_received_full if maxed else [],
                "userQuestTreasureBox": treasure_boxes_full if maxed else [],
                "TowerQuestRecord": {"HighestFloor": 100 if maxed else 0, "CurrentQuestGroupId": "TOWER_D", "CurrentClearedFloor": 0, "CurrentUpdatedAt": 0},
                "AchievementList": achievements_full if maxed else [],
                "TrialList": trials_full if maxed else [],
                "MissionProgressList": missions_full if maxed else [],
                "limited_mission_progress_list": limited_missions_full if maxed else [],
                "LoginDay": 365 if maxed else 1,
                "mission_total_reward_list": mission_total_rewards_full if maxed else [],
                "MonthlyPurchased": {"ageType": 0, "amount": 0},
                "memory_book": {
                    "memory_book_page_list": mb_pages if maxed else [],
                    "memory_book_node_list": mb_nodes if maxed else [],
                },
                "friend_apply_list": [],
                "block_player_list": [],
                "shop_service_available_list": shop_services_full if maxed else [],
                "shop_stock_info": {"normal_goods": [], "shop_stone_product": [], "event_goods": []},
                "contents_release_tutorial": [
                    {"tutorial_id": tid, "is_read": True}
                    for tid in [
                        "Battle_Chapter01", "Battle_Chapter02", "Battle_Chapter03", "Battle_Chapter05",
                        "Content_Enchant_World", "Content_Invasion", "Content_MemoryBook", "Content_Mypage",
                        "Content_SpQuest", "Content_SubQuest", "Content_SupportChara_TB_World",
                        "Content_TowerQuest", "MyPage_EnhanceCharacter", "MyPage_Gacha",
                        "MyPage_MasterRank", "WorldMap01", "WorldMap02",
                    ]
                ] if maxed else [],
                "contents_release_read_list": rel_read_unlock_ids if maxed else [],
                "all_character_max_status_list": all_char_max_status,
                "all_equipment_max_status_list": all_eq_max_status,
                "battle_formation_list": [],
                "event_info_list": event_info if maxed else [],
                "unlock_content_list": [],
                "preset_list": [],
                "adventure_read_list": [],
                "is_battle_record_reset": False,
                "UserAssetGachaGroupList": [],
                "UserAssetBoxGachaGroupList": [],
                "UserAssetSelectPickCharacterList": [],
                "UserMyPageBackgroundList": {
                    # Empty bgm_id is the official default: each tab plays its own BGM.
                    # Setting ["Item_MyPageBGM_0000"] locks all 12 GetMyPageBgmQueName callers to bgm_page_0002.
                    # Keep Item_MyPageBGM_0000 in AllItemList so players still own it and can select it manually.
                    "background_id": ["Item_MyPageBackground_0000"],
                    "still_id": [],
                    "story_id": [],
                    "bgm_id": [],
                },
                "TodayReceivedFragmentList": [],
                "xgHttpStatus": 200,
                "paidStoneBalance": 999999,
                "freeStoneBalance": 999999 if maxed else 0,
                "is_new_one_time_operation": False,
                "SubQuestSkipFilter": {
                    "chapter_selections": [],
                    "item_tool_stamina_enabled_r": True,
                    "item_tool_stamina_enabled_sr": True,
                    "normal_skip_count": 0,
                    "normal_assault_skip_count": 5,
                    "hard_skip_count": 0,
                    "hard_assault_skip_count": 5,
                },
                "legend_mastery_list": {
                    "legend_enhance_info_list": legend_enh_full if maxed else [],
                    "master_enhance_info": {"master_mastery_level": max_master_mastery_lv} if maxed else None,
                    "tenmei_enhance_info_list": tenmei_enh_full if maxed else [],
                },
                "auto_sell_item_id_list": [],
                "quest_bonus_list": [],
                "having_mission_list": [],
                "having_shop_list": [],
                "item_format_list": [],
                "present_item_format_list": [],
            }
        }

    full_data = make_user_payload(maxed=True)
    fresh_data = make_user_payload(maxed=False)

    def dump_json(name, obj):
        p = os.path.join(OUT_DIR, name)
        raw = json.dumps(obj, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
        with open(p, "wb") as f:
            f.write(raw)
        print(f"  Wrote {name:30s}: {len(raw):10,d} B")

    dump_json("full_max_user_data.json", full_data)
    dump_json("fresh_start_user_data.json", fresh_data)

    # Build real per-banner Gacha Pool catalog from master_load_master_data + 92 live gacha_ratios captures
    # with 4-tier historical era restoration (exact capture -> frozen Second_* -> non-collab Fes -> era-gated permanent).
    main_set_pool = set(all_main_ids)
    supp_set_pool = set(all_supp_ids)
    playable_set = main_set_pool | supp_set_pool
    char_rarity = {cid: safe_int(char_by_id[cid].get("Rarity"), 4) for cid in playable_set}
    char_versions = {}
    char_ver_tup = {}
    for cid in all_main_ids + all_supp_ids:
        v = char_by_id[cid].get("Version", "").strip()
        vt = parse_semver_tuple(v)  # hard invariant: 0 unparseable versions
        char_versions[cid] = v
        char_ver_tup[cid] = vt

    # Strictly exclude non-gacha starter/special characters (Rarity=6 / SpecialRarity=1 / IsDropFlag=False):
    # Ch000100101 (Protagonist / Master) & Ch000200102 (Starter Jeanne). Never admit them into any gacha pool!
    non_gacha_chars = {
        cid for cid in playable_set
        if char_rarity.get(cid, 0) > 4
        or safe_int(char_by_id[cid].get("SpecialRarity"), 0) == 1
        or (char_by_id[cid].get("IsDropFlag") or "True").strip().lower() == "false"
    }
    assert non_gacha_chars == {"Ch000100101", "Ch000200102"}, f"Unexpected non_gacha_chars: {sorted(non_gacha_chars)}"
    gacha_eligible_set = playable_set - non_gacha_chars
    all_eligible_ssr = sorted([cid for cid in gacha_eligible_set if char_rarity.get(cid, 0) == 4])
    assert len(all_eligible_ssr) == 340, f"Expected 340 gacha-eligible SSRs, got {len(all_eligible_ssr)}"

    tw_mzip = os.path.join(ARCHIVE, "master/apk1_cf_7228da0b-c556-4026-b1bc-a1b390d289e9.zip")
    en_mzip = os.path.join(ARCHIVE, "en/master_en_7228da0b-c556-4026-b1bc-a1b390d289e9.zip")
    tw_char_names = {}
    if os.path.exists(tw_mzip):
        with zipfile.ZipFile(tw_mzip, "r") as zt:
            for r in read_csv_dicts(zt, "Character/Character.csv"):
                cid = (r.get("CharacterID") or "").strip()
                nm = (r.get("CharacterName") or "").strip()
                if cid and nm:
                    tw_char_names[cid] = nm

    ml_src = json.load(open(TW_MASTER_LOAD, "r", encoding="utf-8"))["result"]["master_gacha"]
    pool_ver_by_gg = derive_gacha_pool_versions(ml_src, tw_mzip, items, char_versions, playable_set)
    gacha_id_to_group = {}
    group_to_first_tables = {}
    base_ft_by_gid = {b.get("gacha_id", ""): b.get("first_table_id", "") for b in ml_src.get("gacha_base_info", [])}
    for gs_row in ml_src.get("gacha_group_setting", []):
        ggid = gs_row.get("gacha_group_id", "")
        gid = gs_row.get("gacha_id", "")
        if ggid and gid:
            gacha_id_to_group[gid] = ggid
            ft = base_ft_by_gid.get(gid, "")
            if ft:
                group_to_first_tables.setdefault(ggid, set()).add(ft)

    # Index & bundle all 92 non-empty captured providing_ratio_item tables for BOTH Android & Windows
    ratios_by_ft = {}
    ratios_bundle = {}
    ratios_dir = os.path.join(ARCHIVE, "live_api_captures", "gacha_ratios")
    if os.path.isdir(ratios_dir):
        for fn in sorted(os.listdir(ratios_dir)):
            if not fn.endswith(".json"):
                continue
            try:
                rd = json.load(open(os.path.join(ratios_dir, fn), "r", encoding="utf-8"))
                mg_r = rd.get("result", {}).get("master_gacha", {})
                items_r = [
                    it for it in (mg_r.get("providing_ratio_item") or [])
                    if ((it.get("item_format") or {}).get("master_id", "") not in non_gacha_chars)
                ]
                sel_items_r = [
                    it for it in (mg_r.get("select_pick_providing_ratio_item") or [])
                    if ((it.get("item_format") or {}).get("master_id", "") not in non_gacha_chars)
                ]
                if items_r or sel_items_r:
                    ft_key = (items_r[0].get("first_table_id", "") if items_r else "") or (
                        sel_items_r[0].get("first_table_id", "") if sel_items_r else ""
                    )
                    if not ft_key:
                        ft_key = re.sub(r"^(?:ratio_|select_pick_|select_)", "", fn[:-5])
                    entry_b = {"items": items_r}
                    if sel_items_r:
                        entry_b["select_pick_items"] = sel_items_r
                    ratios_bundle[ft_key] = entry_b
                    if ft_key.startswith("First_"):
                        ratios_bundle.setdefault(ft_key[6:], entry_b)
                    else:
                        ratios_bundle.setdefault("First_" + ft_key, entry_b)
                for it in items_r:
                    ft = it.get("first_table_id", "")
                    fmt = it.get("item_format") or {}
                    mid = fmt.get("master_id", "")
                    if not ft or mid not in gacha_eligible_set:
                        continue
                    slot = ratios_by_ft.setdefault(ft, {"pickups": [], "ssr": [], "sr": [], "r": []})
                    if it.get("is_pickup") and mid not in slot["pickups"]:
                        slot["pickups"].append(mid)
                    rar = char_rarity.get(mid, 4)
                    bucket = "ssr" if rar == 4 else ("sr" if rar == 3 else "r")
                    if mid not in slot[bucket]:
                        slot[bucket].append(mid)
            except Exception:
                continue
    dump_json("gacha_ratios_bundle.json", ratios_bundle)

    # Auto-derive canonical official Permanent Pool (118 <=v4.3 + 6 verified JP 4.7-4.13 = 124 SSR / 22 SR / 19 R)
    # and official Non-Collab Pool (261 SSR <=v4.4 from Other_Premium1 capture) directly from live captures!
    np214_items = (ratios_bundle.get("First_NPick00214_01") or {}).get("items") or []
    perm_ssr_43 = sorted({
        (it.get("item_format") or {}).get("master_id", "")
        for it in np214_items
        if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4 and not it.get("is_pickup")
    })
    assert len(perm_ssr_43) == 118, f"Expected 118 <=v4.3 permanent SSRs from First_NPick00214_01, got {len(perm_ssr_43)}"
    perm_ssr_all = sorted(set(perm_ssr_43) | {c for c in JP_45_TO_51_PERMANENT_SSRS if c in gacha_eligible_set})
    assert len(perm_ssr_all) == 124, f"Expected 124 canonical permanent SSRs, got {len(perm_ssr_all)}"
    perm_sr_all = sorted({
        (it.get("item_format") or {}).get("master_id", "")
        for it in np214_items
        if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 3
    })
    perm_r_all = sorted({
        (it.get("item_format") or {}).get("master_id", "")
        for it in np214_items
        if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 2
    })
    assert len(perm_sr_all) == 22, f"Expected 22 official permanent SRs, got {len(perm_sr_all)}"
    assert len(perm_r_all) == 19, f"Expected 19 official permanent Rs, got {len(perm_r_all)}"

    op1_items = (ratios_bundle.get("First_Other_Premium1_01") or {}).get("items") or []
    noncollab_ssr_all = sorted({
        (it.get("item_format") or {}).get("master_id", "")
        for it in op1_items
        if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4
    })
    assert len(noncollab_ssr_all) == 261, f"Expected 261 official non-collab SSRs from First_Other_Premium1_01, got {len(noncollab_ssr_all)}"

    perm_ssr_main = [c for c in perm_ssr_all if c in main_set_pool]
    perm_ssr_supp = [c for c in perm_ssr_all if c in supp_set_pool]
    perm_sr_main = [c for c in perm_sr_all if c in main_set_pool]
    perm_sr_supp = [c for c in perm_sr_all if c in supp_set_pool]
    perm_r_main = [c for c in perm_r_all if c in main_set_pool]
    perm_r_supp = [c for c in perm_r_all if c in supp_set_pool]
    noncollab_ssr_main = [c for c in noncollab_ssr_all if c in main_set_pool]
    noncollab_ssr_supp = [c for c in noncollab_ssr_all if c in supp_set_pool]
    assert sum(1 for c in perm_ssr_main if char_ver_tup[c] <= (1, 0, 0)) == 10
    assert sum(1 for c in perm_ssr_supp if char_ver_tup[c] <= (1, 0, 0)) == 8

    # Global fallback pools use canonical permanent baseline (124 SSR / 22 SR / 19 R; zero welfare SRs or limited leaks)
    global_ssr = perm_ssr_all
    global_sr = perm_sr_all
    global_r = perm_r_all

    # Index first_basic_table, first_select_pick_table (direct chars + raw Second_* secondary table IDs) & select_pick_character_list
    def _parse_secondary_tags(rid):
        u = str(rid or "").upper()
        # Keep character-specific tables like Fafnir_SSR_Global_01_SSR_SUPPORT scoped strictly to their intro chars
        if not u or (
            "SECOND" not in u
            and not u.startswith(("UNOWNED_", "COMEBACK_", "ONE_MONTH_ANNIVERSARY_"))
        ):
            return []
        if "SSR" in u:
            rar_key = "ssr"
        elif "_SR_" in u or u.endswith("_SR") or "SR_MAIN" in u or "SR_SUPPORT" in u:
            rar_key = "sr"
        elif "_R_" in u or u.endswith("_R") or "R_MAIN" in u or "R_SUPPORT" in u:
            rar_key = "r"
        else:
            return []
        has_m = "MAIN" in u
        has_s = "SUPPORT" in u
        if has_m and not has_s:
            return [(rar_key, "main")]
        if has_s and not has_m:
            return [(rar_key, "supp")]
        return [(rar_key, "main"), (rar_key, "supp")]

    fbt_by_ft = {}
    sec_entries_by_ft = {}
    for tbl_key in ("first_basic_table", "first_select_pick_table"):
        for row in ml_src.get(tbl_key, []):
            ft = row.get("first_table_id", "")
            mid = row.get("reward_item_id", "")
            if not ft:
                continue
            if mid in gacha_eligible_set:
                fbt_by_ft.setdefault(ft, []).append((mid, bool(row.get("is_pickup"))))
            elif row.get("sheet_type") == 3:
                for tag in _parse_secondary_tags(mid):
                    sec_entries_by_ft.setdefault(ft, set()).add((mid, tag[0], tag[1]))

    # Extract all 80+ frozen captured Second_* SSR sub-tables (strictly excluding 14 rolling slots)
    frozen_sec_tables = {}
    for ft, entries in sec_entries_by_ft.items():
        cap = ratios_bundle.get(ft) or ratios_bundle.get(ft[6:] if ft.startswith("First_") else ft)
        items_c = (cap or {}).get("items") or []
        if not items_c:
            continue
        dir_chars = {c for c, _ in fbt_by_ft.get(ft, [])}
        m_secs = sorted({sid for sid, rk, role in entries if rk == "ssr" and role == "main" and sid not in ROLLING_SECOND_SSR_TABLES})
        s_secs = sorted({sid for sid, rk, role in entries if rk == "ssr" and role == "supp" and sid not in ROLLING_SECOND_SSR_TABLES})
        if len(m_secs) == 1:
            sec_id = m_secs[0]
            if "Select_Pick" in sec_id:
                vals = {
                    (it.get("item_format") or {}).get("master_id", "")
                    for it in items_c
                    if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4
                    and (it.get("item_format") or {}).get("master_id", "") in main_set_pool
                }
            else:
                vals = {
                    (it.get("item_format") or {}).get("master_id", "")
                    for it in items_c
                    if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4
                    and (it.get("item_format") or {}).get("master_id", "") in main_set_pool
                    and not it.get("is_pickup")
                    and (it.get("item_format") or {}).get("master_id", "") not in dir_chars
                }
            if vals:
                frozen_sec_tables.setdefault(sec_id, set()).update(vals)
        if len(s_secs) == 1:
            sec_id = s_secs[0]
            if "Select_Pick" in sec_id:
                vals = {
                    (it.get("item_format") or {}).get("master_id", "")
                    for it in items_c
                    if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4
                    and (it.get("item_format") or {}).get("master_id", "") in supp_set_pool
                }
            else:
                vals = {
                    (it.get("item_format") or {}).get("master_id", "")
                    for it in items_c
                    if char_rarity.get((it.get("item_format") or {}).get("master_id", ""), 0) == 4
                    and (it.get("item_format") or {}).get("master_id", "") in supp_set_pool
                    and not it.get("is_pickup")
                    and (it.get("item_format") or {}).get("master_id", "") not in dir_chars
                }
            if vals:
                frozen_sec_tables.setdefault(sec_id, set()).update(vals)
    frozen_sec_tables = {k: sorted(v) for k, v in frozen_sec_tables.items()}
    assert len(frozen_sec_tables) >= 80, f"Expected >=80 frozen Second_* SSR tables, got {len(frozen_sec_tables)}"

    sel_by_gg = {}
    for row in ml_src.get("select_pick_character_list", []):
        ggid = row.get("gacha_group_id", "")
        mid = row.get("reward_item_id") or row.get("master_character_id") or row.get("character_id") or ""
        if ggid and mid in gacha_eligible_set:
            sel_by_gg.setdefault(ggid, []).append(mid)

    def _era_filter(cids, pver, inclusive=False):
        if inclusive or pver <= (1, 0, 0):
            lim = max(pver, (1, 0, 0))
            res = [c for c in cids if char_ver_tup.get(c, (1, 0, 0)) <= lim]
        else:
            res = [c for c in cids if char_ver_tup.get(c, (1, 0, 0)) < pver]
        if not res:
            res = [c for c in cids if char_ver_tup.get(c, (1, 0, 0)) <= (1, 0, 0)]
        return res

    gacha_pools = {}
    tier_stats = {"t1_capture": 0, "t2_frozen": 0, "t3_noncollab": 0, "t4_perm_era": 0}
    for _bnum, ggid, _jp_name, _tab, pickups, _medal, _start in JP_45_TO_51_OFFICIAL_GACHAS:
        gid = f"{ggid}_01"
        gacha_id_to_group[gid] = ggid
        group_to_first_tables.setdefault(ggid, set()).add(f"First_{gid}")
        pu_valid = [c for c in pickups if c in gacha_eligible_set]
        pver = pool_ver_by_gg.get(ggid, (4, 5, 0))
        era_perm = _era_filter(perm_ssr_all, pver, inclusive=False)
        gacha_pools[ggid] = {
            "pickups": pu_valid,
            "ssr": sorted(set(era_perm) | set(pu_valid)),
            "sr": list(perm_sr_all),
            "r": list(perm_r_all),
        }
        tier_stats["t4_perm_era"] += 1

    for gg in ml_src.get("gacha_group", []):
        ggid = gg.get("gacha_group_id", "")
        if not ggid:
            continue
        is_sp = (gg.get("gacha_type") == 3)
        pver = pool_ver_by_gg.get(ggid, (1, 0, 0))
        pickups, ssr, sr, r_list = [], [], [], []
        seen_p, seen_s, seen_sr, seen_r = set(), set(), set(), set()

        def _add_to_bucket(cid, rar_override=None):
            if cid in non_gacha_chars or cid not in gacha_eligible_set:
                return
            rar = rar_override if rar_override is not None else char_rarity.get(cid, 4)
            if rar == 4:
                if cid not in seen_s: seen_s.add(cid); ssr.append(cid)
            elif rar == 3:
                if cid not in seen_sr: seen_sr.add(cid); sr.append(cid)
            elif rar <= 2:
                if cid not in seen_r: seen_r.add(cid); r_list.append(cid)

        # 1. Tier 1 exact ratio capture + direct first_basic_table entries + raw Second_* entries
        gg_sec_entries = set()
        had_exact_ratio_capture = False
        for ft in group_to_first_tables.get(ggid, ()):
            for key_cand in (ft, ft[6:] if ft.startswith("First_") else ft):
                rc = ratios_by_ft.get(key_cand)
                if rc:
                    had_exact_ratio_capture = True
                    if not is_sp:
                        for c in rc["pickups"]:
                            if c not in seen_p: seen_p.add(c); pickups.append(c)
                    for c in rc["ssr"]:
                        if c not in seen_s: seen_s.add(c); ssr.append(c)
                    for c in rc["sr"]:
                        if c not in seen_sr: seen_sr.add(c); sr.append(c)
                    for c in rc["r"]:
                        if c not in seen_r: seen_r.add(c); r_list.append(c)
            for c, is_pu in fbt_by_ft.get(ft, []):
                if not is_sp and is_pu and c not in seen_p:
                    seen_p.add(c); pickups.append(c)
                _add_to_bucket(c)
            gg_sec_entries |= sec_entries_by_ft.get(ft, set())

        if is_sp:
            for mid in sel_by_gg.get(ggid, []):
                _add_to_bucket(mid)

        sp_ssr_m = sum(1 for c in ssr if c in main_set_pool)
        sp_ssr_s = sum(1 for c in ssr if c in supp_set_pool)
        preserve_captured_sp_ssr = is_sp and had_exact_ratio_capture and sp_ssr_m >= 3 and sp_ssr_s >= 3
        if is_sp and not gg_sec_entries and not preserve_captured_sp_ssr:
            gg_sec_entries = {
                ("Second_Select_Pick_Default_SSR_MAIN", "ssr", "main"),
                ("Second_Select_Pick_Default_SSR_SUPPORT", "ssr", "supp"),
                ("Second_Select_Pick_Default_SR_MAIN", "sr", "main"),
                ("Second_Select_Pick_Default_SR_SUPPORT", "sr", "supp"),
                ("Second_Select_Pick_Default_R_MAIN", "r", "main"),
                ("Second_Select_Pick_Default_R_SUPPORT", "r", "supp"),
            }

        used_tier = "t1_capture" if had_exact_ratio_capture else ""
        is_limited_pool = (
            ggid in LIMITED_INCLUSIVE_GROUPS
            or any(
                any(k in sid for k in ("Fes_Gacha", "BFCM", "post_onePointFiveAnniv", "Unowned_SSR_Grobal_02", "Unowned_SSR_Grobal_03", "Unowned_SSR_Grobal_04", "Unowned_SSR_Grobal_05", "Unowned_SSR_Grobal_06"))
                for sid, rk, _ in gg_sec_entries if rk == "ssr"
            )
        )

        # Populate secondary tables with 4-tier era fidelity (skip diluting Tier 1 exact captures!)
        for sec_id, rk, role in sorted(gg_sec_entries):
            if rk == "ssr":
                if had_exact_ratio_capture and (not is_sp or preserve_captured_sp_ssr):
                    continue
                if sec_id in frozen_sec_tables:
                    cands = _era_filter(frozen_sec_tables[sec_id], pver, inclusive=True)
                    if not used_tier:
                        used_tier = "t2_frozen"
                elif is_limited_pool:
                    base_list = noncollab_ssr_main if role == "main" else noncollab_ssr_supp
                    cands = _era_filter(base_list, pver, inclusive=False)
                    if not used_tier:
                        used_tier = "t3_noncollab"
                else:
                    base_list = perm_ssr_main if role == "main" else perm_ssr_supp
                    cands = _era_filter(base_list, pver, inclusive=False)
                    if not used_tier:
                        used_tier = "t4_perm_era"
                for c in cands:
                    _add_to_bucket(c, 4)
            elif rk == "sr":
                if had_exact_ratio_capture and sr:
                    continue
                for c in (perm_sr_main if role == "main" else perm_sr_supp):
                    _add_to_bucket(c, 3)
            elif rk == "r":
                if had_exact_ratio_capture and r_list:
                    continue
                for c in (perm_r_main if role == "main" else perm_r_supp):
                    _add_to_bucket(c, 2)

        # 2. Featured introduction characters + display characters
        for intro in gg.get("individual_introduction_id_list") or []:
            mid = intro.get("master_id", "")
            if mid in gacha_eligible_set:
                if not is_sp and mid not in seen_p:
                    seen_p.add(mid); pickups.append(mid)
                _add_to_bucket(mid)
        for mid in gg.get("gacha_top_display_character_id_list") or []:
            if mid in gacha_eligible_set:
                if not is_sp and mid not in seen_p:
                    seen_p.add(mid); pickups.append(mid)
                _add_to_bucket(mid)
        if not is_sp:
            for mid in sel_by_gg.get(ggid, []):
                _add_to_bucket(mid)

        # 3. Guarantee ProvidingRatioOverviewPartsBehaviour non-empty non-PU Main & Support SSR invariant whenever pickups exist
        if not is_sp and pickups and (sr or r_list):
            if not any(c not in seen_p and c in main_set_pool for c in ssr):
                for c in _era_filter(perm_ssr_main, pver, inclusive=False):
                    _add_to_bucket(c, 4)
            if not any(c not in seen_p and c in supp_set_pool for c in ssr):
                for c in _era_filter(perm_ssr_supp, pver, inclusive=False):
                    _add_to_bucket(c, 4)

        if used_tier:
            tier_stats[used_tier] += 1
        elif ssr:
            tier_stats["t4_perm_era"] += 1

        entry = {}
        if pickups: entry["pickups"] = pickups
        if ssr: entry["ssr"] = ssr
        if sr: entry["sr"] = sr
        if r_list: entry["r"] = r_list
        if entry:
            gacha_pools[ggid] = entry

    gacha_rate_profiles = compute_gacha_rate_profiles(
        ml_src=ml_src,
        gacha_pools=gacha_pools,
        ratios_bundle=ratios_bundle,
        group_to_first_tables=group_to_first_tables,
        main_set=main_set_pool,
        supp_set=supp_set_pool,
        tw_names=tw_char_names,
        jp_names=char_names_jp,
    )

    print(
        f"Seed enrichment: daily_rewards={len(daily_reward_received_full)}, "
        f"training_nodes={len(training_nodes_full)}, legend_nodes={len(legend_enh_full)}, "
        f"tenmei={len(tenmei_enh_full)}, gacha_pools={len(gacha_pools)} "
        f"(ratio_tables={len(ratios_by_ft)}, frozen_sec={len(frozen_sec_tables)}, tiers={tier_stats})"
    )

    # Build BoardGame_2026_10 24-space catalog from BoardGameDetailData.csv & BoardGameEventData.csv
    bg_event_by_id = {safe_int(r.get("InvokedEventId"), 0): r for r in bg_event_csv if safe_int(r.get("InvokedEventId"), 0) > 0}
    bg_2026_10_spaces = []
    for r in bg_detail_csv:
        if r.get("BoardGameId", "").strip() != "BoardGame_2026_10":
            continue
        eid = safe_int(r.get("InvokedEventId"), 0)
        ev = bg_event_by_id.get(eid, {})
        bg_2026_10_spaces.append({
            "index": safe_int(r.get("Index"), 0),
            "block_id": r.get("BlockId", "").strip(),
            "event_id": eid,
            "event_type": safe_int(ev.get("InvokedEventType"), 0),
            "item_id": ev.get("DisplayItemId", "").strip(),
            "reward_id": ev.get("ReceiveRewardId", "").strip(),
            "unique_value": ev.get("UniqueValue", "").strip(),
        })
    bg_2026_10_spaces.sort(key=lambda x: x["index"])
    bg_2026_10_total_rewards = sorted(
        [
            {"point": safe_int(r.get("BoardGamePoint"), 0), "reward_id": (r.get("RewardId") or "").strip()}
            for r in bg_total_reward_csv
            if (r.get("BoardGameId") or "").strip() == "BoardGame_2026_10" and safe_int(r.get("BoardGamePoint"), 0) > 0
        ],
        key=lambda x: x["point"],
    )
    assert len(bg_2026_10_total_rewards) == 5, f"Expected 5 BoardGame_2026_10 total rewards, got {len(bg_2026_10_total_rewards)}"

    # Build first_table_id -> gacha_group_id map (incl. JP 4.5-4.23 NPicks)
    first_table_to_group = {}
    for gid, ft in base_ft_by_gid.items():
        ggid = gacha_id_to_group.get(gid, "")
        if ft and ggid:
            first_table_to_group[ft] = ggid
            if ft.startswith("First_"):
                first_table_to_group.setdefault(ft[6:], ggid)
    for _bnum, ggid, *_rest in JP_45_TO_51_OFFICIAL_GACHAS:
        ft = f"First_{ggid}_01"
        first_table_to_group[ft] = ggid
        first_table_to_group[f"{ggid}_01"] = ggid

    # Build TutorialSavePoint reward map from Tutorial/TutorialSavePoint.csv
    tutorial_savepoints = {}
    for r in tut_savepoints_csv:
        if r.get("Flag", "True").strip().lower() == "false":
            continue
        sp_name = r.get("SavePointName", "").strip()
        rid = r.get("RewardItemId", "").strip()
        if not sp_name or not rid:
            continue
        tutorial_savepoints.setdefault(sp_name, []).append({
            "sheet_type": safe_int(r.get("SheetType"), 1),
            "item_id": rid,
            "count": max(1, safe_int(r.get("Count"), 1)),
            "level": safe_int(r.get("Level"), 1),
            "exp": safe_int(r.get("Exp"), 0),
        })

    # Build AbyssalMaze Season 12 door & buff catalog directly from Master CSVs
    abyss_q_by_grp = {}
    for r in abyss_quests_csv:
        qg = r.get("QuestGroupId", "").strip()
        qid = r.get("QuestId", "").strip()
        if qg and qid:
            abyss_q_by_grp.setdefault(qg, []).append(qid)
    abyss_buff_by_grp = {}
    for r in abyss_buff_eff_csv:
        bg = r.get("BuffEffectCategoryGroupId", "").strip()
        sid = r.get("BuffEffectSkillId", "").strip()
        if bg and sid:
            abyss_buff_by_grp.setdefault(bg, []).append(sid)
    abyss_bslot_by_id = {}
    for r in abyss_buff_slot_csv:
        msid = r.get("BuffEffectCategoryMaxNumGroupId", "").strip()
        bg = r.get("BuffEffectCategoryGroupId", "").strip()
        if msid and bg:
            abyss_bslot_by_id.setdefault(msid, []).append(bg)
    abyss_bcat_by_grp = {}
    for r in abyss_bcat_grp_csv:
        gid = r.get("BattleCategoryGroupId", "").strip()
        cid = r.get("BattleCategoryId", "").strip()
        qg = r.get("QuestGroupId", "").strip()
        bsg = r.get("BuffEffectCategoryMaxNumGroupId", "").strip()
        if gid and cid:
            abyss_bcat_by_grp.setdefault(gid, []).append({
                "battle_category_id": cid,
                "battle_category": safe_int(r.get("BattleCategory"), 5),
                "quest_group_id": qg,
                "buff_slot_group_id": bsg,
            })
    abyss_gset_by_id = {}
    for r in abyss_bcat_gset_csv:
        gsid = r.get("BattleCategoryGroupSetId", "").strip()
        gid = r.get("BattleCategoryGroupId", "").strip()
        if gsid and gid:
            abyss_gset_by_id.setdefault(gsid, []).append(gid)
    abyss_slot_by_id = {}
    for r in abyss_bcat_slot_csv:
        slid = r.get("BattleCategorySlotGroupId", "").strip()
        gsid = r.get("BattleCategoryGroupSetId", "").strip()
        if slid and gsid:
            abyss_slot_by_id.setdefault(slid, []).append({
                "slots": max(1, safe_int(r.get("SlotOfLottery"), 3)),
                "group_set_id": gsid,
            })
    abyss_s12_layers = []
    for r in abyss_layers_csv:
        if r.get("AbyssalMazeId", "").strip() != "AbyssalMaze_0012":
            continue
        abyss_s12_layers.append({
            "start": safe_int(r.get("Start"), 1),
            "end": safe_int(r.get("End"), 1),
            "loop": safe_int(r.get("CalcLoopStage"), 1),
            "slot_group_id": r.get("BattleCategorySlotGroupId", "").strip(),
        })
    abyssal_maze_catalog = {
        "maze_id": "AbyssalMaze_0012",
        "layers": abyss_s12_layers,
        "slots": abyss_slot_by_id,
        "group_sets": abyss_gset_by_id,
        "category_groups": abyss_bcat_by_grp,
        "quests_by_group": abyss_q_by_grp,
        "buff_slots": abyss_bslot_by_id,
        "buffs_by_group": abyss_buff_by_grp,
    }

    # Build Slot (れじぇスロ！) catalog from Slot/*.csv
    slot_catalog = {
        "rates": [
            {
                "id": safe_int(r.get("Id"), 0),
                "reward_id": r.get("RewardId", "").strip(),
                "name": r.get("name", "").strip(),
                "design_id": safe_int(r.get("DesignId"), 0),
                "oblique": r.get("Oblique", "").strip().lower() == "true",
                "sub_bonus_count": safe_int(r.get("SubBonusCount"), 0),
                "normal_rate": safe_int(r.get("NormalRate"), 0),
                "bonus_rate": safe_int(r.get("BonusRate"), 0),
                "max_bonus_rate": safe_int(r.get("MaxBonusRate"), 0),
                "bonus_design": r.get("BonusDesign", "").strip().lower() == "true",
            }
            for r in slot_rates_csv if safe_int(r.get("Id"), 0) > 0
        ],
        "designs": [
            {
                "design_id": safe_int(r.get("DesignId"), 0),
                "file": r.get("DesignFile", "").strip(),
                "value": safe_int(r.get("Value"), 0),
            }
            for r in slot_designs_csv if safe_int(r.get("DesignId"), 0) > 0
        ],
    }

    # Build auto-derived era_catalog.json (60 Guild Ex schedules / 57 rounds + Version map for 525 chars, 420 equips, 24 amulets + all 125 events)
    cl_by_sched = {}
    for r in guild_ex_cl_csv:
        sid = safe_int(r.get("GuildQuestExScheduleId"), 0)
        ft = safe_int(r.get("ForceType"), 0)
        qid = r.get("QuestId", "").strip()
        if sid > 0 and ft in (1, 2, 3) and qid:
            cl_by_sched.setdefault(sid, {})[str(ft)] = qid

    # char_versions already built & validated above before gacha_pools construction

    equip_versions = {}
    for r in eq_list_csv:
        iid = r.get("ItemId", "").strip()
        v = r.get("Version", "").strip()
        if iid:
            parse_semver_tuple(v)
            equip_versions[iid] = v

    # Real authoritative Amulet release versions from Item/ItemList.csv (cat=16):
    # AmuletList.csv mistakenly tagged 0001..0006 as 1.0.0; true release versions are 1.13.0/1.15.0/1.16.5/1.18.5.
    amulet_versions = {}
    for r in items:
        if r.get("ItemCategory", "").strip() == "16":
            iid = r.get("ItemId", "").strip()
            v = r.get("Version", "").strip()
            if iid:
                parse_semver_tuple(v)
                amulet_versions[iid] = v
    assert amulet_versions.get("Item_Amulet_R_0001") == "1.13.0", f"Bad amulet version: {amulet_versions.get('Item_Amulet_R_0001')}"

    # Per-character Engage release versions (244 chars, v2.1.0..v4.23.0)
    engage_versions = {}
    for r in engages:
        cid = r.get("CharacterID", "").strip()
        v = r.get("Version", "").strip()
        if cid:
            parse_semver_tuple(v)
            engage_versions[cid] = v

    # Exact playable Skill costs from SkillListActive & SkillListPassive (SkillSettingType == '10', FirstSettingValue)
    skill_costs = {}
    for sfn in ("Skill/SkillListActive.csv", "Skill/SkillListPassive.csv"):
        for r in read_csv_dicts(zf, sfn):
            if r.get("SkillSettingType") == "10" and not r.get("SkillEffectGroupingId", "").strip():
                sg = r.get("SkillGroupId", "").strip()
                val = r.get("FirstSettingValue", "").strip()
                if sg and val:
                    skill_costs[sg] = safe_int(val, 2)
    assert skill_costs.get("1100001") == 2 and skill_costs.get("1200001") == 1, "Skill cost extraction failed"

    # Auto-derive all 8 system progression milestones from JP 5.1.0 Master CSVs
    mr_index_vers = []
    for idx, r in enumerate(master_ranks, 1):
        mr_index_vers.append((idx, parse_semver_tuple(r.get("Version", "1.17.5"))))

    # ClassUp real release version per (SoldierType, Level) via SkillListMaster.csv
    slm_ver_by_sg = {}
    for r in read_csv_dicts(zf, "Skill/SkillListMaster.csv"):
        sg = r.get("SkillGroupId", "").strip()
        if sg and sg not in slm_ver_by_sg:
            slm_ver_by_sg[sg] = parse_semver_tuple(r.get("Version", "1.7.5"))
    cls_ver_by_st_lv = {}
    for r in read_csv_dicts(zf, "ClassUp/ClassUpLevelParameter.csv"):
        if r.get("CharacterType") == "1":
            st = safe_int(r.get("SoldierType"), 0)
            lv = safe_int(r.get("Level"), 0)
            sg = r.get("SkillGroupID", "").strip()
            if 1 <= st <= 8 and 1 <= lv <= 4 and sg in slm_ver_by_sg:
                cls_ver_by_st_lv[(st, lv)] = slm_ver_by_sg[sg]

    # Super Enchant (特級書: Item_Material_Enchant_XX_YY, v2.22.5) & MemoryBook Class Attribute & Legend/Tenmei/Master Mastery milestones
    super_enchant_ver = min(
        [parse_semver_tuple(r["Version"]) for r in items if re.match(r"^Item_Material_Enchant_\d+_\d+$", r.get("ItemId", ""))],
        default=(2, 22, 5),
    )
    assert super_enchant_ver == (2, 22, 5), f"Unexpected super_enchant_ver: {super_enchant_ver}"
    mb_class_attr_ver = min(
        [parse_semver_tuple(r["Version"]) for r in mem_nodes if r.get("BookId", "").startswith("Memory_Book_Class_Attribute")],
        default=(1, 42, 0),
    )
    # TrainingBoard 4 & Additional Link launch version (v1.31.0, 2023/01/24)
    tb4_ver = (1, 31, 0)
    lm_group_vers = {}
    for r in lm_nodes_csv:
        gid = safe_int(r.get("LegendMasteryGroupID"), 0)
        if gid > 0 and gid not in lm_group_vers:
            lm_group_vers[gid] = parse_semver_tuple(r.get("Version", "4.3.0"))
    tenmei_lv_vers = [
        (safe_int(r.get("TenmeiMasteryLevel"), 0), parse_semver_tuple(r.get("Version", "4.3.0")))
        for r in lm_tenmei_csv if safe_int(r.get("TenmeiMasteryGroup"), 0) == 1
    ]
    master_mastery_lv_vers = [
        (safe_int(r.get("MasterMasteryLevel"), 0), parse_semver_tuple(r.get("Version", "4.3.0")))
        for r in lm_master_csv
    ]

    guild_ex_schedules = []
    for r in guild_ex_sched_csv:
        sid = safe_int(r.get("ID"), 0)
        ver = r.get("Version", "").strip()
        if sid <= 0:
            continue
        ver_tup = parse_semver_tuple(ver)
        quests = cl_by_sched.get(sid, {})
        assert len(quests) == 3, f"[Era Invariant] Guild Ex Schedule {sid} missing quests: {quests}"
        # Derive canonical round_no from QuestId suffix (e.g., Guild_Ex_Zenith_57 -> 57)
        m_rnd = re.search(r"_(\d+)$", quests.get("1", ""))
        rnd_no = int(m_rnd.group(1)) if m_rnd else sid
        n_chars = sum(1 for v in char_versions.values() if parse_semver_tuple(v) <= ver_tup)
        n_equips = sum(1 for v in equip_versions.values() if parse_semver_tuple(v) <= ver_tup)
        n_amulets = sum(1 for v in amulet_versions.values() if parse_semver_tuple(v) <= ver_tup)
        n_engages = sum(1 for v in engage_versions.values() if parse_semver_tuple(v) <= ver_tup)
        max_mr = max([0] + [mr for mr, vt in mr_index_vers if vt <= ver_tup])
        max_char_lv = 100 + max_mr
        cls_caps = {}
        for st in range(1, 9):
            cap = 0
            for lv in range(1, 5):
                if cls_ver_by_st_lv.get((st, lv), (9, 9, 9)) <= ver_tup:
                    cap = lv
            cls_caps[str(st)] = cap
        lm_max_grp = max([0] + [gid for gid, vt in lm_group_vers.items() if vt <= ver_tup])
        tm_max_lv = max([0] + [lv for lv, vt in tenmei_lv_vers if vt <= ver_tup])
        mm_max_lv = max([0] + [lv for lv, vt in master_mastery_lv_vers if vt <= ver_tup])
        guild_ex_schedules.append({
            "schedule_id": sid,
            "round_no": rnd_no,
            "version": ver,
            "start": r.get("StartDateTime", "").strip(),
            "end": r.get("EndDateTime", "").strip(),
            "challenge_max_lv": safe_int(r.get("ChallengeMaxLv"), 100),
            "quests": quests,
            "era_char_count": n_chars,
            "era_equip_count": n_equips,
            "era_amulet_count": n_amulets,
            "era_rules": {
                "max_char_level": max_char_lv,
                "max_master_rank": max_mr,
                "class_up_caps": cls_caps,
                "max_training_board": 4 if ver_tup >= tb4_ver else 3,
                "allow_additional_link": ver_tup >= tb4_ver,
                "allow_memory_book_class_attr": ver_tup >= mb_class_attr_ver,
                "legend_mastery_max_group": lm_max_grp,
                "tenmei_max_level": tm_max_lv,
                "master_mastery_max_level": mm_max_lv,
                "allow_super_enchant": ver_tup >= super_enchant_ver,
                "allowed_engage_count": n_engages,
            },
        })
    guild_ex_schedules.sort(key=lambda x: x["schedule_id"])
    assert len(guild_ex_schedules) == 60, f"Expected 60 Guild Ex schedules, got {len(guild_ex_schedules)}"
    assert guild_ex_schedules[0]["era_amulet_count"] == 0, "Round 1 (v1.7.0) must have 0 amulets"
    assert guild_ex_schedules[0]["era_rules"]["max_char_level"] == 100
    assert not guild_ex_schedules[0]["era_rules"]["allow_super_enchant"], "Round 1 must disallow super enchant"
    assert guild_ex_schedules[-1]["era_rules"]["allow_super_enchant"], "Round 57 must allow super enchant"
    assert all(v == 0 for v in guild_ex_schedules[0]["era_rules"]["class_up_caps"].values())

    # Load localized event names from TW & EN master ZIPs so the in-game switcher shows official trilingual titles
    tw_ev_names, en_ev_names = {}, {}
    if os.path.exists(tw_mzip):
        with zipfile.ZipFile(tw_mzip) as zt:
            for r in read_csv_dicts(zt, "Event/Event.csv"):
                if r.get("EventId") and r.get("EventName"):
                    tw_ev_names[r["EventId"].strip()] = r["EventName"].strip()
    if os.path.exists(en_mzip):
        with zipfile.ZipFile(en_mzip) as ze:
            for r in read_csv_dicts(ze, "Event/Event.csv"):
                if r.get("EventId") and r.get("EventName"):
                    en_ev_names[r["EventId"].strip()] = r["EventName"].strip()

    events_catalog = []
    for e in events:
        eid = e.get("EventId", "").strip()
        if not eid:
            continue
        ja_nm = e.get("EventName", "").strip()
        events_catalog.append({
            "event_id": eid,
            "pattern": safe_int(e.get("EventPattern"), 1),
            "version": e.get("Version", "").strip(),
            "start": e.get("Start", "").strip(),
            "end": e.get("End", "").strip(),
            "name_ja": ja_nm,
            "name_zh_tw": tw_ev_names.get(eid, ja_nm),
            "name_en": en_ev_names.get(eid, ja_nm),
            "logo_id": e.get("LogoResourceId", "").strip(),
            "shop_id": e.get("ShopId", "").strip(),
        })
    assert len(events_catalog) == 125, f"Expected 125 events, got {len(events_catalog)}"

    era_catalog = {
        "guild_ex_schedules": guild_ex_schedules,
        "character_versions": char_versions,
        "equipment_versions": equip_versions,
        "amulet_versions": amulet_versions,
        "engage_versions": engage_versions,
        "skill_costs": skill_costs,
        "events": events_catalog,
    }
    dump_json("era_catalog.json", era_catalog)
    print(
        f"Era catalog: schedules={len(guild_ex_schedules)}, chars={len(char_versions)}, "
        f"equips={len(equip_versions)}, amulets={len(amulet_versions)}, engages={len(engage_versions)}, "
        f"skill_costs={len(skill_costs)}, events={len(events_catalog)}"
    )

    jp_news_descs = load_official_jp_news_descriptions(char_names_jp)
    jp_gacha_ctx = load_official_jp_gacha_context(zf)

    # Load generated master_zh_tw.zip ItemList & ALL 6 fileInfo manifests for strict build-time gacha invariants
    valid_item_ids = None
    gen_tw_mzip = str(REPO / "generated" / "master" / "master_zh_tw.zip")
    if os.path.exists(gen_tw_mzip):
        with zipfile.ZipFile(gen_tw_mzip) as zgt:
            valid_item_ids = {r.get("ItemId", "").strip() for r in read_csv_dicts(zgt, "Item/ItemList.csv") if r.get("ItemId")}
    fileinfo_by_lang = {}
    for lang_k, suf_k in (("ja", "ja"), ("zh-TW", "zh_tw"), ("en", "en")):
        common_paths = None
        for plat_k in ("dgs", "winr"):
            gen_fi = str(REPO / "generated" / "asset_union" / f"fileInfo_{plat_k}_{suf_k}.json")
            if os.path.exists(gen_fi):
                fi_obj = json.load(open(gen_fi, "r", encoding="utf-8"))
                p_set = {e["Name"].lower() for e in fi_obj.get("List", []) if isinstance(e, dict) and e.get("Name")}
                assert len(p_set) > 40000, f"Unexpected fileInfo entry count for {gen_fi}: {len(p_set)}"
                common_paths = p_set if common_paths is None else (common_paths & p_set)
        fileinfo_by_lang[lang_k] = common_paths

    # Build trilingual /v1/master/load_master_data JSONs (all active gachas extended to 9999 + JP 4.5-4.23 NPicks + JP 5.1.0 master_reward)
    ml_by_lang = {}
    for lang, src in [("ja", TW_MASTER_LOAD), ("zh-TW", TW_MASTER_LOAD), ("en", EN_MASTER_LOAD)]:
        ml = build_master_load_for_lang(
            src, lang, all_main_ids, all_supp_ids, char_names_jp,
            jp_news_descs, gacha_pools, ratios_bundle,
            valid_item_ids=valid_item_ids,
            fileinfo_paths=fileinfo_by_lang.get(lang),
            jp_reward_csvs=jp_reward_csvs,
            jp_gacha_ctx=jp_gacha_ctx,
            gacha_rate_profiles=gacha_rate_profiles,
            first_table_to_group=first_table_to_group,
        )
        ml_by_lang[lang] = ml
        ml_pruned = dict(ml)
        ml_pruned["result"] = dict(ml["result"])
        ml_pruned["result"]["master_reward"], pr_stats = prune_master_reward_for_client(ml["result"]["master_reward"])
        print(
            f"  [master_reward prune {lang}] "
            f"rl {pr_stats['before']['reward_list']}->{pr_stats['after']['reward_list']}, "
            f"dec {pr_stats['before']['decision_reward_table']}->{pr_stats['after']['decision_reward_table']}, "
            f"rnd {pr_stats['before']['random_reward_table']}->{pr_stats['after']['random_reward_table']}, "
            f"disp {pr_stats['before']['display_reward_table']}->{pr_stats['after']['display_reward_table']} "
            f"(drop_with_3={pr_stats['drop_with_3_ids']})"
        )
        dump_json(f"master_load_{lang.lower().replace('-', '_')}.json", ml_pruned)

    # Build authoritative runtime catalogs for Go offline_core (rewards, gacha pricing/bonuses, fragments, curves, unlocks, shop, packs, missions)
    mg_built = ml_by_lang["zh-TW"]["result"]["master_gacha"]
    gacha_buttons = {}
    for btn in mg_built.get("gacha_button_setting", []):
        bid = (btn.get("button_id") or "").strip()
        if not bid:
            continue
        pr = btn.get("price") or {}
        gacha_buttons[bid] = {
            "roll_number": safe_int(btn.get("roll_number"), 1),
            "sheet_type": safe_int(pr.get("sheet_type"), 1),
            "master_id": (pr.get("master_id") or "").strip(),
            "amount": safe_int(pr.get("amount"), 0),
        }
    gacha_bonuses = {}
    for di in mg_built.get("gacha_detail_info", []):
        gid = (di.get("gacha_id") or "").strip()
        bset = (di.get("button_setting") or "").strip()
        br = di.get("bonus_reward") or []
        if gid and bset and br:
            items_b = []
            for b in br:
                mid = (b.get("master_id") or "").strip()
                amt = safe_int(b.get("amount"), 0)
                if mid and amt > 0:
                    items_b.append([safe_int(b.get("sheet_type"), 1), mid, amt])
            if items_b:
                gacha_bonuses[f"{gid}|{bset}"] = items_b

    # Authoritative gacha_id -> first_table_id map & SelectPick official display_parts metadata
    gacha_id_to_first_table = {}
    built_gid_to_group = {
        (gs_r.get("gacha_id") or "").strip(): (gs_r.get("gacha_group_id") or "").strip()
        for gs_r in mg_built.get("gacha_group_setting", [])
        if gs_r.get("gacha_id") and gs_r.get("gacha_group_id")
    }
    group_to_primary_ft = {}
    for bi in mg_built.get("gacha_base_info", []):
        gid = (bi.get("gacha_id") or "").strip()
        ft = (bi.get("first_table_id") or "").strip()
        if gid and ft:
            gacha_id_to_first_table[gid] = ft
            ggid = built_gid_to_group.get(gid) or gacha_id_to_group.get(gid, "")
            if ggid:
                gacha_id_to_group.setdefault(gid, ggid)
                first_table_to_group.setdefault(ft, ggid)
                if ft.startswith("First_"):
                    first_table_to_group.setdefault(ft[6:], ggid)
                group_to_primary_ft.setdefault(ggid, ft)

    dp_by_ft_lt = {}
    for dp in mg_built.get("providing_ratio_display_parts", []):
        ft = (dp.get("first_table_id") or "").strip()
        lt_nm = (dp.get("LotteryType") or "").strip()
        rar = safe_int(dp.get("rarity_type"), 0)
        if not ft or not lt_nm or rar not in (2, 3, 4):
            continue
        try:
            mv = float(dp.get("main_providing_ratio", "0") or 0)
            sv = float(dp.get("support_providing_ratio", "0") or 0)
        except Exception:
            mv, sv = 0.0, 0.0
        slot_dp = dp_by_ft_lt.setdefault(ft, {}).setdefault(lt_nm, {})
        if rar == 4:
            slot_dp["ssr_m"] = mv
            slot_dp["ssr_s"] = sv
        elif rar == 3:
            slot_dp["sr_m"] = mv
            slot_dp["sr_s"] = sv
        elif rar == 2:
            slot_dp["r_m"] = mv
            slot_dp["r_s"] = sv

    # Derive authoritative gacha_guarantees catalog from built master_gacha across all 6 official guarantee categories:
    #   1) slot_mode="all"     : 100% SSR banners (dp==[4], SSR-only pools, or 1-pull guaranteed-SSR banners)
    #   2) slot_mode="pity_100": 100th cumulative roll guaranteed SSR (Sp00016/19/23/26/29/33/34)
    #   3) slot_mode="last" + pickup_only=True : Step-Up Step5 guaranteed featured pickup SSR
    #   4) slot_mode="last" + unowned_first=True : 10th-slot guaranteed unowned SSR (fallback to any SSR if all owned)
    #   5) slot_mode="last" + role="main"|"support" : 10th-slot guaranteed SSR Main / Support
    #   6) slot_mode="last"    : 10th-slot guaranteed any SSR
    dp_rars_by_ft = {}
    for dp in mg_built.get("providing_ratio_display_parts", []):
        ft_d = (dp.get("first_table_id") or "").strip()
        rt_d = safe_int(dp.get("rarity_type"), 0)
        if ft_d and rt_d > 0:
            dp_rars_by_ft.setdefault(ft_d, set()).add(rt_d)
    det_by_gg = {}
    for di in mg_built.get("gacha_detail_info", []):
        gid = (di.get("gacha_id") or "").strip()
        ggid = built_gid_to_group.get(gid) or gacha_id_to_group.get(gid, "")
        if ggid:
            det_by_gg.setdefault(ggid, []).append(di)

    gacha_guarantees = {}
    for gg in mg_built.get("gacha_group", []):
        ggid = (gg.get("gacha_group_id") or "").strip()
        if not ggid or ggid == "Other_Tutorial1":
            continue
        name = (gg.get("name") or "").strip()
        desc = (gg.get("description") or "").strip()
        dets = det_by_gg.get(ggid, [])
        sales_texts = [(d.get("button_sales_text") or "").strip() for d in dets if (d.get("button_sales_text") or "").strip()]
        rolls = sorted({safe_int((gacha_buttons.get((d.get("button_setting") or "").strip()) or {}).get("roll_number"), 0) for d in dets} - {0})
        ft_p = group_to_primary_ft.get(ggid, "")
        dp_rars = sorted(dp_rars_by_ft.get(ft_p, set()))
        pool = gacha_pools.get(ggid, {})
        is_ssr_only = bool(pool.get("ssr")) and not pool.get("sr") and not pool.get("r")
        has_ssr_sales = any("SSR" in s for s in sales_texts)
        name_desc = f"{name} {desc}"

        # Ignore non-final steps of Step-Up banners (Step1/2/3/4 on 5-step, Step1/2/4/5 on 3-step)
        m_step = re.search(r"_step(\d+)$", ggid, re.I)
        if m_step:
            s_num = int(m_step.group(1))
            # Only final/guaranteed step has SSR sales text or SSR-only pool
            if not has_ssr_sales and not is_ssr_only and dp_rars != [4]:
                continue

        # Determine role constraint (Main-only / Support-only)
        role = ""
        if (
            any(("SSR主戰" in s or "主戰SSR" in s) for s in sales_texts)
            or any(k in name_desc for k in ("SSR主戰", "主戰SSR", "必出主戰SSR"))
            or (is_ssr_only and pool.get("ssr") and all(c in main_set_pool for c in pool["ssr"]) and not any(c in supp_set_pool for c in pool["ssr"]))
        ):
            role = "main"
        elif (
            any(("SSR後援" in s or "後援SSR" in s or "SSR支援" in s) for s in sales_texts)
            or any(k in name_desc for k in ("SSR後援", "後援SSR", "SSR支援", "支援SSR"))
            or (is_ssr_only and pool.get("ssr") and all(c in supp_set_pool for c in pool["ssr"]) and not any(c in main_set_pool for c in pool["ssr"]))
        ):
            role = "support"

        unowned_first = ("未持有" in name_desc or "未所持" in name_desc)
        pickup_only = False
        slot_mode = ""

        if dp_rars == [4] or is_ssr_only:
            slot_mode = "all"
            if ggid in ("Sp90036", "Sp90070"):
                pickup_only = True
        elif rolls == [1] and (has_ssr_sales or ggid in ("Other_Ticket_Gacha_SSR10_05", "ticket_SSR_10")):
            slot_mode = "all"
            if ggid == "Other_Ticket_Gacha_SSR10_05":
                pickup_only = True
        elif ("第100抽必中" in desc or "第100連必中" in desc) and not ggid.startswith("NPick"):
            slot_mode = "pity_100"
        elif m_step and s_num == 5 and has_ssr_sales:
            slot_mode = "last"
            pickup_only = bool(pool.get("pickups"))
        elif (
            has_ssr_sales
            or unowned_first
            or role in ("main", "support")
            or any(
                k in name_desc
                for k in (
                    "第10個角色必定是SSR",
                    "必中1個SSR",
                    "必中1隻SSR",
                    "必中1隻1SSR",
                    "必中1體SSR",
                    "必出1隻SSR",
                    "SSR必中",
                    "SSR角色必中",
                    "SSR角色1體確定",
                    "確定獲得1個SSR",
                )
            )
        ):
            if not ggid.startswith("NPick") and ggid != "Other_Ticket_Gacha_SSR10_29":
                slot_mode = "last"

        if slot_mode:
            gacha_guarantees[ggid] = {
                "slot_mode": slot_mode,
                "min_rarity": 4,
                "role": role,
                "unowned_first": unowned_first,
                "pickup_only": pickup_only,
            }
    print(f"Derived gacha_guarantees: {len(gacha_guarantees)} banners")

    select_pick_meta = {}
    for gg in mg_built.get("gacha_group", []):
        if gg.get("gacha_type") != 3:
            continue
        ggid = (gg.get("gacha_group_id") or "").strip()
        if not ggid:
            continue
        ft = group_to_primary_ft.get(ggid, "")
        cands = []
        seen_c = set()
        for mid in sel_by_gg.get(ggid, []):
            if mid not in seen_c:
                seen_c.add(mid)
                cands.append(mid)
        select_pick_meta[ggid] = {
            "select_limit": safe_int(gg.get("select_limit"), 2),
            "first_table_id": ft,
            "candidates": cands,
            "display_parts": dp_by_ft_lt.get(ft, {}),
        }

    # Compact reward engine tables from JP 5.1.0 Reward/*.csv
    rew_list_map = {}
    for r in jp_reward_csvs["reward_list"]:
        rid = (r.get("RewardId") or "").strip()
        rtid = (r.get("RewardTableId") or "").strip()
        if rid and rtid:
            rew_list_map.setdefault(rid, []).append([
                safe_int(r.get("RewardType"), 1),
                rtid,
                max(1, safe_int(r.get("LotteryCount"), 1)),
            ])
    rew_dec_map = {}
    for r in jp_reward_csvs["decision"]:
        rtid = (r.get("RewardTableId") or "").strip()
        mid = (r.get("RewardItemId") or "").strip()
        if rtid and mid:
            rew_dec_map.setdefault(rtid, []).append([
                safe_int(r.get("SheetType"), 1),
                mid,
                max(1, safe_int(r.get("Count"), 1)),
            ])
    rew_rnd_map = {}
    for r in jp_reward_csvs["random"]:
        rtid = (r.get("RewardTableId") or "").strip()
        mid = (r.get("RewardItemId") or "").strip()
        if rtid and mid:
            rew_rnd_map.setdefault(rtid, []).append([
                safe_int(r.get("SheetType"), 1),
                mid,
                max(1, safe_int(r.get("Count"), 1)),
                max(1, safe_int(r.get("Weight"), 1)),
            ])
    rew_box_map = {}
    for r in jp_reward_csvs["box"]:
        bid = (r.get("DropBoxId") or "").strip()
        mid = (r.get("RewardItemId") or "").strip()
        if bid and mid:
            rew_box_map.setdefault(bid, []).append([
                safe_int(r.get("SheetType"), 1),
                mid,
                max(1, safe_int(r.get("Count"), 1)),
                max(1, safe_int(r.get("Weight"), 1)),
            ])
    # Also map TW/EN-only reward entries from master_load into rew_list/rew_dec if missing from JP CSV
    mr_built = ml_by_lang["zh-TW"]["result"]["master_reward"]
    for x in mr_built.get("reward_list", []):
        rid = (x.get("reward_id") or "").strip()
        rtid = (x.get("reward_table_id") or "").strip()
        if rid and rtid and rid not in rew_list_map:
            rew_list_map.setdefault(rid, []).append([safe_int(x.get("reward_type"), 1), rtid, 1])
    for x in mr_built.get("decision_reward_table", []):
        rtid = (x.get("reward_id") or "").strip()
        rw = x.get("reward") or {}
        mid = (rw.get("master_id") or "").strip()
        if rtid and mid and rtid not in rew_dec_map:
            rew_dec_map.setdefault(rtid, []).append([safe_int(rw.get("sheet_type"), 1), mid, max(1, safe_int(rw.get("amount"), 1))])

    frag_by_char = {
        (r.get("CharacterId") or "").strip(): (r.get("ItemId") or "").strip()
        for r in frag_list_csv
        if (r.get("CharacterId") or "").strip() and (r.get("ItemId") or "").strip()
    }
    # Official duplicate-character fragment grant count from Character.csv FragmentCount (SSR=50, SR=20, R=5, starters/welfare=0)
    frag_by_character = {
        cid: safe_int(char_by_id[cid].get("FragmentCount"), 0)
        for cid in sorted(char_by_id.keys())
        if cid in main_init or cid in supp_init
    }
    frag_by_rarity = {"1": 0, "2": 5, "3": 20, "4": 50, "5": 50}

    curves = {
        "user_rank": sorted(
            [[safe_int(r.get("Lv"), 0), safe_int(r.get("NeedExp"), 0)] for r in user_rank_lv_csv if safe_int(r.get("Lv"), 0) > 0],
            key=lambda x: x[0],
        ),
        "char_lv_1": sorted(
            [[safe_int(r.get("Lv"), 0), safe_int(r.get("NeedExp"), 0)] for r in char_lv_csv if r.get("DefaultUnitType") == "1" and safe_int(r.get("Lv"), 0) > 0],
            key=lambda x: x[0],
        ),
        "char_lv_2": sorted(
            [[safe_int(r.get("Lv"), 0), safe_int(r.get("NeedExp"), 0)] for r in char_lv_csv if r.get("DefaultUnitType") == "2" and safe_int(r.get("Lv"), 0) > 0],
            key=lambda x: x[0],
        ),
        "favorite_lv": sorted(
            [[safe_int(r.get("Lv"), 0), safe_int(r.get("NeedExp"), 0)] for r in fav_lv_csv if safe_int(r.get("Lv"), 0) > 0],
            key=lambda x: x[0],
        ),
        "exp_materials": {
            (r.get("ItemId") or "").strip(): {
                "eq_type": safe_int(r.get("EquipmentLevelUp"), 0),
                "effect": safe_int(r.get("EffectValue"), 0),
                "gold_cost": safe_int((r.get("GoldCost") or "").split("x")[-1], 0) if "x" in (r.get("GoldCost") or "") else 0,
            }
            for r in mat_list_csv
            if (r.get("ItemId") or "").strip()
        },
    }

    release_contents_rules = []
    for r in rel_contents:
        no = safe_int(r.get("No"), 0)
        uc = safe_int(r.get("UnlockContent"), 0)
        if no > 0 and uc > 0:
            release_contents_rules.append({
                "no": no,
                "part": safe_int(r.get("PartId"), 0),
                "chapter": safe_int(r.get("ChapterId"), 0),
                "section": safe_int(r.get("SectionId"), 0),
                "rank": safe_int(r.get("PlayerRank"), 0),
                "unlock": uc,
            })

    shop_goods = {}
    for is_ev, rows_g in (
        (False, shop_goods_csv),
        (False, shop_guild_goods_csv),
        (True, shop_ev_goods_csv),
        (True, shop_re_goods_csv),
    ):
        for r in rows_g:
            if (r.get("Flag") or "True").strip().lower() == "false":
                continue
            gid = (r.get("GoodsId") or "").strip()
            iid = (r.get("ItemId") or "").strip()
            if not gid or not iid:
                continue
            shop_goods[gid] = {
                "shop_id": (r.get("ShopId") or "").strip(),
                "sheet_type": safe_int(r.get("SheetType"), 1),
                "item_id": iid,
                "count": max(1, safe_int(r.get("Count"), 1)),
                "cost": (r.get("Cost") or "").strip(),
                "limit": safe_int(r.get("Limit"), 0),
                "daily": safe_int(r.get("DailyLimit"), 0),
                "weekly": safe_int(r.get("WeeklyLimit"), 0),
                "monthly": safe_int(r.get("MonthlyLimit"), 0),
                "is_event": is_ev,
            }
    packs_map = {}
    for r in pack_item_csv:
        if (r.get("Flag") or "True").strip().lower() == "false":
            continue
        pid = (r.get("ItemId") or "").strip()
        oid = (r.get("OutputItemId") or "").strip()
        if pid and oid:
            packs_map.setdefault(pid, []).append([oid, max(1, safe_int(r.get("Count"), 1))])

    missions_catalog = {}
    for mtype, mrows in ((3, beg_missions), (2, norm_missions), (1, lim_missions)):
        for r in mrows:
            mid = (r.get("MissionId") or "").strip()
            if not mid:
                continue
            missions_catalog[mid] = {
                "group_id": (r.get("MissionGroupId") or "").strip(),
                "type": mtype,
                "content_type": safe_int(r.get("MissionContentType"), 0),
                "v1": (r.get("MissionValue1") or "").strip(),
                "v2": safe_int(r.get("MissionValue2"), 1),
                "reward_id": (r.get("RewardId") or "").strip(),
            }
    mission_total_rewards_catalog = {
        (r.get("BeginnerMissionTotalRewardId") or "").strip(): {
            "clear_count": safe_int(r.get("ClearCount"), 1),
            "reward_id": (r.get("RewardIdList") or "").strip(),
        }
        for r in beg_total_rewards
        if (r.get("BeginnerMissionTotalRewardId") or "").strip()
    }

    def _init_skills_for(cid):
        raw_sk = (char_by_id[cid].get("InitialSkillId") or "").strip()
        return [s for s in re.split(r"[,;\s]+", raw_sk) if s] if raw_sk else []

    joined_rewards = {}
    for r in joined_rewards_csv:
        cid = (r.get("CharacterID") or "").strip()
        iid = (r.get("ItemID") or "").strip()
        amt = safe_int(r.get("Amount"), 0)
        if cid and iid and amt > 0:
            joined_rewards[cid] = {"item_id": iid, "amount": amt}
    new_char_bonus_free_gem = safe_int(ground_rule_map.get("New_Acquisition_Character_Bonus_FreeGem"), 50)

    # Q1: Active campaign backend parameters (exact JP 5.1.0 CSV values)
    active_quest_camp_ids = {"408", "417", "418", "419"}
    active_q_camps = {}
    for r in quest_camp_csv:
        cid = (r.get("QuestCampaignId") or "").strip()
        if cid not in active_quest_camp_ids:
            continue
        ent = active_q_camps.setdefault(cid, {
            "id": cid,
            "name": (r.get("Name") or "").strip(),
            "description": (r.get("Description") or "").strip(),
            "banner_resource_id": (r.get("BannerResourceId") or "").strip(),
            "quest_index_resource_id": (r.get("QuestIndexResourceId") or "").strip(),
            "category": safe_int(r.get("Category"), 0),
            "campaign_content": safe_int(r.get("CampaignContent"), 0),
            "content_fixed_value": safe_int(r.get("ContentFixedValue"), 0),
            "category_filters": [],
        })
        cf = (r.get("CategoryFilter") or "").strip()
        if cf and cf not in ent["category_filters"]:
            ent["category_filters"].append(cf)
    active_rf_camps = {}
    for r in recv_frag_camp_csv:
        cid = (r.get("FragmentCampaignId") or "").strip()
        if cid == "15":
            active_rf_camps[cid] = {
                "id": cid,
                "name": (r.get("Name") or "").strip(),
                "description": (r.get("Description") or "").strip(),
                "banner_resource_id": (r.get("BannerResourceId") or "").strip(),
                "label_resource_id": (r.get("LabelResourceId") or "").strip(),
                "campaign_content": safe_int(r.get("CampaignContent"), 0),
                "content_fixed_value": safe_int(r.get("ContentFixedValue"), 0),
            }
    active_bg_camps = {}
    for r in bg_camp_csv:
        cid = (r.get("CampaignId") or "").strip()
        if cid == "100019":
            active_bg_camps[cid] = {
                "id": cid,
                "name": (r.get("Name") or "").strip(),
                "description": (r.get("Description") or "").strip(),
                "banner_resource_id": (r.get("BannerResourceId") or "").strip(),
                "quest_index_resource_id": (r.get("QuestIndexResourceId") or "").strip(),
                "category": safe_int(r.get("Category"), 0),
                "category_filter": (r.get("CategoryFilter") or "").strip(),
                "campaign_content": safe_int(r.get("CampaignContent"), 0),
                "content_fixed_value": safe_int(r.get("ContentFixedValue"), 0),
            }
    active_campaigns = {
        "quest_campaigns": active_q_camps,
        "receive_fragment_campaigns": active_rf_camps,
        "board_game_campaigns": active_bg_camps,
    }

    # Q3: Official LoginBonus catalog (LoginBonusList + LoginBonusSetting + resolved rewards)
    lb_days_by_gid = {}
    for r in login_bonus_set_csv:
        gid = (r.get("LoginBonusGroupId") or "").strip()
        day = safe_int(r.get("AppearNumber"), 0)
        rid = (r.get("RewardId") or "").strip()
        if not gid or day <= 0 or not rid:
            continue
        rewards_resolved = []
        for rt, rtid, lc in rew_list_map.get(rid, []):
            if rt == 1:
                for st, mid, cnt in rew_dec_map.get(rtid, []):
                    rewards_resolved.append({"sheet_type": st, "item_id": mid, "count": cnt * lc})
        lb_days_by_gid.setdefault(gid, []).append({
            "day": day,
            "reward_id": rid,
            "is_individual": (r.get("IsIndividual") or "").strip().lower() == "true",
            "rewards": rewards_resolved,
        })
    for gid in lb_days_by_gid:
        lb_days_by_gid[gid].sort(key=lambda x: x["day"])
    lb_groups = {}
    lb_permanent_ids = []
    for r in login_bonus_list_csv:
        gid = (r.get("LoginBonusGroupId") or "").strip()
        if not gid:
            continue
        start_s = (r.get("Start") or "").strip()
        end_s = (r.get("End") or "").strip()
        if not end_s or end_s.startswith(("2200", "9999")):
            lb_permanent_ids.append(gid)
        lb_groups[gid] = {
            "login_bonus_group_id": gid,
            "login_bonus_type": safe_int(r.get("LoginBonusType"), 0),
            "title": (r.get("Title") or "").strip(),
            "title_resource_id": (r.get("TitleResourceId") or "").strip(),
            "background_resource_id": (r.get("BackgroundResourceId") or "").strip(),
            "character_resource_id": (r.get("CharacterResourceId") or "").strip(),
            "start": start_s,
            "end": end_s,
            "order": safe_int(r.get("Order"), 0),
            "days": lb_days_by_gid.get(gid, []),
        }
    login_bonus_catalog = {
        "permanent_ids": lb_permanent_ids,
        "groups": lb_groups,
    }

    # D5: Official growth, cost, enchant, daily-limit & abyssal coin rules
    char_bl_rules = {}
    for r in char_bl_csv:
        ut = safe_int(r.get("DefaultUnitType"), 0)
        rar = safe_int(r.get("Rarity"), 0)
        bl_t = safe_int(r.get("BreakLimitType"), 0)
        if ut > 0 and rar > 0 and bl_t > 0:
            char_bl_rules.setdefault(f"{ut}_{rar}", {})[str(bl_t)] = safe_int(r.get("FragmentCount"), 0)

    cls_up_tag_map = {}
    for r in cls_up_cost_tag_csv:
        tag = (r.get("CostTag") or "").strip()
        iid = (r.get("ItemId") or "").strip()
        if tag and iid:
            cls_up_tag_map.setdefault(tag, []).append({
                "sheet_type": safe_int(r.get("SheetType"), 1),
                "item_id": iid,
                "count": safe_int(r.get("CostTagCount"), 0),
            })
    cls_up_costs = {}
    for r in cls_up_cost_csv:
        if (r.get("Flag") or "True").strip().lower() == "false":
            continue
        cid = (r.get("CostID") or "").strip()
        if not cid:
            continue
        tags = []
        for line in (r.get("CostTagList") or "").splitlines():
            s = line.strip()
            if s and "x" in s:
                tn, mult = s.rsplit("x", 1)
                tags.append({"cost_tag": tn.strip(), "count": safe_int(mult, 1), "candidates": cls_up_tag_map.get(tn.strip(), [])})
        cls_up_costs[cid] = {
            "tags": tags,
            "gold": parse_cost_items(r.get("CostGold")),
        }
    cls_back_tag_map = {}
    for r in cls_back_cost_tag_csv:
        tag = (r.get("ClassbackCostTag") or "").strip()
        iid = (r.get("ItemId") or "").strip()
        if tag and iid:
            cls_back_tag_map.setdefault(tag, []).append({
                "sheet_type": safe_int(r.get("SheetType"), 1),
                "item_id": iid,
                "count": safe_int(r.get("CostTagCount"), 0),
            })
    cls_back_costs = {}
    for r in cls_back_cost_csv:
        if (r.get("Flag") or "True").strip().lower() == "false":
            continue
        cid = (r.get("ClassbackCostID") or "").strip()
        if not cid:
            continue
        tags = []
        for line in (r.get("ClassbackCostTagList") or "").splitlines():
            s = line.strip()
            if s and "x" in s:
                tn, mult = s.rsplit("x", 1)
                tags.append({"cost_tag": tn.strip(), "count": safe_int(mult, 1), "candidates": cls_back_tag_map.get(tn.strip(), [])})
        cls_back_costs[cid] = {"tags": tags}

    tb_tag_map = {}
    for r in tb_node_req_tag_csv:
        tag = (r.get("CostTag") or "").strip()
        st = safe_int(r.get("SoldierType"), 0)
        iid = (r.get("ItemId") or "").strip()
        if tag and st > 0 and iid:
            tb_tag_map.setdefault(tag, {})[str(st)] = {
                "sheet_type": safe_int(r.get("SheetType"), 1),
                "item_id": iid,
                "count": safe_int(r.get("CostTagCount"), 1),
            }
    tb_node_lvup_costs = {}
    for r in tb_node_lvup_csv:
        if (r.get("Flag") or "True").strip().lower() == "false":
            continue
        nt = (r.get("NodeType") or "").strip()
        dct = (r.get("DefaultCharacterType") or "").strip()
        lv = safe_int(r.get("Lv"), 0)
        if not nt or not dct or lv <= 0:
            continue
        tags = []
        for line in (r.get("CostTagList") or "").splitlines():
            s = line.strip()
            if s and "x" in s:
                tn, mult = s.rsplit("x", 1)
                tn = tn.strip()
                tags.append({"cost_tag": tn, "count": safe_int(mult, 1), "by_soldier_type": tb_tag_map.get(tn, {})})
        tb_node_lvup_costs[f"{nt}_{dct}_{lv}"] = {
            "node_type": safe_int(nt, 0),
            "default_character_type": safe_int(dct, 0),
            "lv": lv,
            "tags": tags,
            "gold": parse_cost_items(r.get("CostGold")),
        }

    mb_node_costs = {}
    for r in mb_node_cost_csv:
        if (r.get("Flag") or "True").strip().lower() == "false":
            continue
        nid = (r.get("NodeId") or "").strip()
        nlv = safe_int(r.get("NodeLv"), 0)
        mat = (r.get("CostMaterial") or "").strip()
        cnt = safe_int(r.get("CostCount"), 0)
        if nid and nlv > 0 and mat and cnt > 0:
            mb_node_costs.setdefault(nid, {}).setdefault(str(nlv), []).append({"item_id": mat, "count": cnt})

    lm_nodes_rules = [
        {
            "group_id": safe_int(r.get("LegendMasteryGroupID"), 0),
            "node_id": safe_int(r.get("LegendMasteryNodeID"), 0),
            "effect_id": (r.get("LegendMasteryEffectID") or "").strip(),
            "max_lv": safe_int(r.get("NodeLvMAX"), 0),
            "request_group_id": safe_int(r.get("LegendMasteryRequestGroupID"), 0),
        }
        for r in lm_nodes_csv
        if safe_int(r.get("LegendMasteryGroupID"), 0) > 0 and safe_int(r.get("LegendMasteryNodeID"), 0) > 0
    ]
    lm_req_groups = {}
    for r in lm_req_group_csv:
        gid = safe_int(r.get("LegendMasteryRequestGroupID"), 0)
        lv = safe_int(r.get("LegendMasteryLv"), 0)
        if gid > 0 and lv > 0:
            lm_req_groups.setdefault(str(gid), {})[str(lv)] = {
                "legend_rune_amount": safe_int(r.get("LegendRuneAmount"), 0),
                "gold_amount": safe_int(r.get("GoldAmount"), 0),
            }
    lm_req_nodes = {
        str(safe_int(r.get("LegendMasteryNodeID"), 0)): [
            safe_int(x, 0) for x in re.split(r"[,;\s\n]+", (r.get("PremiseReleaseNode") or "").strip()) if x.strip()
        ]
        for r in lm_req_node_csv
        if safe_int(r.get("LegendMasteryNodeID"), 0) > 0
    }
    lm_master_rules = [
        {
            "lv": safe_int(r.get("MasterMasteryLevel"), 0),
            "master_rune_amount": safe_int(r.get("MasterRuneAmount"), 0),
            "gold_amount": safe_int(r.get("GoldAmount"), 0),
            "up_character_level_limit": safe_int(r.get("UpCharacterLevelLimit"), 0),
            "up_receivable_fragment_limit": safe_int(r.get("UpReceivableFragmentLimit"), 0),
            "all_stats_boost": safe_int(r.get("AllStatsBoost"), 0),
            "daily_ticket_gold_ex": safe_int(r.get("DailyItem_Ticket_Gold_EX"), 0),
            "up_normal_sub_quest_limit": safe_int(r.get("UpNormalSubQuestLimit"), 0),
            "up_normal_sub_adversary_quest_limit": safe_int(r.get("UpNormalSubAdversaryQuestLimit"), 0),
            "up_hard_sub_quest_limit": safe_int(r.get("UpHardSubQuestLimit"), 0),
            "up_hard_sub_adversary_quest_limit": safe_int(r.get("UpHardSubAdversaryQuestLimit"), 0),
            "up_star_force_skip_limit": safe_int(r.get("UpStarForceSkipLimit"), 0),
            "up_kongai_star_force_skip_limit": safe_int(r.get("UpkongaiStarForceSkipLimit"), 0),
            "up_class_challenge_skip_limit": safe_int(r.get("UpClassChallengeSkipLimit"), 0),
            "up_event_challenge_skip_limit": safe_int(r.get("UpEventChallengeSkipLimit"), 0),
            "up_re_event_skip_limit": safe_int(r.get("UpReEventSkipLimit"), 0),
        }
        for r in lm_master_csv
        if safe_int(r.get("MasterMasteryLevel"), 0) > 0
    ]
    lm_tenmei_meta = {
        str(safe_int(r.get("TenmeiMasteryGroup"), 0)): {
            "tenmei_type": safe_int(r.get("TenmeiType"), 0),
            "item_id": (r.get("itemID") or "").strip(),
        }
        for r in lm_tenmei_meta_csv
        if safe_int(r.get("TenmeiMasteryGroup"), 0) > 0
    }
    lm_tenmei_groups = {}
    for r in lm_tenmei_csv:
        gid = safe_int(r.get("TenmeiMasteryGroup"), 0)
        lv = safe_int(r.get("TenmeiMasteryLevel"), 0)
        if gid > 0 and lv > 0:
            lm_tenmei_groups.setdefault(str(gid), {})[str(lv)] = {
                "item_amount": safe_int(r.get("ItemAmount"), 0),
                "power_up_value": safe_int(r.get("PowerUpValue"), 0),
            }

    # Enchant & Amulet synthesis rules
    enchant_entries = {
        (r.get("EnchantID") or "").strip(): {
            "group_id": (r.get("EnchantgroupID") or "").strip(),
            "name": (r.get("Name") or "").strip(),
            "resource_id": (r.get("ResourceId") or "").strip(),
            "parts_type": safe_int(r.get("EquipmentPartsType"), 0),
            "items": [x.strip() for x in (r.get("EnchantItemList") or "").splitlines() if x.strip()],
        }
        for r in enchant_csv
        if (r.get("EnchantID") or "").strip()
    }
    enchant_costs = {
        str(safe_int(r.get("Rarity"), 0)): parse_cost_items(r.get("Cost"))
        for r in enchant_cost_csv
        if safe_int(r.get("Rarity"), 0) > 0
    }
    enchant_status_ranges = []
    for r in enchant_status_csv:
        grade = safe_int(r.get("Grade"), 0)
        pt = safe_int(r.get("EquipmentPartsType"), 0)
        if grade <= 0 or pt <= 0:
            continue
        affixes = {}
        for k, v in r.items():
            if k.startswith("Apply") and (v or "").strip().lower() == "true":
                base = k[5:]
                affixes[base] = {
                    "min": safe_float(r.get(f"{base}Min"), 0.0),
                    "max": safe_float(r.get(f"{base}Max"), 0.0),
                }
        enchant_status_ranges.append({"grade": grade, "parts_type": pt, "affixes": affixes})
    double_enchant_effects = {}
    for r in double_enchant_csv:
        eid = (r.get("EnchantID") or "").strip()
        if not eid:
            continue
        effs = {}
        for k, v in r.items():
            if k.startswith("ApplyUp") and (v or "").strip().lower() == "true":
                stat = k[7:]
                flat = safe_float(r.get(f"Up{stat}"), 0.0)
                pct = safe_float(r.get(f"Up{stat}Per"), 0.0)
                if flat != 0.0:
                    effs[stat] = flat
                if pct != 0.0:
                    effs[f"{stat}Per"] = pct
        double_enchant_effects[eid] = {
            "group_id": (r.get("EnchantgroupID") or "").strip(),
            "description": (r.get("SynergyTwoDescription") or "").strip(),
            "effects": effs,
        }
    quatro_enchant_effects = {
        (r.get("EnchantID") or "").strip(): (r.get("SkillGroupId") or "").strip()
        for r in quatro_enchant_csv
        if (r.get("EnchantID") or "").strip()
    }
    am_synth_costs = {
        str(safe_int(r.get("Rarity"), 0)): parse_cost_items(r.get("Cost"))
        for r in am_synth_cost_csv
        if safe_int(r.get("Rarity"), 0) > 0
    }
    am_grade_weights = {
        str(safe_int(r.get("Rarity"), 0)): {
            "1": safe_int(r.get("BeginnerGradeWeight"), 0),
            "2": safe_int(r.get("IntermediateGradeWeight"), 0),
            "3": safe_int(r.get("AdvancedGradeWeight"), 0),
            "4": safe_int(r.get("SpecialGradeWeight"), 0),
            "5": safe_int(r.get("SuperGradeWeight"), 0),
        }
        for r in am_grade_wt_csv
        if safe_int(r.get("Rarity"), 0) > 0
    }
    am_rnd_abilities = {}
    for r in am_rnd_ab_csv:
        agid = (r.get("AbilityGroupId") or "").strip()
        if agid:
            am_rnd_abilities.setdefault(agid, []).append({
                "status_type": safe_int(r.get("StatusType"), 0),
                "skill_group_id": (r.get("SkillGroupId") or "").strip(),
                "rate": safe_int(r.get("Rate"), 1),
            })
    am_skill_values = {}
    for r in am_skill_val_csv:
        sgid = (r.get("SkillGroupId") or "").strip()
        gr = safe_int(r.get("Grade"), 0)
        if sgid and gr > 0:
            am_skill_values.setdefault(sgid, {})[str(gr)] = {
                "step": safe_float(r.get("LotteryRange"), 1.0),
                "min": safe_float(r.get("EffectValueMin"), 0.0),
                "max": safe_float(r.get("EffectValueMax"), 0.0),
                "description": (r.get("EffectDescription") or "").strip(),
            }
    am_status_values = {}
    for r in am_status_val_csv:
        st = safe_int(r.get("StatusType"), 0)
        gr = safe_int(r.get("Grade"), 0)
        if st > 0 and gr > 0:
            am_status_values.setdefault(str(st), {})[str(gr)] = {
                "step": safe_float(r.get("LotteryRange"), 0.5),
                "min": safe_float(r.get("PerMin"), 0.0),
                "max": safe_float(r.get("PerMax"), 0.0),
                "description": (r.get("EffectDescription") or "").strip(),
            }

    fragment_exchange_rules = {
        str(safe_int(r.get("Rarity"), 0)): safe_int(r.get("FragmentCount"), 0)
        for r in frag_exch_csv
        if safe_int(r.get("Rarity"), 0) > 0
    }
    receive_fragment_limits = {
        (r.get("CharacterId") or "").strip(): {
            "receive_reward_id": (r.get("ReceiveRewardId") or "").strip(),
            "daily_receive_limit": safe_int(r.get("DailReceiveLimit") or r.get("DailyReceiveLimit"), 0),
        }
        for r in recv_frag_csv
        if (r.get("CharacterId") or "").strip()
    }
    quest_daily_clear_limits = [
        {
            "quest_type": safe_int(r.get("QuestType"), 0),
            "target_quest_group_set_ids": [x.strip() for x in re.split(r"[\r\n,;\s]+", (r.get("TargetQuestGroupSetIdList") or "").strip()) if x.strip()],
            "is_limit": (r.get("IsLimit") or "").strip().lower() == "true",
            "daily_group_set_clear_limit": safe_int(r.get("DailyGroupSetClearLimit"), 0),
        }
        for r in quest_daily_limit_csv
        if safe_int(r.get("QuestType"), 0) > 0
    ]
    quest_daily_reward_rules = [
        {
            "quest_type": safe_int(r.get("QuestType"), 0),
            "start_at": (r.get("StartAt") or "").strip(),
            "end_at": (r.get("EndAt") or "").strip(),
            "target_quest_group_set_ids": [x.strip() for x in re.split(r"[\r\n,;\s]+", (r.get("TargetQuestGroupSetIdList") or "").strip()) if x.strip()],
            "is_display": (r.get("IsDisplay") or "").strip().lower() == "true",
            "daily_reward_limit": safe_int(r.get("DailyRewardLimit"), 0),
            "daily_reward_coefficient": safe_int(r.get("DailyRewardCoefficient"), 1),
        }
        for r in daily_rewards_csv
        if safe_int(r.get("QuestType"), 0) > 0
    ]
    invasion_daily_limits = {
        str(safe_int(r.get("InvasionQuestType"), 0)): safe_int(r.get("LimitCount"), 0)
        for r in invasion_daily_limit_csv
        if safe_int(r.get("InvasionQuestType"), 0) > 0
    }
    abyssal_maze_coins = {}
    for r in abyss_quests_csv:
        qid = (r.get("QuestId") or "").strip()
        drid = (r.get("DropRewardId") or "").strip()
        if not qid or not drid:
            continue
        coin_amt = 0
        for rt, rtid, lc in rew_list_map.get(drid, []):
            if rt == 1:
                for _st, mid, cnt in rew_dec_map.get(rtid, []):
                    if mid == "Item_Currency_AbyssCoin":
                        coin_amt += cnt * lc
        if coin_amt > 0:
            abyssal_maze_coins[qid] = coin_amt

    gr_export_keys = (
        "PossibleEngageCharaLimitBreakCount",
        "PossibleEngageCharaClassUpCount",
        "Fragment_Receive_Today_Receivable_Count",
        "Fragment_Receive_Favorability_Level",
        "CharaFavorite",
        "CharaFavoriteLvMax",
        "CharaLimitBrakeMax",
        "EquipmentLvMax",
        "EquipmentLimitBrakeMax",
        "EquipmentEnchantSlotMax",
        "EquipmentPossessionLimit",
        "Shop_TimeUpdate_Stone_Cost",
        "Shop_TimeUpdate_UpdateLimit",
        "New_Acquisition_Character_Bonus_Fragment",
        "New_Acquisition_Character_Bonus_FreeGem",
        "Present_NewCharacterFragment_DaysLimit",
        "StarInitialCountOfRarity_N",
        "StarInitialCountOfRarity_R",
        "StarInitialCountOfRarity_SR",
        "StarInitialCountOfRarity_SSR",
        "StarInitialCountOfRarity_UR",
        "StarInitialCountOfRarity_Equipment_N",
        "StarInitialCountOfRarity_Equipment_R",
        "StarInitialCountOfRarity_Equipment_SR",
        "StarInitialCountOfRarity_Equipment_SSR",
        "StarInitialCountOfRarity_Equipment_UR",
        "First_Amulet_Release_Class_Level",
        "Second_Amulet_Release_Class_Level",
        "Regular_Dice_Receive_Today_Receivable_Count",
        "Limited_Dice_Receive_Today_Receivable_Count",
        "ClassBack_Admit_Step",
        "ClassBack_Endpoint",
        "ClassUp_Caution_Rank",
        "LegendMastery_UseRune",
        "LegendMastery_UseSubItem",
        "MasterMastery_UseRune",
        "MasterMastery_UseSubItem",
        "tenmeiMastery_MAXLevel",
        "UserRank_To_Gold_Rate",
        "Friend_Coin_Daily_Limit",
        "DropRate_By_LimitBreakCount",
    )
    gr_export = {}
    for gk in gr_export_keys:
        if gk in ground_rule_map:
            v = ground_rule_map[gk]
            gr_export[gk] = safe_int(v, 0) if re.fullmatch(r"-?\d+", v) else v

    growth_rules = {
        "character_break_limit": char_bl_rules,
        "class_up": {"costs": cls_up_costs, "back_costs": cls_back_costs},
        "training_board": {"node_level_up": tb_node_lvup_costs},
        "memory_book": {"node_costs": mb_node_costs},
        "legend_mastery": {
            "nodes": lm_nodes_rules,
            "request_groups": lm_req_groups,
            "request_nodes": lm_req_nodes,
            "master_mastery": lm_master_rules,
            "tenmei_mastery": lm_tenmei_meta,
            "tenmei_groups": lm_tenmei_groups,
        },
        "enchant": {
            "enchants": enchant_entries,
            "costs": enchant_costs,
            "status_ranges": enchant_status_ranges,
            "double_effects": double_enchant_effects,
            "quatro_effects": quatro_enchant_effects,
            "amulet_synthesis_costs": am_synth_costs,
            "amulet_grade_weights": am_grade_weights,
            "amulet_random_abilities": am_rnd_abilities,
            "amulet_skill_values": am_skill_values,
            "amulet_status_values": am_status_values,
        },
        "fragment_exchange": fragment_exchange_rules,
        "receive_fragment_limits": receive_fragment_limits,
        "ground_rule": gr_export,
        "quest_daily_limits": {
            "clear_limits": quest_daily_clear_limits,
            "daily_rewards": quest_daily_reward_rules,
            "invasion_limits": invasion_daily_limits,
        },
        "abyssal_maze_coins": abyssal_maze_coins,
    }

    # Compact game catalog for runtime server logic (gacha rolling, quest rewards, character creation, board game, abyssal maze, slot, tutorial, exact status engine)
    catalog = {
        "main_chars": {
            cid: {
                "name": char_names_jp.get(cid, cid),
                "rarity": char_rarity.get(cid, 4),
                "initial_skills": _init_skills_for(cid),
                "init": main_init[cid],
            }
            for cid in all_main_ids
        },
        "support_chars": {
            cid: {
                "name": char_names_jp.get(cid, cid),
                "rarity": char_rarity.get(cid, 4),
                "initial_skills": _init_skills_for(cid),
                "init": supp_init[cid],
            }
            for cid in all_supp_ids
        },
        "global_pools": {"ssr": global_ssr, "sr": global_sr, "r": global_r},
        "gacha_pools": gacha_pools,
        "gacha_rate_profiles": gacha_rate_profiles,
        "gacha_id_to_group": gacha_id_to_group,
        "gacha_id_to_first_table": gacha_id_to_first_table,
        "first_table_to_group": first_table_to_group,
        "select_pick_meta": select_pick_meta,
        "gacha_guarantees": gacha_guarantees,
        "gacha_buttons": gacha_buttons,
        "gacha_bonuses": gacha_bonuses,
        "joined_rewards": joined_rewards,
        "new_char_bonus_free_gem": new_char_bonus_free_gem,
        "fragments": {"by_char": frag_by_char, "by_character": frag_by_character, "by_rarity": frag_by_rarity},
        "equipment_catalog": equipment_catalog,
        "amulet_catalog": amulet_catalog,
        "active_campaigns": active_campaigns,
        "login_bonus_catalog": login_bonus_catalog,
        "growth_rules": growth_rules,
        "quests": quest_catalog,
        "rewards": {"list": rew_list_map, "decision": rew_dec_map, "random": rew_rnd_map, "box": rew_box_map},
        "curves": curves,
        "release_contents": release_contents_rules,
        "shop_goods": shop_goods,
        "packs": packs_map,
        "missions": missions_catalog,
        "mission_total_rewards": mission_total_rewards_catalog,
        "char_stories": {cid: [s["StoryID"] for s in stories if s.get("CharacterID") == cid] for cid in (all_main_ids + all_supp_ids)},
        "board_game_2026_10": bg_2026_10_spaces,
        "board_game_2026_10_total_rewards": bg_2026_10_total_rewards,
        "equip_max_exp": {str(k): v for k, v in eq_max_exp_by_rarity.items()},
        "amulet_max_exp": {str(k): v for k, v in am_max_exp_by_rarity.items()},
        "equip_lv_exp": eq_lv_exp_by_rarity,
        "amulet_lv_exp": am_lv_exp_by_rarity,
        "master_rank_jewels": master_rank_jewels,
        "tutorial_savepoints": tutorial_savepoints,
        "abyssal_maze": abyssal_maze_catalog,
        "slot": slot_catalog,
        "status_tables": status_tables,
    }
    assert catalog["quests"]["Main_001_01_m"]["player_exp"] == 10, "Main_001_01_m player_exp mismatch"
    assert catalog["quests"]["Sub_01_01_Normal_b"]["gold"] == 367, "Sub_01_01_Normal_b gold mismatch"
    assert catalog["gacha_buttons"]["無償魔宝石_10回引く"]["amount"] == 3000, "Gacha 10-roll button price mismatch"
    for _free_bid in (
        "4周年無料10連_10回引く_4.2.0",
        "れじぇくろ！1日1回SSR1体確定10連_10回引く_4.24.0",
        "無料1連_1回引く_旧正月2023",
        "無料10連_10回引く",
    ):
        _fb = catalog["gacha_buttons"].get(_free_bid) or {}
        assert _fb.get("master_id") == "Item_Stone_Free" and _fb.get("amount") == 0, (
            f"Top free gacha button {_free_bid} must be zero-cost Item_Stone_Free, got {_fb}"
        )
    assert len(catalog["shop_goods"]) > 15000, f"Unexpected shop_goods size: {len(catalog['shop_goods'])}"
    assert len(catalog["joined_rewards"]) == 400, f"Unexpected joined_rewards size: {len(catalog['joined_rewards'])}"
    assert catalog["joined_rewards"]["Ch002700103"]["item_id"] == "Item_rune_master_01"
    assert catalog["new_char_bonus_free_gem"] == 50, "New_Acquisition_Character_Bonus_FreeGem mismatch"
    assert catalog["gacha_id_to_first_table"]["SelectPick00122_1"] == "First_SelectPick00122_01"
    assert "pickups" not in catalog["gacha_pools"]["SelectPick00122"], "SelectPick00122 must not pre-bake pickups"
    assert len(catalog["gacha_pools"]["SelectPick00122"]["ssr"]) == 30, (
        f"SelectPick00122 expected 30 summer limited SSRs, got {len(catalog['gacha_pools']['SelectPick00122']['ssr'])}"
    )
    assert len(catalog["select_pick_meta"]) >= 230, f"Unexpected select_pick_meta count: {len(catalog['select_pick_meta'])}"
    for _sp_ggid, _sp_meta in catalog["select_pick_meta"].items():
        assert "pickups" not in catalog["gacha_pools"].get(_sp_ggid, {}), f"SelectPick {_sp_ggid} must not pre-bake pickups"
        _req_lts = ("Main", "Support") if _sp_meta["select_limit"] == 1 else ("MainSupport", "MainMain", "SupportSupport")
        for _lt in _req_lts:
            _dp_e = _sp_meta["display_parts"].get(_lt) or {}
            assert _dp_e.get("ssr_m", 0) > 0 and _dp_e.get("ssr_s", 0) > 0, (
                f"SelectPick {_sp_ggid} missing SSR display_parts for {_lt}: {_dp_e}"
            )
    # Hard build-time assertions: ZERO non-gacha Rarity=6 starters (Ch000100101 / Ch000200102) in ANY gacha pool or ratio table
    for _bad_cid in ("Ch000100101", "Ch000200102"):
        assert _bad_cid not in global_ssr and _bad_cid not in global_sr and _bad_cid not in global_r
        for _ggid, _gp in gacha_pools.items():
            for _bk in ("pickups", "ssr", "sr", "r"):
                assert _bad_cid not in (_gp.get(_bk) or ()), f"Non-gacha {_bad_cid} leaked into gacha_pools[{_ggid}].{_bk}"
        for _ft, _rb in ratios_bundle.items():
            for _it in (_rb.get("items") or []):
                assert ((_it.get("item_format") or {}).get("master_id", "")) != _bad_cid, f"Non-gacha {_bad_cid} in ratios_bundle[{_ft}]"
    # Historical era restoration & official rate invariants
    assert len(global_ssr) == 124 and len(global_sr) == 22 and len(global_r) == 19
    assert 15 <= len(gacha_pools["NPick00001"]["ssr"]) <= 21, f"NPick00001 v1.0.0 expected launch permanent SSRs, got {len(gacha_pools['NPick00001']['ssr'])}"
    assert len(gacha_pools["NPick00001"]["sr"]) == 22 and len(gacha_pools["NPick00001"]["r"]) == 19
    assert len(gacha_pools["NPick00001"]["ssr"]) < len(gacha_pools["NPick00100"]["ssr"]) < len(gacha_pools["NPick00297"]["ssr"])
    assert 20 <= len(gacha_pools["Sp90003"]["ssr"]) < 90, f"Sp90003 v1.22.0 expected era-gated permanent SSRs, got {len(gacha_pools['Sp90003']['ssr'])}"
    assert len(gacha_pools["Sp90070"]["ssr"]) == 2 and not gacha_pools["Sp90070"].get("sr"), "Sp90070 must stay 2 Fafnirs SSR-only"
    assert gacha_rate_profiles["Sp90002"]["ssr_total"] == 6.0 and gacha_rate_profiles["Sp90002"]["sr_m"] == 10.0
    assert gacha_rate_profiles["NPick00203"]["pu_weights"].get("Ch002204101") == 1.6 or 1.6 in gacha_rate_profiles["NPick00203"]["pu_weights"].values()
    assert sorted(gacha_rate_profiles["NPick00203"]["pu_weights"].values()) == [0.8, 1.6]
    assert sorted(gacha_rate_profiles["NPick00109"]["pu_weights"].values()) == [0.45, 0.45, 1.5]
    assert len(gacha_pools["SelectPick00138"]["ssr"]) < 60, f"SelectPick00138 must reuse frozen seasonal table, got {len(gacha_pools['SelectPick00138']['ssr'])}"
    perm_sr_set = set(perm_sr_all)
    for _ggid, _gp in gacha_pools.items():
        if _ggid in gacha_rate_profiles and _gp.get("pickups") and (_gp.get("sr") or _gp.get("r")):
            _pus = set(_gp["pickups"])
            assert any(c not in _pus and c in main_set_pool for c in _gp.get("ssr", ())), f"{_ggid} missing non-PU Main SSR"
            assert any(c not in _pus and c in supp_set_pool for c in _gp.get("ssr", ())), f"{_ggid} missing non-PU Support SSR"
        if _ggid in gacha_rate_profiles and _gp.get("sr"):
            assert set(_gp["sr"]).issubset(perm_sr_set), f"{_ggid} leaked non-permanent/welfare SR"
    assert len(gacha_guarantees) >= 80, f"Unexpected gacha_guarantees count: {len(gacha_guarantees)}"
    assert gacha_guarantees["Special_Chara1"]["slot_mode"] == "last"
    assert gacha_guarantees["Sp99999"]["slot_mode"] == "last"
    assert gacha_guarantees["Sp90005"]["slot_mode"] == "last"
    assert gacha_guarantees["Sp90009"]["slot_mode"] == "last"
    assert gacha_guarantees["Sp90050"]["slot_mode"] == "last" and gacha_guarantees["Sp90050"]["unowned_first"] is True
    assert gacha_guarantees["Sp90003"]["slot_mode"] == "last" and gacha_guarantees["Sp90003"]["unowned_first"] is True
    assert gacha_guarantees["Sp00004"]["role"] == "main" and gacha_guarantees["Sp00005"]["role"] == "support"
    assert gacha_guarantees["Sp90027_Step5"]["slot_mode"] == "last" and gacha_guarantees["Sp90027_Step5"]["pickup_only"] is True
    assert gacha_guarantees["Sp90070"]["slot_mode"] == "all" and gacha_guarantees["Sp90070"]["pickup_only"] is True
    assert gacha_guarantees["Sp90036"]["slot_mode"] == "all" and gacha_guarantees["Sp90036"]["pickup_only"] is True
    assert gacha_guarantees["Other_Ticket_Gacha_SSR_02"]["slot_mode"] == "all" and gacha_guarantees["Other_Ticket_Gacha_SSR_02"]["role"] == "main"
    assert gacha_guarantees["Other_Ticket_Gacha_SSR_03"]["slot_mode"] == "all" and gacha_guarantees["Other_Ticket_Gacha_SSR_03"]["role"] == "support"
    assert gacha_guarantees["Sp00016"]["slot_mode"] == "pity_100"
    assert gacha_guarantees["Sp00019"]["slot_mode"] == "pity_100"
    assert "Sp90027_Step1" not in gacha_guarantees and "Sp90027_Step4" not in gacha_guarantees
    assert "NPick00270" not in gacha_guarantees

    # Wave 1A official seed & catalog invariants (D1, D2, Q1, Q3, Q5, D5)
    assert len(catalog["equipment_catalog"]) == 420, f"Expected 420 equipments, got {len(catalog['equipment_catalog'])}"
    assert len(catalog["amulet_catalog"]) == 24, f"Expected 24 amulets, got {len(catalog['amulet_catalog'])}"
    assert catalog["equipment_catalog"]["Item_Equipment_R_01"]["max_status"] == {
        "Hp": 267, "PhysicalAttack": 65, "PhysicalDefence": 0,
        "MagicalAttack": 65, "MagicalDefence": 0, "Technique": 0, "PhysicalAndMagicalAttack": 0,
    }, f"Bad Item_Equipment_R_01 max_status: {catalog['equipment_catalog']['Item_Equipment_R_01']['max_status']}"
    assert catalog["equipment_catalog"]["Item_Equipment_R_01"]["initial_break_limit"] == 1
    assert catalog["equipment_catalog"]["Item_Equipment_SSR_0102"]["initial_break_limit"] == 2
    assert catalog["equipment_catalog"]["Item_Equipment_R_16"]["max_status"]["Hp"] == 0, "Event fodder R_16 must have 0 HP"
    assert catalog["fragments"]["by_rarity"] == {"1": 0, "2": 5, "3": 20, "4": 50, "5": 50}
    assert len(catalog["fragments"]["by_character"]) == len(all_main_ids) + len(all_supp_ids)
    assert catalog["fragments"]["by_character"]["Ch000100101"] == 0
    assert fresh_data["result"]["ItemList"]["EquipmentList"] == []
    assert fresh_data["result"]["ItemList"]["amulet_list"] == []
    assert fresh_data["result"]["UserData"]["profileMessage"] == ""
    assert not any(x["master_item_id"] == "Item_MyPageBGM_0000" for x in fresh_data["result"]["ItemList"]["AllItemList"])
    assert fresh_data["result"]["freeStoneBalance"] == 0
    assert fresh_data["result"]["paidStoneBalance"] == 999999
    assert fresh_data["result"]["UserData"]["stamina"] == 9999
    assert set(full_data["result"]["contents_release_read_list"]) == {safe_int(r.get("UnlockContent")) for r in rel_contents if safe_int(r.get("UnlockContent")) > 0}
    assert all(k in catalog["active_campaigns"]["quest_campaigns"] for k in ("408", "417", "418", "419"))
    assert "15" in catalog["active_campaigns"]["receive_fragment_campaigns"]
    assert catalog["active_campaigns"]["board_game_campaigns"]["100019"]["content_fixed_value"] == 3
    assert len(catalog["login_bonus_catalog"]["groups"]["20210527_0000"]["days"]) == 14
    assert len(catalog["login_bonus_catalog"]["groups"]["LoginBonusEvent_20260203_0000"]["days"]) == 10
    assert len(catalog["growth_rules"]["abyssal_maze_coins"]) == 733
    assert catalog["growth_rules"]["ground_rule"]["PossibleEngageCharaLimitBreakCount"] == 5
    assert catalog["growth_rules"]["ground_rule"]["Fragment_Receive_Today_Receivable_Count"] == 9
    assert catalog["growth_rules"]["ground_rule"]["Shop_TimeUpdate_Stone_Cost"] == 5
    assert catalog["growth_rules"]["ground_rule"]["New_Acquisition_Character_Bonus_Fragment"] == 20
    # Zero dangling item references across equipment/amulet catalogs & login bonus rewards
    _all_valid_items = {it.get("ItemId", "").strip() for it in items if it.get("ItemId", "").strip()}
    for _eqk, _eqv in catalog["equipment_catalog"].items():
        for _blc in _eqv["break_limit_costs"].values():
            for _ci in _blc["cost"] + _blc["substitutable_cost"]:
                assert _ci["item_id"] in _all_valid_items, f"Dangling eq break cost item {_ci['item_id']} in {_eqk}"
        for _eid in _eqv["enchant_pool"]:
            assert _eid in catalog["growth_rules"]["enchant"]["enchants"], f"Dangling enchant {_eid} in {_eqk}"
    for _amk, _amv in catalog["amulet_catalog"].items():
        for _blc in _amv["break_limit_costs"].values():
            for _ci in _blc["cost"] + _blc["substitutable_cost"]:
                assert _ci["item_id"] in _all_valid_items, f"Dangling am break cost item {_ci['item_id']} in {_amk}"
    for _lbid in catalog["login_bonus_catalog"]["permanent_ids"]:
        for _day in catalog["login_bonus_catalog"]["groups"][_lbid]["days"]:
            for _rw in _day["rewards"]:
                if _rw["sheet_type"] == 1:
                    assert _rw["item_id"] in _all_valid_items, f"Dangling login bonus item {_rw['item_id']} in {_lbid}"
    dump_json("game_catalog.json", catalog)

    gacha_index = build_gacha_index(
        zf=zf,
        tw_mzip=tw_mzip,
        en_mzip=en_mzip,
        ml_by_lang=ml_by_lang,
        gacha_pools=gacha_pools,
        char_versions=char_versions,
        char_by_id=char_by_id,
        jp_items_csv=items,
        pool_ver_by_gg=pool_ver_by_gg,
    )
    dump_json("gacha_index.json", gacha_index)

    editor_catalog = build_editor_catalog(
        zf=zf,
        tw_mzip=gen_tw_mzip if os.path.exists(gen_tw_mzip) else tw_mzip,
        en_mzip=str(REPO / "generated" / "master" / "master_en.zip")
        if (REPO / "generated" / "master" / "master_en.zip").exists()
        else en_mzip,
        all_main_ids=all_main_ids,
        all_supp_ids=all_supp_ids,
        char_by_id=char_by_id,
        char_versions=char_versions,
        engaged_set=set(engaged_ids),
        rel_contents=rel_contents,
        jp_items_csv=items,
        frag_by_char=frag_by_char,
    )
    dump_json("editor_catalog.json", editor_catalog)

    # Build trilingual announcements (official JP rescued 2026-12-22 + official TW + official EN)
    for lang, src in [("ja", JP_ANN), ("zh-TW", TW_ANN), ("en", EN_ANN)]:
        an = build_announcements(src, lang)
        if lang == "ja":
            jp_parts = an.get("result", {}).get("announce_list", {}).get("announce_parts_list", [])
            assert len(jp_parts) == 7, f"Expected 7 official JP announcements, got {len(jp_parts)}"
            for p_it in jp_parts:
                assert "/notification/ja/notification.legend-clover.net/" in (p_it.get("url") or ""), f"Bad JP ann URL: {p_it.get('url')}"
                assert not _TW_ONLY_RE.search(p_it.get("title") or ""), f"TW char in JP announcement: {p_it.get('title')}"
        dump_json(f"announcements_{lang.lower().replace('-', '_')}.json", an)

    print("ALL SERVER SEEDS BUILT SUCCESSFULLY!")


if __name__ == "__main__":
    main()
