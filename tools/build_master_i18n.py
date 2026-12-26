#!/usr/bin/env python3
"""
Build trilingual 5.1.0 Master Data ZIP archives (master_ja.zip, master_zh_tw.zip, master_en.zip)
for Legend Clover X v6 Offline Edition.

Strategy:
  - Base schema & rows: JP 5.1.0 (410 CSVs, all 883 characters, 126 events, 498 main quests,
    1,295 character stories, 1,465 engages, 21 oracle liberators, 13 abyssal mazes).
  - Localization merge (zh-TW / en):
      For every table that has official TW/EN translations, merge ONLY verified text columns
      by exact primary/composite key. Rows introduced in JP 5.1.0's 9-month lead automatically
      fall back to original Japanese text.
      For Skill/SkillList*.csv, merge ONLY text setting types (Name/Explanation) so zero
      gameplay formula parameters are ever altered.
  - Infinite offline availability:
      Extend active schedule/event/shop/mission/item End dates to 9999-12-30 23:59:59
      (preserving original '-' vs '/' format and leaving deliberately disabled End < Start
      sentinel rows untouched).
  - Encryption:
      Standard ZipCrypto with official MasterDataExtractor password: ajR%Lv3x-_6W$c@E
      Verified round-trip via Python zipfile decryption.
"""
import csv
import hashlib
import io
import json
import os
import re
import struct
import zipfile
import zlib

from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE_ROOT = os.path.join(_archive_env if _archive_env else str(REPO.parent / "archive"), "server_data")
JP_ZIP = os.path.join(ARCHIVE_ROOT, "jp/master_jp_bc7b8e3c-061c-4342-9c53-29eface791f0.zip")
TW_ZIP = os.path.join(ARCHIVE_ROOT, "master/apk1_cf_7228da0b-c556-4026-b1bc-a1b390d289e9.zip")
EN_ZIP = os.path.join(ARCHIVE_ROOT, "en/master_en_7228da0b-c556-4026-b1bc-a1b390d289e9.zip")

OUT_DIR = str(REPO / "generated" / "master")
PW = b"ajR%Lv3x-_6W$c@E"

# Language slot indices used to derive deterministic content-hashed UUIDv4 MasterDataVersionGuids
# so any CSV fix automatically invalidates Unity's cached MasterData on upgrade.
LANG_SLOT_INDEX = {
    "ja": 1,
    "zh-TW": 2,
    "en": 3,
}

# Explicit, verified table localization rules:
#   table_rel_path -> (key_columns_tuple, text_columns_tuple)
# Tables NOT listed here are pure numeric/logic/ID tables and remain 100% JP 5.1.0 untouched.
TABLE_RULES = {
    "AbyssalMaze/AbyssalMaze.csv": (("AbyssalMazeId",), ("SpecialBoostedDescription", "RewardObtainmentText")),
    "AbyssalMaze/BuffEffectCategory.csv": (("BuffEffectCategoryGroupId",), ("BuffEffectCategoryText",)),
    "AbyssalMaze/TenmeiBuff.csv": (("SeasonId",), ("DisplayText",)),
    "BattleCommon/Terrain.csv": (("Id",), ("Name",)),
    "BattleCondition/DefaultCondition.csv": (("BattleConditionID", "Index"), ("Explanation",)),
    "BattleCondition/LoseCondition.csv": (("BattleID", "Index"), ("Explanation",)),
    "BattleCondition/TrialCondition.csv": (("BattleID", "Index"), ("Explanation",)),
    "BattleCondition/WinCondition.csv": (("BattleID", "Index"), ("Explanation",)),
    "BoardGame/BoardGameCampaign.csv": (("CampaignId",), ("Name", "Description")),
    "BoardGame/BoardGameData.csv": (("BoardGameId",), ("BoardGameName",)),
    "BoardGame/BoardGameEventData.csv": (("InvokedEventId",), ("Name", "Text")),
    "Character/Character.csv": (("CharacterID",), ("CharacterName", "Explanation")),
    "Character/CharacterProfileText.csv": (("CharacterID", "Index"), ("ProfileText",)),
    "Character/CharacterVoice.csv": (("CharacterID", "CueName"), ("VoiceName", "VoiceText", "VoiceText2")),
    "Chat/PublicChatRoom.csv": (("Id",), ("Title",)),
    "ClassUp/ClassUpLevelParameter.csv": (("CharacterType", "SoldierType", "Level"), ("ClassName", "EffectDescription")),
    "Engage/EngageSkill.csv": (("CharacterID", "BeforeSkillGroupID", "AfterSkillGroupID"), ("EffectDescription",)),
    "EquipmentEnchant/AmuletSkillValue.csv": (("Grade", "SkillGroupId"), ("EffectDescription",)),
    "EquipmentEnchant/AmuletStatusValue.csv": (("Grade", "StatusType"), ("EffectDescription",)),
    "EquipmentEnchant/DoubleEnchantEffect.csv": (("EnchantID",), ("SynergyTwoDescription",)),
    "EquipmentEnchant/Enchant.csv": (("EnchantID",), ("Name",)),
    "Event/Event.csv": (("EventId",), ("EventName",)),
    "Event/ReEventGroup.csv": (("EventId",), ("ReleaseDateText", "Summary", "ReleaseGroupDateText")),
    "FooterCategoryNotice/FooterCategoryNotice.csv": (("Id",), ("Text",)),
    "ForceType/ForceType.csv": (("ForceType",), ("Name", "Description")),
    "ForceType/SupportType.csv": (("SupportType",), ("Name", "Description")),
    "ForceType/TenmeiType.csv": (("TenmeiType",), ("Name", "Description")),
    "GroundRule/DownloadTips.csv": (("__ROW_INDEX__",), ("Title", "Message")),
    "GroundRule/GroundRule.csv": (("RuleName",), ("Value",)),
    "GroundRule/TextRule.csv": (("RuleName",), ("RuleText",)),
    "Guild/GuildRoll.csv": (("RollId",), ("RollName",)),
    "Guild/GuildSymbolCharacter.csv": (("ForceType",), ("Name",)),
    "Item/HowToGetByItem.csv": (("ItemId",), ("HowToGet",)),
    "Item/HowToGetByItemMiddleType.csv": (("ItemMiddleType",), ("HowToGet",)),
    "Item/ItemList.csv": (("ItemId",), ("Name", "Description")),
    "Item/PlayerIconFrameList.csv": (("ItemId",), ("ConditionDescription",)),
    "LoginBonus/LoginBonusList.csv": (("LoginBonusGroupId",), ("Title",)),
    "MasterRank/MasterRankCost.csv": (("CostId",), ("Name",)),
    "MasterRank/MasterRankIndex.csv": (("MasterRankId",), ("IndexName",)),
    "MemoryBook/MemoryBook.csv": (("BookId",), ("BookName", "BookLevelName")),
    "MemoryBook/MemoryBookNode.csv": (("NodeId",), ("NodeName",)),
    "MemoryBook/MemoryBookPage.csv": (("BookId", "PageType"), ("PageName",)),
    "Mission/BeginnerMissionContent.csv": (("MissionId",), ("MissionDescription",)),
    "Mission/LimitedMission.csv": (("MissionGroupId",), ("MissionGroupName", "VoiceText")),
    "Mission/LimitedMissionContent.csv": (("MissionId",), ("MissionDescription",)),
    "Mission/NormalMissionContent.csv": (("MissionId",), ("MissionDescription",)),
    "OracleLiberator/OracleAdmission.csv": (("OracleAdmissionID",), ("OracleAdmissionText",)),
    "OracleLiberator/OracleBattleEffect.csv": (("OracleBattleEffectID",), ("OracleBattleEffectText",)),
    "OracleLiberator/OracleEffectGroup.csv": (("OracleEffectID",), ("OracleText",)),
    "Quest/Album.csv": (("QuestId",), ("SctionId", "Title", "Summary")),
    "Quest/ClassChallengeQuest.csv": (("QuestId",), ("Name",)),
    "Quest/EventQuest.csv": (("QuestId",), ("Name",)),
    "Quest/GuildQuest.csv": (("QuestId",), ("Name",)),
    "Quest/InvasionQuest.csv": (("QuestId",), ("Name",)),
    "Quest/MainQuest.csv": (("QuestId",), ("Name",)),
    "Quest/MainQuestPhaseShiftSet.csv": (("QuestId",), ("Title",)),
    "Quest/MasterQuest.csv": (("QuestId",), ("Name",)),
    "Quest/OracleLiberatorQuest.csv": (("QuestId",), ("Name",)),
    "Quest/OtherWorldCorridor.csv": (("QuestId",), ("Name", "PeriodText", "BannerText")),
    "Quest/QuestCharacterQuest.csv": (("QuestGroupId",), ("Name",)),
    "Quest/QuestGroup.csv": (("QuestGroupId",), ("Name",)),
    "Quest/QuestGroupSet.csv": (("QuestType", "QuestGroupSetId"), ("QuestGroupSetChapterName", "QuestGroupSetName")),
    "Quest/RecollectionTower.csv": (("QuestId",), ("Name",)),
    "Quest/SpQuest.csv": (("QuestId",), ("Name",)),
    "Quest/StarForceQuest.csv": (("QuestId",), ("Name",)),
    "Quest/SubQuest.csv": (("QuestId",), ("Name",)),
    "Quest/SubQuestGroupRelease.csv": (("QuestGroupId",), ("ReleaseConditionText",)),
    "Quest/TowerQuest.csv": (("QuestId",), ("Name",)),
    "QuestCampaign/QuestCampaign.csv": (("QuestCampaignId", "ContentFixedValue"), ("Name", "Description")),
    "Ranking/RankingSetting.csv": (("rankingId",), ("name", "description")),
    "ReceiveFragmentCampaign/ReceiveFragmentCampaign.csv": (("FragmentCampaignId",), ("Name", "Description")),
    "ReleaseContentsSetting/ReleaseContentsSetting.csv": (("No", "PartId"), ("ContentName",)),
    "ReleaseTagCondition/EngageCondition.csv": (("EngageCondition", "ReleaseType", "ReleaseTag"), ("ReleaseConditionText",)),
    "ReleaseTagCondition/FavoriteCondition.csv": (("FavoriteCondition", "DefaultUnitType", "Rarity", "Lv"), ("ReleaseConditionText",)),
    "ReleaseTagCondition/LvUpCondition.csv": (("LvUpCondition", "Lv", "ReleaseType", "ReleaseTag"), ("ReleaseConditionText",)),
    "Service/Service.csv": (("ServiceId",), ("Name", "Description")),
    "Shop/ServiceTable.csv": (("ServiceId",), ("Name", "Description")),
    "ShopStone/ShopProductList.csv": (("GoodsId",), ("GoodsName", "GoodsDescription")),
    "ShopStone/StoneServiceTable.csv": (("ServiceId",), ("Name", "Description")),
    "StarForce/StarForce.csv": (("StarForceId",), ("BossName", "FlavorText")),
    "Story/StoryList.csv": (("StoryId",), ("StoryName",)),
    "TrainingBoard/AdditionalLinkNode.csv": (("NodeType",), ("Explanation", "ExceptionNodeName", "ExceptionExplanation")),
    "TrainingBoard/NodeType.csv": (("NodeType", "DefaultCharacterType"), ("NodeName",)),
    "Tutorial/TutorialCommand.csv": (("__GROUP_ORDINAL__", "TutorialID", "TutorialCommandType"), ("Text",)),
}

SKILL_LIST_TABLES = {
    "Skill/SkillListAbyssalMazeQuest.csv",
    "Skill/SkillListActive.csv",
    "Skill/SkillListEquipment.csv",
    "Skill/SkillListEventBonus.csv",
    "Skill/SkillListMaster.csv",
    "Skill/SkillListOracleLiberator.csv",
    "Skill/SkillListPassive.csv",
    "Skill/SkillListQuest.csv",
    "Skill/SkillListSupportAbility.csv",
    "Skill/SkillListSupportEquipment.csv",
    "Skill/SkillListSupportPassive.csv",
    "Skill/SkillListSymbolSkillEnhance.csv",
    "Skill/SkillListSynergy.csv",
    "Skill/SkillListTalent.csv",
    "Skill/SkillListTerrain.csv",
    "Skill/SkillListTrainingBoardSupportAbility.csv",
}

SKILL_LIST_TEXT_SETTING_TYPES = ("2", "4", "20", "21", "26", "28")
SKILL_LIST_RECOVERED_SETTING_TYPES = ("20", "21", "26", "28")
PURE_NUM_RE = re.compile(r"^-?\d+(?:\.\d+)?$")

# GroundRule numeric keys that must NEVER be overwritten by localized values
GROUND_RULE_KEEP_JP = {
    "MaxRank", "MaxPlayerLevel", "MaxStamina", "StaminaRecoverSeconds",
    "MaxCharacterLevel", "MaxEquipmentLevel", "MaxFriendCount",
}

DATE_RE = re.compile(r"^(\d{4})([-/.])(\d{1,2})\2(\d{1,2})(?:([ T])(\d{1,2}):(\d{2})(?::(\d{2}))?)?$")


def parse_ymd(s):
    m = DATE_RE.match(s.strip())
    if not m:
        return None
    y, sep, mo, d, sp, hh, mm, ss = m.groups()
    return (int(y), int(mo), int(d), int(hh or 0), int(mm or 0), int(ss or 0), sep, sp is not None, ss is not None)


def make_9999_like(orig):
    info = parse_ymd(orig)
    if not info:
        return orig
    _, _, _, _, _, _, sep, has_time, has_sec = info
    base = f"9999{sep}12{sep}30"
    if not has_time:
        return base
    return f"{base} 23:59:59" if has_sec else f"{base} 23:59"


def is_end_date_col(col):
    cl = col.lower()
    if cl in ("end", "enddate", "enddatetime", "endat", "end_at", "questgroupend", "limitreceivedatetime", "rewarddatetime"):
        return True
    if ("end" in cl or "limit" in cl) and ("date" in cl or "time" in cl or cl.endswith("end") or cl.endswith("_at")):
        return True
    return False


def is_start_date_col(col):
    cl = col.lower()
    return cl in ("start", "startdate", "startdatetime", "startat", "start_at", "questgroupstart", "begin_at", "starttime")


# Clean modern official UI_Campaign_Plate_* QuestCampaign rows (official JP/TW/EN text)
#   408 : Daily mission stamina x4 (UI_Campaign_Plate_dailymission, 7 mission group rows)
#   417 : Subquest drop x6 (UI_Campaign_Plate_sub)
#   418 : SP quest daily reward +1 (UI_Campaign_Plate_sp)
#   419 : Master quest daily reward +1 (UI_Campaign_Plate_master)
# (Paired with ReceiveFragmentCampaign 15 -> UI_Campaign_Plate_fragment +18, all 5 render cleanly!)
OFFICIAL_ACTIVE_QUEST_CAMPAIGN_IDS = ("408", "417", "418", "419")
OFFICIAL_ACTIVE_FRAGMENT_CAMPAIGN_ID = "15"
OFFICIAL_ACTIVE_BOARD_GAME_ID = "BoardGame_2026_10"
OFFICIAL_ACTIVE_BOARD_GAME_CAMPAIGN_IDS = ("100019",)
OFFICIAL_ACTIVE_ABYSSAL_MAZE_ID = "AbyssalMaze_0012"
OFFICIAL_ACTIVE_EVENT_ID = "Eve_Story_115"
OFFICIAL_ACTIVE_LIMITED_MISSION_IDS = ("LimitedMission_49", "LimitedMission_50", "LimitedMission_51", "StartdashMission_01")
STORY_RE_EVENT_PATTERNS = {"1", "4", "5", "6"}


def curate_board_game_data(rows):
    """Extend ONLY the latest BoardGame_2026_10 schedule to 9999 so 27 historical periods never collide."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "BoardGameId" not in hdr or "End" not in hdr:
        return 0
    c_id = hdr.index("BoardGameId")
    c_end = hdr.index("End")
    for idx in range(2, len(rows)):
        r = rows[idx]
        if c_id < len(r) and r[c_id].strip() == OFFICIAL_ACTIVE_BOARD_GAME_ID:
            if c_end < len(r):
                r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
                return 1
    return 0


def curate_board_game_campaigns(rows):
    """Extend ONLY CampaignId=100019 (+3 free daily rolls, official JP/TW/EN text) to 9999."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "CampaignId" not in hdr or "End" not in hdr:
        return 0
    c_id = hdr.index("CampaignId")
    c_end = hdr.index("End")
    changed = 0
    for r in rows[2:]:
        if c_id < len(r) and r[c_id].strip() in OFFICIAL_ACTIVE_BOARD_GAME_CAMPAIGN_IDS:
            if c_end < len(r):
                r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
                changed += 1
    return changed


def curate_abyssal_maze(rows):
    """Extend ONLY the final season AbyssalMaze_0012 to 9999 so seasons never collide."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "AbyssalMazeId" not in hdr or "End" not in hdr:
        return 0
    c_id = hdr.index("AbyssalMazeId")
    c_end = hdr.index("End")
    for r in rows[2:]:
        if c_id < len(r) and r[c_id].strip() == OFFICIAL_ACTIVE_ABYSSAL_MAZE_ID:
            if c_end < len(r):
                r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
                return 1
    return 0


def curate_re_shop_table(rows):
    """Ensure all ReShopTable.csv entries have empty End (permanent ReEvent exchange shop).
    Prevents Shop_Event_Story_027's non-empty End from flipping ShopViewModel.IsLimited=true
    while Shop_Re_Event_Const has EndDate=DateTime.MinValue, which crashes SetHeaderItem."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "End" not in hdr:
        return 0
    c_end = hdr.index("End")
    changed = 0
    for r in rows[2:]:
        if c_end < len(r) and r[c_end].strip():
            r[c_end] = ""
            changed += 1
    return changed


def curate_limited_missions(rows):
    """Extend curated representative trilingual LimitedMission groups to 9999 (zero duplicate spam)."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "MissionGroupId" not in hdr:
        return 0
    c_id = hdr.index("MissionGroupId")
    end_cols = [i for i, c in enumerate(hdr) if is_end_date_col(c)]
    changed = 0
    for r in rows[2:]:
        if c_id < len(r) and r[c_id].strip() in OFFICIAL_ACTIVE_LIMITED_MISSION_IDS:
            for ei in end_cols:
                if ei < len(r) and r[ei].strip():
                    r[ei] = make_9999_like(r[ei])
                    changed += 1
    return changed


def curate_events(rows, re_event_ids_to_enable):
    """Extend ONLY OFFICIAL_ACTIVE_EVENT_ID (Eve_Story_115) to 9999 so MyPage banner matches active event,
    and set ReEventFlag=True on all story/collab/wandering events added to ReEventGroup.csv."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "EventId" not in hdr or "End" not in hdr:
        return 0
    c_id = hdr.index("EventId")
    c_end = hdr.index("End")
    c_re = hdr.index("ReEventFlag") if "ReEventFlag" in hdr else -1
    changed = 0
    for r in rows[2:]:
        if c_id >= len(r):
            continue
        eid = r[c_id].strip()
        if c_re >= 0 and c_re < len(r) and eid in re_event_ids_to_enable:
            r[c_re] = "True"
        if eid == OFFICIAL_ACTIVE_EVENT_ID and c_end < len(r):
            r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
            changed += 1
    return changed


def append_missing_re_events(re_rows, event_rows_localized, lang):
    """Append all missing story/collab/wandering events (Patterns 1/4/5/6) to Event/ReEventGroup.csv
    using ONLY official EventName and original Start/End dates (zero invented prose).
    Returns set of EventIds newly enabled for ReEventFlag."""
    if len(re_rows) < 3 or not event_rows_localized or len(event_rows_localized) < 3:
        return set()
    rh = re_rows[1]
    eh = event_rows_localized[1]
    req_r = ("Version", "ReEventGroupId", "EventId", "ReleaseDateText", "Summary", "ReleaseGroupDateText", "StartDate", "EndDate")
    req_e = ("Version", "EventId", "EventName", "EventPattern", "Start", "End")
    if not all(c in rh for c in req_r) or not all(c in eh for c in req_e):
        return set()

    c_re_eid = rh.index("EventId")
    existing_eids = {r[c_re_eid].strip() for r in re_rows[2:] if c_re_eid < len(r) and r[c_re_eid].strip()}

    # Find highest numeric Re_Eve_Group_NNN
    max_gnum = 62
    c_gid = rh.index("ReEventGroupId")
    for r in re_rows[2:]:
        if c_gid < len(r):
            m = re.search(r"Re_Eve_Group_(\d+)", r[c_gid])
            if m:
                max_gnum = max(max_gnum, int(m.group(1)))

    c_ev_ver = eh.index("Version")
    c_ev_id = eh.index("EventId")
    c_ev_name = eh.index("EventName")
    c_ev_pat = eh.index("EventPattern")
    c_ev_st = eh.index("Start")
    c_ev_ed = eh.index("End")

    missing = []
    for r in event_rows_localized[2:]:
        if max(c_ev_id, c_ev_pat, c_ev_st, c_ev_ed) >= len(r):
            continue
        eid = r[c_ev_id].strip()
        pat = r[c_ev_pat].strip()
        if not eid or eid in existing_eids or pat not in STORY_RE_EVENT_PATTERNS:
            continue
        missing.append((r[c_ev_st].strip(), r[c_ev_ver].strip(), eid, r[c_ev_name].strip(), r[c_ev_ed].strip()))

    # Sort chronologically by original Start date
    missing.sort(key=lambda x: x[0])

    def fmt_short_date(dt_str):
        p = parse_ymd(dt_str)
        if not p:
            return dt_str.split(" ")[0]
        return f"{p[0]:04d}/{p[1]:02d}/{p[2]:02d}"

    def fmt_mmdd(dt_str):
        p = parse_ymd(dt_str)
        return f"{p[1]:02d}/{p[2]:02d}" if p else ""

    added_ids = set()
    gnum = max_gnum
    for st, ver, eid, ename, ed in missing:
        gnum += 1
        gid = f" Re_Eve_Group_{gnum:03d}"
        s_d = fmt_short_date(st)
        e_d = fmt_short_date(ed)
        if lang == "en":
            rel_txt = f"{s_d} - {e_d}"
        elif lang == "zh-TW":
            rel_txt = f"{s_d} ~ {e_d} 舉辦"
        else:
            rel_txt = f"{s_d} ~ {e_d} 開催"
        grp_txt = f"{fmt_mmdd(st)}\u3000v{ver}"
        new_row = [""] * len(rh)
        new_row[rh.index("Version")] = ver or "5.1.0"
        new_row[c_gid] = gid
        new_row[c_re_eid] = eid
        new_row[rh.index("ReleaseDateText")] = rel_txt
        new_row[rh.index("Summary")] = ename
        new_row[rh.index("ReleaseGroupDateText")] = grp_txt
        new_row[rh.index("StartDate")] = st or "2026-01-01 00:00:00"
        new_row[rh.index("EndDate")] = ""
        re_rows.append(new_row)
        added_ids.add(eid)
    return added_ids


EXCLUDED_RE_EVENT_GOODS_ITEMS = {
    "Item_Material_Main_Exp_SR",
    "Item_Material_Equipment_Exp_SR",
    "Item_Ticket_ChallengeQuest",
}
EXCLUDED_RE_EVENT_GOODS_PREFIXES = (
    "Item_Currency_4.5th_Anniversary_",
)


def curate_event_quests_for_re_events(rows, re_added_qg_ids):
    """Populate ConsumeReEventTicket & ReEventAcquirePlayerRankExp for newly added Re-Events'
    challenge quests (EventQuestType == '3') using official JP 5.1.0 Re-Event scaling:
    ConsumeTicket=100 -> 200 / 100, ConsumeTicket=200 -> 400 / 200."""
    if len(rows) < 3 or not re_added_qg_ids:
        return 0
    hdr = rows[1]
    req = ("QuestGroupId", "EventQuestType", "ConsumeTicket", "ConsumeReEventTicket", "ReEventAcquirePlayerRankExp")
    if not all(c in hdr for c in req):
        return 0
    c_qg = hdr.index("QuestGroupId")
    c_qt = hdr.index("EventQuestType")
    c_ct = hdr.index("ConsumeTicket")
    c_ret = hdr.index("ConsumeReEventTicket")
    c_rexp = hdr.index("ReEventAcquirePlayerRankExp")
    changed = 0
    for r in rows[2:]:
        if max(c_qg, c_qt, c_ct, c_ret, c_rexp) >= len(r):
            continue
        if r[c_qg].strip() not in re_added_qg_ids:
            continue
        if r[c_qt].strip() != "3":
            continue
        cur_ret = r[c_ret].strip()
        if cur_ret and cur_ret != "0":
            continue
        ct = int(r[c_ct].strip() or "0")
        if ct > 0:
            r[c_ret] = str(ct * 2)
            r[c_rexp] = str(ct)
        else:
            r[c_ret] = "200"
            r[c_rexp] = "100"
        changed += 1
    return changed


def append_missing_re_shop_table(rows, re_added_shop_entries):
    """Append missing Re-Event shops to Shop/ReShopTable.csv with permanent End=''."""
    if len(rows) < 3 or not re_added_shop_entries:
        return set()
    hdr = rows[1]
    req = ("Version", "ShopId", "Start", "End")
    if not all(c in hdr for c in req):
        return set()
    c_ver = hdr.index("Version")
    c_sid = hdr.index("ShopId")
    c_st = hdr.index("Start")
    c_ed = hdr.index("End")
    existing = {r[c_sid].strip() for r in rows[2:] if c_sid < len(r) and r[c_sid].strip()}
    added_sids = set()
    for ver, sid, st in re_added_shop_entries:
        if not sid or sid in existing:
            continue
        new_row = [""] * len(hdr)
        new_row[c_ver] = ver or "5.1.0"
        new_row[c_sid] = sid
        new_row[c_st] = st or "2026-01-01 00:00:00"
        new_row[c_ed] = ""
        rows.append(new_row)
        existing.add(sid)
        added_sids.add(sid)
    return added_sids


def _infer_re_shop_category(item_id, exact_cat_map):
    cat = exact_cat_map.get(item_id)
    if cat:
        return cat
    if item_id.startswith("Ch") or item_id.startswith("Item_Fragment_"):
        return "4"
    if item_id.startswith("Item_Equipment_") or item_id.startswith("Item_Rand_Equipment"):
        return "8"
    if item_id.startswith("Item_MyPage") or item_id.startswith("Item_PlayerIcon"):
        return "10"
    if (
        item_id.startswith("Item_Material_Equipment")
        or item_id.startswith("Item_Material_MasterClassUp")
        or item_id.startswith("Item_Material_Amulet")
        or item_id.startswith("Item_Engage_Material")
    ):
        return "7"
    if item_id.startswith("Item_Material_Board"):
        return "5"
    if item_id.startswith("Item_Material_Book") or item_id.startswith("Item_Material_Main_Book"):
        return "6"
    if item_id == "Item_Stone_Free":
        return "1"
    if item_id.startswith("Item_Ticket_Gacha"):
        return "2"
    if item_id.startswith("Item_Tool_Stamina"):
        return "3"
    return "9"


def append_missing_re_event_goods(rows, ev_goods_rows, missing_shop_ids):
    """Convert official Shop/EventGoodsTable.csv entries for newly added Re-Event shops into
    Shop/ReEventGoodsTable.csv (rewriting Eventpoint -> Item_Re_EventPoint, applying official
    category mapping & exclusions, clearing Start/End for permanent exchange)."""
    if len(rows) < 3 or not ev_goods_rows or len(ev_goods_rows) < 3 or not missing_shop_ids:
        return 0
    rgh = rows[1]
    egh = ev_goods_rows[1]
    if "ShopId" not in rgh or "ItemId" not in rgh or "ShopCategoryType" not in rgh:
        return 0
    if "ShopId" not in egh or "ItemId" not in egh or "Cost" not in egh:
        return 0

    c_rg_iid = rgh.index("ItemId")
    c_rg_cat = rgh.index("ShopCategoryType")
    c_rg_gid = rgh.index("GoodsId")
    exact_cat_map = {}
    existing_gids = set()
    for r in rows[2:]:
        if c_rg_gid < len(r) and r[c_rg_gid].strip():
            existing_gids.add(r[c_rg_gid].strip())
        if max(c_rg_iid, c_rg_cat) < len(r):
            iid = r[c_rg_iid].strip()
            cat = r[c_rg_cat].strip()
            if iid and cat and iid not in exact_cat_map:
                exact_cat_map[iid] = cat

    c_eg_flag = egh.index("Flag") if "Flag" in egh else -1
    c_eg_sid = egh.index("ShopId")
    c_eg_gid = egh.index("GoodsId")
    c_eg_iid = egh.index("ItemId")
    c_eg_cost = egh.index("Cost")

    col_map = {c: egh.index(c) for c in rgh if c in egh}
    cost_pat = re.compile(r"^Item:Item_Eventpoint_[^x]+x(\d+)$")
    added = 0
    for r in ev_goods_rows[2:]:
        if max(c_eg_sid, c_eg_gid, c_eg_iid, c_eg_cost) >= len(r):
            continue
        sid = r[c_eg_sid].strip()
        if sid not in missing_shop_ids:
            continue
        if c_eg_flag >= 0 and c_eg_flag < len(r) and r[c_eg_flag].strip().lower() == "false":
            continue
        iid = r[c_eg_iid].strip()
        if not iid or iid in EXCLUDED_RE_EVENT_GOODS_ITEMS:
            continue
        if any(iid.startswith(pfx) for pfx in EXCLUDED_RE_EVENT_GOODS_PREFIXES):
            continue
        cost = r[c_eg_cost].strip()
        m_cost = cost_pat.match(cost)
        if not m_cost:
            continue
        re_cost = f"Item:Item_Re_EventPointx{m_cost.group(1)}"
        gid = r[c_eg_gid].strip()
        if gid in existing_gids:
            gid = f"Re_{gid}"

        new_row = [""] * len(rgh)
        for ci, col in enumerate(rgh):
            if col == "ShopCategoryType":
                new_row[ci] = _infer_re_shop_category(iid, exact_cat_map)
            elif col == "GoodsId":
                new_row[ci] = gid
            elif col == "Cost":
                new_row[ci] = re_cost
            elif col in ("Start", "End"):
                new_row[ci] = ""
            elif col in col_map and col_map[col] < len(r):
                new_row[ci] = r[col_map[col]]
        rows.append(new_row)
        existing_gids.add(gid)
        added += 1
    return added


def append_exclusive_items(jp_rows, loc_rows_primary, loc_rows_fallback=None):
    """Append TW/EN-exclusive ItemIds (missing from JP 5.1.0, e.g. Item_Free_Gacha_R_Global_01)
    without ever overwriting existing JP 5.1.0 rows or ingesting malformed CSV fragments."""
    if len(jp_rows) < 3 or not loc_rows_primary or len(loc_rows_primary) < 3:
        return 0
    h_jp = jp_rows[1]
    if "ItemId" not in h_jp:
        return 0
    cid_jp = h_jp.index("ItemId")
    existing = {r[cid_jp].strip() for r in jp_rows[2:] if cid_jp < len(r) and r[cid_jp].strip()}

    # Build ordered exclusive rows from primary, then fallback
    added = 0
    for src_rows in (loc_rows_primary, loc_rows_fallback):
        if not src_rows or len(src_rows) < 3:
            continue
        h_src = src_rows[1]
        if "ItemId" not in h_src:
            continue
        cid_src = h_src.index("ItemId")
        col_map = [h_src.index(c) if c in h_src else -1 for c in h_jp]
        for r in src_rows[2:]:
            # Reject malformed CSV rows (e.g. EN Item_MyPageBackground_0043 unquoted newline split)
            if len(r) != len(h_src) or cid_src >= len(r):
                continue
            iid = r[cid_src].strip()
            if not iid or iid in existing:
                continue
            if not re.fullmatch(r"[A-Za-z0-9_.\-]+", iid):
                continue
            # Also require valid Version-like or empty first column and non-empty ItemCategory
            cat_idx = h_src.index("ItemCategory") if "ItemCategory" in h_src else -1
            if cat_idx >= 0 and not re.fullmatch(r"\d+", r[cat_idx].strip()):
                continue
            new_row = [r[si] if (si >= 0 and si < len(r)) else "" for si in col_map]
            assert len(new_row) == len(h_jp)
            jp_rows.append(new_row)
            existing.add(iid)
            added += 1
    return added


def curate_fragment_campaigns(rows):
    """Extend ONLY the official overlapping fragment campaign row to 9999 without modifying official text."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "End" not in hdr or "FragmentCampaignId" not in hdr:
        return 0
    c_id = hdr.index("FragmentCampaignId")
    c_end = hdr.index("End")
    best_idx = -1
    for idx in range(2, len(rows)):
        r = rows[idx]
        if c_id < len(r) and r[c_id].strip() == OFFICIAL_ACTIVE_FRAGMENT_CAMPAIGN_ID:
            best_idx = idx
            break
    if best_idx < 0:
        best_idx = len(rows) - 1
    r = rows[best_idx]
    if c_end < len(r):
        r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
        return 1
    return 0


def curate_quest_campaigns(rows):
    """Extend ONLY the 3 official overlapping umbrella campaigns (417/418/419) to 9999 without altering text."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    if "End" not in hdr or "QuestCampaignId" not in hdr:
        return 0
    c_id = hdr.index("QuestCampaignId")
    c_end = hdr.index("End")
    changed = 0
    for idx in range(2, len(rows)):
        r = rows[idx]
        if c_id < len(r) and r[c_id].strip() in OFFICIAL_ACTIVE_QUEST_CAMPAIGN_IDS:
            if c_end < len(r):
                r[c_end] = make_9999_like(r[c_end]) if r[c_end].strip() else "9999-12-30 23:59:59"
                changed += 1
    return changed


def extend_dates_in_rows(rows):
    """Extend active End dates to 9999-12-30 while preserving deliberately disabled End < Start rows."""
    if len(rows) < 3:
        return 0
    hdr = rows[1]
    end_cols = [i for i, c in enumerate(hdr) if is_end_date_col(c)]
    if not end_cols:
        return 0
    start_cols = [i for i, c in enumerate(hdr) if is_start_date_col(c)]
    changed = 0
    for r in rows[2:]:
        # Find corresponding start timestamp on this row if present
        start_ymd = None
        for si in start_cols:
            if si < len(r) and r[si].strip():
                p = parse_ymd(r[si])
                if p:
                    start_ymd = p[:6]
                    break
        for ei in end_cols:
            if ei >= len(r) or not r[ei].strip():
                continue
            ep = parse_ymd(r[ei])
            if not ep:
                continue
            # Keep disabled sentinel rows (End < Start) disabled
            if start_ymd and ep[:6] < start_ymd:
                continue
            if ep[0] < 9999:
                r[ei] = make_9999_like(r[ei])
                changed += 1
    return changed


# --- Pure-Python standard ZipCrypto writer ---
_CRC32_TABLE = []
for _i in range(256):
    _c = _i
    for _ in range(8):
        _c = (_c >> 1) ^ 0xEDB88320 if (_c & 1) else (_c >> 1)
    _CRC32_TABLE.append(_c)


def _zipcrypto_encrypt(data: bytes, password: bytes, crc32_val: int) -> bytes:
    k0, k1, k2 = 0x12345678, 0x23456789, 0x34567890
    tbl = _CRC32_TABLE

    def upd(b):
        nonlocal k0, k1, k2
        k0 = tbl[(k0 ^ b) & 0xFF] ^ (k0 >> 8)
        k1 = ((k1 + (k0 & 0xFF)) * 134775813 + 1) & 0xFFFFFFFF
        k2 = tbl[(k2 ^ (k1 >> 24)) & 0xFF] ^ (k2 >> 8)

    for b in password:
        upd(b)

    # Deterministic 12-byte encryption header ending with high byte of CRC32
    hdr = bytearray(b"LegecloV600")
    hdr.append((crc32_val >> 24) & 0xFF)

    out = bytearray(12 + len(data))
    idx = 0
    for src in (hdr, data):
        for b in src:
            t = (k2 | 2) & 0xFFFF
            kb = ((t * (t ^ 1)) >> 8) & 0xFF
            out[idx] = b ^ kb
            idx += 1
            upd(b)
    return bytes(out)


def write_encrypted_zip(out_path: str, entries: list[tuple[str, bytes]], password: bytes):
    """Write standard DEFLATE + ZipCrypto ZIP archive readable by SharpZipLib and Python zipfile."""
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    central = bytearray()
    offset = 0
    with open(out_path, "wb") as f:
        for name, raw in entries:
            name_b = name.encode("utf-8")
            crc = zlib.crc32(raw) & 0xFFFFFFFF
            co = zlib.compressobj(6, zlib.DEFLATED, -15)
            comp = co.compress(raw) + co.flush()
            enc = _zipcrypto_encrypt(comp, password, crc)
            # flags = 0x0001 (encrypted) | 0x0800 (UTF-8 filename)
            flags = 0x0801
            # Local file header
            lfh = struct.pack(
                "<IHHHHHIIIHH",
                0x04034B50, 20, flags, 8, 0, 0x5921, crc, len(enc), len(raw), len(name_b), 0
            )
            f.write(lfh)
            f.write(name_b)
            f.write(enc)
            # Central directory header
            cdh = struct.pack(
                "<IHHHHHHIIIHHHHHII",
                0x02014B50, 20, 20, flags, 8, 0, 0x5921, crc, len(enc), len(raw),
                len(name_b), 0, 0, 0, 0, 0, offset
            )
            central.extend(cdh)
            central.extend(name_b)
            offset += len(lfh) + len(name_b) + len(enc)
        cd_off = offset
        f.write(central)
        eocd = struct.pack(
            "<IHHHHIIH",
            0x06054B50, 0, 0, len(entries), len(entries), len(central), cd_off, 0
        )
        f.write(eocd)


def read_csv_bytes(raw: bytes):
    has_bom = raw.startswith(b"\xef\xbb\xbf")
    text = raw.decode("utf-8-sig", errors="replace")
    rows = list(csv.reader(io.StringIO(text)))
    return has_bom, rows


def dump_csv_bytes(has_bom: bool, rows: list[list[str]]) -> bytes:
    buf = io.StringIO()
    w = csv.writer(buf, lineterminator="\r\n")
    w.writerows(rows)
    b = buf.getvalue().encode("utf-8")
    return (b"\xef\xbb\xbf" + b) if has_bom else b


def _snapshot_numeric_cells(rows):
    return [
        (ri, ci, cell)
        for ri, r in enumerate(rows[2:], 2)
        for ci, cell in enumerate(r)
        if PURE_NUM_RE.match(cell.strip())
    ]


def _assert_numeric_cells_unchanged(rel, lang, rows, snap):
    for ri, ci, orig_val in snap:
        cur_val = rows[ri][ci] if ri < len(rows) and ci < len(rows[ri]) else None
        assert cur_val == orig_val, (
            f"Pure numeric cell mutated in {rel} ({lang}) row={ri} col={ci}: {orig_val!r} -> {cur_val!r}"
        )
    return len(snap)


def merge_table(rel, jp_rows, loc_rows, skill_stats=None):
    """Merge localized text columns from loc_rows into jp_rows (in-place). Returns cells replaced."""
    if len(jp_rows) < 3 or len(loc_rows) < 3:
        return 0
    h_jp = jp_rows[1]
    h_loc = loc_rows[1]
    replaced = 0

    if rel in SKILL_LIST_TABLES:
        # Key by (SkillGroupId, SkillEffectGroupingId, SkillEffectIndex, SkillSettingType)
        # Replace ONLY non-numeric text cells in verified SkillSettingTypes:
        #   2/4 (Name/Explanation), 20/21 (Buff/Status explanations), 26/28 (Skill voice lines/labels).
        key_cols = ["SkillGroupId", "SkillEffectGroupingId", "SkillEffectIndex", "SkillSettingType"]
        if not all(c in h_jp and c in h_loc for c in key_cols):
            return 0
        val_cols = [c for c in h_jp if c.endswith("SettingValue") and c in h_loc]
        k_jp = [h_jp.index(c) for c in key_cols]
        k_loc = [h_loc.index(c) for c in key_cols]
        v_jp = [h_jp.index(c) for c in val_cols]
        v_loc = [h_loc.index(c) for c in val_cols]

        loc_map = {}
        for r in loc_rows[2:]:
            if max(k_loc) >= len(r):
                continue
            st = r[k_loc[3]].strip()
            if st not in SKILL_LIST_TEXT_SETTING_TYPES:
                continue
            key = tuple(r[i] for i in k_loc)
            loc_map[key] = [r[i] if i < len(r) else "" for i in v_loc]

        for r in jp_rows[2:]:
            if max(k_jp) >= len(r):
                continue
            st = r[k_jp[3]].strip()
            if st not in SKILL_LIST_TEXT_SETTING_TYPES:
                continue
            key = tuple(r[i] for i in k_jp)
            lv = loc_map.get(key)
            if not lv:
                continue
            for idx_j, val in zip(v_jp, lv):
                if idx_j < len(r) and val and r[idx_j]:
                    # Dual numeric guard: never overwrite pure numeric cells or write pure numbers into text cells
                    if PURE_NUM_RE.match(r[idx_j].strip()) or PURE_NUM_RE.match(val.strip()):
                        continue
                    changed = (val != r[idx_j])
                    r[idx_j] = val
                    replaced += 1
                    if skill_stats is not None:
                        skill_stats["by_st"][st] = skill_stats["by_st"].get(st, 0) + 1
                        if changed:
                            skill_stats["changed_by_st"][st] = skill_stats["changed_by_st"].get(st, 0) + 1
        return replaced

    if rel == "Skill/RandomSkillEffectSet.csv":
        # Localize ONLY display text rows (SkillSettingType == "20") across First..FifthSettingValue
        key_cols = ["SetId", "Index", "SkillSettingType"]
        val_cols = [
            "FirstSettingValue", "SecondSettingValue", "ThirdSettingValue",
            "FourthSettingValue", "FifthSettingValue",
        ]
        if not all(c in h_jp and c in h_loc for c in key_cols):
            return 0
        val_cols = [c for c in val_cols if c in h_jp and c in h_loc]
        k_jp = [h_jp.index(c) for c in key_cols]
        k_loc = [h_loc.index(c) for c in key_cols]
        v_jp = [h_jp.index(c) for c in val_cols]
        v_loc = [h_loc.index(c) for c in val_cols]

        loc_map = {}
        for r in loc_rows[2:]:
            if max(k_loc) >= len(r) or r[k_loc[2]].strip() != "20":
                continue
            key = tuple(r[i] for i in k_loc)
            loc_map[key] = [r[i] if i < len(r) else "" for i in v_loc]

        for r in jp_rows[2:]:
            if max(k_jp) >= len(r) or r[k_jp[2]].strip() != "20":
                continue
            lv = loc_map.get(tuple(r[i] for i in k_jp))
            if not lv:
                continue
            for idx_j, val in zip(v_jp, lv):
                if idx_j < len(r) and val and r[idx_j]:
                    if PURE_NUM_RE.match(r[idx_j].strip()) or PURE_NUM_RE.match(val.strip()):
                        continue
                    r[idx_j] = val
                    replaced += 1
        return replaced

    if rel not in TABLE_RULES:
        return 0

    key_cols, txt_cols = TABLE_RULES[rel]
    # Special case: DownloadTips aligned by row index
    if key_cols == ("__ROW_INDEX__",):
        t_pairs = [(h_jp.index(c), h_loc.index(c)) for c in txt_cols if c in h_jp and c in h_loc]
        for ri in range(2, min(len(jp_rows), len(loc_rows))):
            for cj, cl in t_pairs:
                if cj < len(jp_rows[ri]) and cl < len(loc_rows[ri]) and loc_rows[ri][cl]:
                    jp_rows[ri][cj] = loc_rows[ri][cl]
                    replaced += 1
        return replaced

    # Special case: grouped ordinal alignment (e.g. Tutorial/TutorialCommand.csv)
    # Aligns rows by ordinal index within each group column, verifying type column matches.
    if len(key_cols) >= 2 and key_cols[0] == "__GROUP_ORDINAL__":
        grp_col = key_cols[1]
        chk_col = key_cols[2] if len(key_cols) >= 3 else None
        if grp_col not in h_jp or grp_col not in h_loc:
            return 0
        if chk_col and (chk_col not in h_jp or chk_col not in h_loc):
            return 0
        t_pairs = [(h_jp.index(c), h_loc.index(c)) for c in txt_cols if c in h_jp and c in h_loc]
        if not t_pairs:
            return 0
        gj_i, gl_i = h_jp.index(grp_col), h_loc.index(grp_col)
        cj_i = h_jp.index(chk_col) if chk_col else -1
        cl_i = h_loc.index(chk_col) if chk_col else -1
        loc_groups = {}
        for r in loc_rows[2:]:
            if gl_i >= len(r):
                continue
            loc_groups.setdefault(r[gl_i], []).append(r)
        jp_ord = {}
        for r in jp_rows[2:]:
            if gj_i >= len(r):
                continue
            gval = r[gj_i]
            idx = jp_ord.get(gval, 0)
            jp_ord[gval] = idx + 1
            lg = loc_groups.get(gval)
            if not lg or idx >= len(lg):
                continue
            lr = lg[idx]
            if cj_i >= 0 and (cj_i >= len(r) or cl_i >= len(lr) or r[cj_i] != lr[cl_i]):
                continue
            for tj, tl in t_pairs:
                if tj < len(r) and tl < len(lr) and lr[tl]:
                    r[tj] = lr[tl]
                    replaced += 1
        return replaced

    if not all(c in h_jp and c in h_loc for c in key_cols):
        return 0
    t_pairs = [(h_jp.index(c), h_loc.index(c), c) for c in txt_cols if c in h_jp and c in h_loc]
    if not t_pairs:
        return 0

    k_jp = [h_jp.index(c) for c in key_cols]
    k_loc = [h_loc.index(c) for c in key_cols]

    loc_map = {}
    fallback_map = {}
    for r in loc_rows[2:]:
        if max(k_loc) >= len(r):
            continue
        key = tuple(r[i] for i in k_loc)
        loc_map[key] = r
        if rel == "QuestCampaign/QuestCampaign.csv":
            fallback_map.setdefault(r[k_loc[0]], r)

    for r in jp_rows[2:]:
        if max(k_jp) >= len(r):
            continue
        key = tuple(r[i] for i in k_jp)
        if rel == "GroundRule/GroundRule.csv":
            # Only localize non-numeric text rules in GroundRule
            if key[0] in GROUND_RULE_KEEP_JP:
                continue
            if len(r) > t_pairs[0][0] and re.match(r"^-?\d+(?:\.\d+)?$", r[t_pairs[0][0]].strip()):
                continue
        lr = loc_map.get(key)
        if not lr and rel == "QuestCampaign/QuestCampaign.csv":
            lr = fallback_map.get(r[k_jp[0]])
        if not lr:
            continue
        for cj, cl, cname in t_pairs:
            if cj < len(r) and cl < len(lr) and lr[cl]:
                r[cj] = lr[cl]
                replaced += 1
    return replaced


def main():
    os.makedirs(OUT_DIR, exist_ok=True)
    z_jp = zipfile.ZipFile(JP_ZIP)
    z_tw = zipfile.ZipFile(TW_ZIP)
    z_en = zipfile.ZipFile(EN_ZIP)

    jp_names = [n for n in z_jp.namelist() if not n.endswith("/")]
    print(f"Loaded JP 5.1.0 master: {len(jp_names)} entries")

    # Pre-parse TW and EN localized tables
    loc_cache = {"zh-TW": {}, "en": {}}
    needed_loc = set(TABLE_RULES.keys()) | SKILL_LIST_TABLES | {"Skill/RandomSkillEffectSet.csv"}
    for lang, zf in [("zh-TW", z_tw), ("en", z_en)]:
        zset = set(zf.namelist())
        for rel in needed_loc:
            if rel in zset:
                _, rows = read_csv_bytes(zf.read(rel, pwd=PW))
                loc_cache[lang][rel] = rows

    meta = {"version": "5.1.0", "languages": {}}

    for lang in ("ja", "zh-TW", "en"):
        entries = []
        total_dates_ext = 0
        total_cells_loc = 0
        tables_loc = 0
        numeric_cells_checked = 0
        skill_stats = {"by_st": {}, "changed_by_st": {}}

        # Pre-localize Event/Event.csv first so Event/ReEventGroup.csv can append all missing story/collab/wandering events
        ev_has_bom, ev_rows_loc = read_csv_bytes(z_jp.read("Event/Event.csv", pwd=PW))
        if lang != "ja" and "Event/Event.csv" in loc_cache[lang]:
            num_snap = _snapshot_numeric_cells(ev_rows_loc)
            nrep_ev = merge_table("Event/Event.csv", ev_rows_loc, loc_cache[lang]["Event/Event.csv"])
            numeric_cells_checked += _assert_numeric_cells_unchanged("Event/Event.csv", lang, ev_rows_loc, num_snap)
            if nrep_ev > 0:
                total_cells_loc += nrep_ev
                tables_loc += 1

        re_has_bom, re_rows_loc = read_csv_bytes(z_jp.read("Event/ReEventGroup.csv", pwd=PW))
        if lang != "ja" and "Event/ReEventGroup.csv" in loc_cache[lang]:
            num_snap = _snapshot_numeric_cells(re_rows_loc)
            nrep_re = merge_table("Event/ReEventGroup.csv", re_rows_loc, loc_cache[lang]["Event/ReEventGroup.csv"])
            numeric_cells_checked += _assert_numeric_cells_unchanged("Event/ReEventGroup.csv", lang, re_rows_loc, num_snap)
            if nrep_re > 0:
                total_cells_loc += nrep_re
                tables_loc += 1

        re_added_eids = append_missing_re_events(re_rows_loc, ev_rows_loc, lang)
        total_dates_ext += curate_events(ev_rows_loc, re_added_eids)

        # Collect QuestGroupIds & ShopIds for newly added Re-Events so challenge tickets & shops match official JP rules
        ev_hdr = ev_rows_loc[1]
        c_ev_id = ev_hdr.index("EventId")
        c_ev_qg = ev_hdr.index("QuestGroupId")
        c_ev_sh = ev_hdr.index("ShopId")
        c_ev_ver = ev_hdr.index("Version")
        c_ev_st = ev_hdr.index("Start")
        re_added_qg_ids = set()
        re_added_shop_entries = []
        for r in ev_rows_loc[2:]:
            if max(c_ev_id, c_ev_qg, c_ev_sh, c_ev_ver, c_ev_st) >= len(r):
                continue
            eid = r[c_ev_id].strip()
            if eid in re_added_eids:
                qg = r[c_ev_qg].strip()
                sh = r[c_ev_sh].strip()
                if qg:
                    re_added_qg_ids.add(qg)
                if sh:
                    re_added_shop_entries.append((r[c_ev_ver].strip(), sh, r[c_ev_st].strip()))
        re_added_shop_entries.sort(key=lambda x: x[2])

        # Pre-read JP EventGoodsTable.csv and determine which Re-Event ShopIds are missing from official ReShopTable.csv
        _, jp_ev_goods_rows = read_csv_bytes(z_jp.read("Shop/EventGoodsTable.csv", pwd=PW))
        _, jp_re_shop_rows = read_csv_bytes(z_jp.read("Shop/ReShopTable.csv", pwd=PW))
        c_rs_sid = jp_re_shop_rows[1].index("ShopId")
        official_re_shop_ids = {r[c_rs_sid].strip() for r in jp_re_shop_rows[2:] if c_rs_sid < len(r) and r[c_rs_sid].strip()}
        missing_re_shop_ids = {sh for _, sh, _ in re_added_shop_entries if sh not in official_re_shop_ids}

        for name in jp_names:
            if name == "Event/Event.csv":
                entries.append((name, dump_csv_bytes(ev_has_bom, ev_rows_loc)))
                continue
            if name == "Event/ReEventGroup.csv":
                entries.append((name, dump_csv_bytes(re_has_bom, re_rows_loc)))
                continue

            raw = z_jp.read(name, pwd=PW)
            if name.endswith(".csv"):
                has_bom, rows = read_csv_bytes(raw)
                # 1. Merge localized text (if zh-TW or en)
                if lang != "ja" and name in loc_cache[lang]:
                    num_snap = _snapshot_numeric_cells(rows)
                    nrep = merge_table(
                        name,
                        rows,
                        loc_cache[lang][name],
                        skill_stats=skill_stats if name in SKILL_LIST_TABLES else None,
                    )
                    numeric_cells_checked += _assert_numeric_cells_unchanged(name, lang, rows, num_snap)
                    if nrep > 0:
                        total_cells_loc += nrep
                        tables_loc += 1
                # 1b. Append TW/EN-exclusive ItemIds (e.g. Sp90001 global free gacha tickets) so gacha UI never throws
                if name == "Item/ItemList.csv":
                    if lang == "en":
                        append_exclusive_items(rows, loc_cache["en"].get(name), loc_cache["zh-TW"].get(name))
                    else:
                        append_exclusive_items(rows, loc_cache["zh-TW"].get(name), loc_cache["en"].get(name))
                    # Strict column-width and ItemId invariant check
                    h_len = len(rows[1])
                    cid_idx = rows[1].index("ItemId")
                    for ri, r in enumerate(rows[2:], 2):
                        assert len(r) == h_len, f"ItemList.csv row {ri} len={len(r)} != {h_len}"
                        assert re.fullmatch(r"[A-Za-z0-9_.\-]+", r[cid_idx].strip()), f"Bad ItemId at row {ri}: {r[cid_idx]!r}"
                # 1c. Curate newly added Re-Events' challenge tickets & permanent Re-Event shops
                if name == "Quest/EventQuest.csv":
                    curate_event_quests_for_re_events(rows, re_added_qg_ids)
                # 2. Extend active End dates to 9999-12-30 (curate overlapping strips & keep dynamic schedules clean)
                if name == "QuestCampaign/QuestCampaign.csv":
                    total_dates_ext += curate_quest_campaigns(rows)
                elif name == "ReceiveFragmentCampaign/ReceiveFragmentCampaign.csv":
                    total_dates_ext += curate_fragment_campaigns(rows)
                elif name == "BoardGame/BoardGameData.csv":
                    total_dates_ext += curate_board_game_data(rows)
                elif name == "BoardGame/BoardGameCampaign.csv":
                    total_dates_ext += curate_board_game_campaigns(rows)
                elif name == "AbyssalMaze/AbyssalMaze.csv":
                    total_dates_ext += curate_abyssal_maze(rows)
                elif name == "Guild/GuildQuestExSchedule.csv":
                    pass  # Keep original 60 official schedule dates; in-game hook + offline_core selects active round 1..57
                elif name == "Mission/LimitedMission.csv":
                    total_dates_ext += curate_limited_missions(rows)
                elif name == "Shop/ReShopTable.csv":
                    append_missing_re_shop_table(rows, re_added_shop_entries)
                    curate_re_shop_table(rows)
                elif name == "Shop/ReEventGoodsTable.csv":
                    append_missing_re_event_goods(rows, jp_ev_goods_rows, missing_re_shop_ids)
                elif name == "Quest/QuestDailyReward.csv":
                    pass  # Keep historical retired COOP_001 & old 2022 SP rows retired; current active rows have empty EndAt
                else:
                    total_dates_ext += extend_dates_in_rows(rows)
                raw = dump_csv_bytes(has_bom, rows)
            entries.append((name, raw))

        out_zip = os.path.join(OUT_DIR, f"master_{lang.lower().replace('-', '_')}.zip")
        write_encrypted_zip(out_zip, entries, PW)

        # Round-trip decrypt verification via stdlib zipfile + Re-Event challenge/shop invariants
        with zipfile.ZipFile(out_zip, "r") as vz:
            assert len(vz.namelist()) == len(entries), "entry count mismatch"
            sample_chk = vz.read("Version/Versions.csv", pwd=PW).decode("utf-8-sig")
            assert "5.1.0" in sample_chk, "Versions.csv missing 5.1.0"
            ch_chk = vz.read("Character/Character.csv", pwd=PW).decode("utf-8-sig")
            assert len(ch_chk.splitlines()) > 800, "Character.csv row loss"

            # Verify all 115 Re-Events have ConsumeReEventTicket > 0 for every type=3 challenge quest
            # and complete permanent ReShopTable + ReEventGoodsTable rows priced in Item_Re_EventPoint.
            _, v_ev = read_csv_bytes(vz.read("Event/Event.csv", pwd=PW))
            _, v_re = read_csv_bytes(vz.read("Event/ReEventGroup.csv", pwd=PW))
            _, v_eq = read_csv_bytes(vz.read("Quest/EventQuest.csv", pwd=PW))
            _, v_rs = read_csv_bytes(vz.read("Shop/ReShopTable.csv", pwd=PW))
            _, v_rg = read_csv_bytes(vz.read("Shop/ReEventGoodsTable.csv", pwd=PW))

            ev_by_id = {
                r[v_ev[1].index("EventId")].strip(): (
                    r[v_ev[1].index("QuestGroupId")].strip(),
                    r[v_ev[1].index("ShopId")].strip(),
                )
                for r in v_ev[2:]
            }
            re_eids = [r[v_re[1].index("EventId")].strip() for r in v_re[2:] if r[v_re[1].index("EventId")].strip()]
            assert len(re_eids) == 115, f"Expected 115 Re-Events, got {len(re_eids)}"
            re_qg_set = {ev_by_id[eid][0] for eid in re_eids}
            re_sh_set = {ev_by_id[eid][1] for eid in re_eids}

            eq_h = v_eq[1]
            c_eq_qg, c_eq_qt, c_eq_ret = eq_h.index("QuestGroupId"), eq_h.index("EventQuestType"), eq_h.index("ConsumeReEventTicket")
            zero_ticket_challenges = [
                r[eq_h.index("QuestId")]
                for r in v_eq[2:]
                if r[c_eq_qg].strip() in re_qg_set and r[c_eq_qt].strip() == "3" and int(r[c_eq_ret].strip() or "0") <= 0
            ]
            assert not zero_ticket_challenges, f"Re-Event challenge quests with ConsumeReEventTicket<=0: {zero_ticket_challenges[:5]}"

            rs_h = v_rs[1]
            rs_map = {r[rs_h.index("ShopId")].strip(): r[rs_h.index("End")].strip() for r in v_rs[2:]}
            for sid in re_sh_set:
                assert sid in rs_map, f"Missing ReShopTable entry for {sid}"
                assert rs_map[sid] == "", f"Non-empty ReShopTable End for {sid}: {rs_map[sid]!r}"

            rg_h = v_rg[1]
            c_rg_sid, c_rg_cost = rg_h.index("ShopId"), rg_h.index("Cost")
            rg_counts = {}
            for r in v_rg[2:]:
                sid = r[c_rg_sid].strip()
                if sid in re_sh_set:
                    assert r[c_rg_cost].strip().startswith("Item:Item_Re_EventPointx"), f"Bad ReEventGoods cost for {sid}: {r[c_rg_cost]!r}"
                    rg_counts[sid] = rg_counts.get(sid, 0) + 1
            missing_rg_shops = [sid for sid in sorted(re_sh_set) if rg_counts.get(sid, 0) == 0]
            assert not missing_rg_shops, f"Re-Event shops with 0 goods in ReEventGoodsTable: {missing_rg_shops[:5]}"

            # Verify TutorialCommand ordinal alignment, ClassUp Main-Shooter EffectDescription (Bug #9),
            # SKILL_LIST_TABLES recovery floor, and zero mutation on pure numeric cells in final ZIP.
            if lang != "ja":
                skill_rec_merged = sum(skill_stats["by_st"].get(st, 0) for st in SKILL_LIST_RECOVERED_SETTING_TYPES)
                skill_rec_changed = sum(skill_stats["changed_by_st"].get(st, 0) for st in SKILL_LIST_RECOVERED_SETTING_TYPES)
                if lang == "zh-TW":
                    assert skill_rec_merged >= 20000, (
                        f"zh-TW SKILL_LIST_TABLES st in {SKILL_LIST_RECOVERED_SETTING_TYPES} "
                        f"merged cells {skill_rec_merged} < 20000"
                    )
                    assert skill_rec_changed >= 20000, (
                        f"zh-TW SKILL_LIST_TABLES st in {SKILL_LIST_RECOVERED_SETTING_TYPES} "
                        f"changed cells {skill_rec_changed} < 20000"
                    )
                for sk_rel in sorted(SKILL_LIST_TABLES):
                    _, jp_sk_rows = read_csv_bytes(z_jp.read(sk_rel, pwd=PW))
                    _, out_sk_rows = read_csv_bytes(vz.read(sk_rel, pwd=PW))
                    assert len(out_sk_rows) == len(jp_sk_rows), f"{sk_rel} row count changed in {lang}"
                    for ri, (jr, orow) in enumerate(zip(jp_sk_rows[2:], out_sk_rows[2:]), 2):
                        assert len(orow) == len(jr), f"{sk_rel} row {ri} width changed in {lang}"
                        for ci, (jc, oc) in enumerate(zip(jr, orow)):
                            if PURE_NUM_RE.match(jc.strip()):
                                assert oc == jc, (
                                    f"Final ZIP pure numeric cell mutated in {sk_rel} ({lang}) "
                                    f"row={ri} col={ci}: {jc!r} -> {oc!r}"
                                )

                _, v_tc = read_csv_bytes(vz.read("Tutorial/TutorialCommand.csv", pwd=PW))
                tc_h = v_tc[1]
                tc_tid, tc_txt = tc_h.index("TutorialID"), tc_h.index("Text")
                ch1_texts = [r[tc_txt] for r in v_tc[2:] if r[tc_tid] == "Battle_Chapter01" and r[tc_txt].strip()]
                assert len(ch1_texts) >= 10, f"Too few Battle_Chapter01 tutorial texts: {len(ch1_texts)}"
                assert len(set(ch1_texts)) > len(ch1_texts) // 2, f"TutorialCommand text collision detected in {lang}"

                _, v_cu = read_csv_bytes(vz.read("ClassUp/ClassUpLevelParameter.csv", pwd=PW))
                cu_h = v_cu[1]
                c_ct, c_st, c_lv, c_ed = cu_h.index("CharacterType"), cu_h.index("SoldierType"), cu_h.index("Level"), cu_h.index("EffectDescription")
                for r in v_cu[2:]:
                    if r[c_ct] == "1" and r[c_st] == "4" and r[c_lv] in ("1", "2", "3"):
                        assert "沒有特殊效果" not in r[c_ed] and "No special" not in r[c_ed], (
                            f"ClassUp Main Shooter lv={r[c_lv]} corrupted in {lang}: {r[c_ed]!r}"
                        )

        raw_zip = open(out_zip, "rb").read()
        md5 = hashlib.md5(raw_zip).hexdigest()
        slot_idx = LANG_SLOT_INDEX[lang]
        guid = f"6000{slot_idx:04x}-{md5[0:4]}-4{md5[4:7]}-8{md5[7:10]}-{md5[10:22]}"
        skill_total_merged = sum(skill_stats["by_st"].values())
        skill_rec_merged = sum(skill_stats["by_st"].get(st, 0) for st in SKILL_LIST_RECOVERED_SETTING_TYPES)
        skill_rec_changed = sum(skill_stats["changed_by_st"].get(st, 0) for st in SKILL_LIST_RECOVERED_SETTING_TYPES)
        lang_meta = {
            "guid": guid,
            "zip_file": os.path.basename(out_zip),
            "size": len(raw_zip),
            "md5": md5,
            "entries": len(entries),
            "tables_localized": tables_loc,
            "cells_localized": total_cells_loc,
            "dates_extended_9999": total_dates_ext,
        }
        if lang != "ja":
            lang_meta["skill_list_cells_merged"] = skill_total_merged
            lang_meta["skill_list_recovered_st20_21_26_28"] = skill_rec_merged
            lang_meta["skill_list_recovered_changed"] = skill_rec_changed
            lang_meta["skill_list_by_setting_type"] = {
                st: skill_stats["by_st"].get(st, 0) for st in SKILL_LIST_TEXT_SETTING_TYPES
            }
            lang_meta["numeric_cells_verified_unchanged"] = numeric_cells_checked
        meta["languages"][lang] = lang_meta
        extra_msg = ""
        if lang != "ja":
            extra_msg = (
                f", skill_total={skill_total_merged:,} "
                f"(st20/21/26/28={skill_rec_merged:,}, changed={skill_rec_changed:,}), "
                f"numeric_0_mut={numeric_cells_checked:,}"
            )
        print(
            f"  [{lang:5s}] {os.path.basename(out_zip)}: {len(raw_zip):,} B, md5={md5[:12]}, "
            f"tables_loc={tables_loc}, cells_loc={total_cells_loc:,}, dates_9999={total_dates_ext:,}{extra_msg}"
        )

    meta_path = os.path.join(OUT_DIR, "master_meta.json")
    with open(meta_path, "w", encoding="utf-8") as f:
        json.dump(meta, f, indent=2, ensure_ascii=False)
    print(f"Saved {meta_path}")


if __name__ == "__main__":
    main()
