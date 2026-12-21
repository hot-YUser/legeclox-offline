package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fieldSpec struct {
	name string
	kind string // "str", "num", "bool", "arr", "obj"
}

type endpointContract struct {
	method       string
	path         string
	query        string
	body         string
	resultKind   string // "obj", "arr", "none"
	topFields    []fieldSpec
	resultFields []fieldSpec
}

func checkJSONKind(v any, kind string) bool {
	if v == nil {
		return false
	}
	switch kind {
	case "str":
		_, ok := v.(string)
		return ok
	case "num":
		_, ok := v.(float64)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "arr":
		_, ok := v.([]any)
		return ok
	case "obj":
		_, ok := v.(map[string]any)
		return ok
	}
	return true
}

func TestAll189EndpointContracts(t *testing.T) {
	contracts := []endpointContract{

		{method: "POST", path: "abyssal_maze/reset", query: "", body: "{\"master_season_id\":\"AbyssalMaze_0012\",\"preset_master_id\":\"17_AbyssalMaze_0012\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"abyssal_maze", "obj"}, {"abyssal_maze_cleared_battle_list", "arr"}, {"abyssal_maze_gained_effect_list", "arr"}, {"abyssal_maze_selectable_door_list", "arr"}, {"abyssal_maze_selectable_effect_list", "arr"}, {"challenge_character_list", "arr"}}},
		{method: "POST", path: "abyssal_maze/select_door", query: "", body: "{\"master_season_id\":\"AbyssalMaze_0012\",\"door_id\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"abyssal_maze", "obj"}, {"abyssal_maze_selectable_effect_list", "arr"}}},
		{method: "POST", path: "abyssal_maze/select_effect", query: "", body: "{\"master_season_id\":\"AbyssalMaze_0012\",\"effect_id\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"abyssal_maze", "obj"}, {"abyssal_maze_challenge_character_list", "arr"}}},
		{method: "POST", path: "abyssal_maze/select_preset", query: "", body: "{\"master_season_id\":\"AbyssalMaze_0012\",\"preset_master_id\":\"17_AbyssalMaze_0012\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"abyssal_maze", "obj"}}},
		{method: "POST", path: "abyssal_maze/update", query: "", body: "{\"master_season_id\":\"AbyssalMaze_0012\",\"preset_master_id\":\"17_AbyssalMaze_0012\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"abyssal_maze", "obj"}, {"abyssal_maze_cleared_battle_list", "arr"}, {"abyssal_maze_gained_effect_list", "arr"}, {"abyssal_maze_selectable_door_list", "arr"}, {"abyssal_maze_selectable_effect_list", "arr"}, {"challenge_character_list", "arr"}, {"highest_position", "num"}, {"preset", "arr"}}},
		{method: "POST", path: "account_link_auth/create_code", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"account_link_code", "str"}, {"expiration_date", "str"}}},
		{method: "GET", path: "account_link_auth/exist_id", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"account_link_code", "str"}, {"expiration_date", "str"}}},
		{method: "GET", path: "account_link_auth/player_profile", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"find_result", "bool"}, {"is_deleted", "bool"}, {"last_login_time", "str"}, {"master_rank", "num"}, {"name", "str"}, {"player_account_id", "num"}, {"profile_character_master_id", "str"}, {"profile_frame_resource_id", "str"}, {"rank", "num"}}},
		{method: "POST", path: "account_link_un_auth/account_link", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"application_user_password", "str"}, {"is_deleted", "bool"}, {"player_account_id", "str"}, {"reason", "str"}}},
		{method: "POST", path: "account_link_un_auth/account_link_for_make_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"application_user_password", "str"}, {"is_deleted", "bool"}, {"player_account_id", "str"}, {"reason", "str"}}},
		{method: "POST", path: "account_link_un_auth/delete_code", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "account_link_un_auth/exist_code", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"find_result", "bool"}, {"is_deleted", "bool"}, {"last_login_time", "str"}, {"master_rank", "num"}, {"name", "str"}, {"player_account_id", "num"}, {"profile_character_master_id", "str"}, {"profile_frame_resource_id", "str"}, {"rank", "num"}}},
		{method: "POST", path: "adventure/read", query: "", body: "{\"master_quest_group_id\":\"Main_01_01\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"adventure_read", "obj"}}},
		{method: "POST", path: "age/monthly_purchased", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MonthlyPurchased", "obj"}}},
		{method: "GET", path: "announcement/get_all", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"announce_list", "obj"}}},
		{method: "POST", path: "announcement/read", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "announcement/reset_visual_skip_target", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "announcement/update_visual_skip_target", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "baggage/breakLimitEquipment", query: "", body: "{\"targetEquipmentUserId\":300001,\"consumeEquipmentUserId\":0}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"preset_list", "arr"}, {"removedEquipmentUserId", "num"}, {"targetEquipment", "obj"}}},
		{method: "POST", path: "baggage/break_limit_amulet", query: "", body: "{\"target_amulet_user_id\":400001,\"consume_amulet_user_id\":0}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"mission_progress_list", "arr"}, {"preset_list", "arr"}, {"removed_amulet_user_id", "num"}, {"support_character", "obj"}, {"target_amulet", "obj"}}},
		{method: "POST", path: "baggage/enchantEquipmentFix", query: "", body: "{\"targetEquipmentUserId\":300001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"targetEquipment", "obj"}}},
		{method: "POST", path: "baggage/enchantEquipmentStart", query: "", body: "{\"targetEquipmentUserId\":300001,\"enchantItemMasterId\":\"Enchant_04\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"targetEquipment", "obj"}}},
		{method: "POST", path: "baggage/enchant_equipment_start_bulk", query: "", body: "{\"target_equipment_user_id\":300001,\"enchant_item_master_id\":\"Enchant_04\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"as_requested", "bool"}, {"cost_items", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"targetEquipment", "obj"}}},
		{method: "POST", path: "baggage/enhanceEquipmentByItem", query: "", body: "{\"targetEquipmentUserId\":300001,\"enhanceItemSettingList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"targetEquipment", "obj"}}},
		{method: "POST", path: "baggage/enhance_amulet_bulk", query: "", body: "{\"target_amulet_user_id\":400001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"mission_progress_list", "arr"}, {"preset_list", "arr"}, {"support_character", "obj"}, {"target_amulet", "obj"}}},
		{method: "POST", path: "baggage/enhance_amulet_by_item", query: "", body: "{\"target_amulet_user_id\":400001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"items", "obj"}, {"main_character", "obj"}, {"support_character", "obj"}, {"target_amulet", "obj"}}},
		{method: "POST", path: "baggage/enhance_equipment_bulk", query: "", body: "{\"target_equipment_user_id\":300001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"mission_progress_list", "arr"}, {"preset_list", "arr"}, {"removed_equipment_user_id_list", "arr"}, {"target_equipment", "obj"}}},
		{method: "POST", path: "baggage/lock", query: "", body: "{\"equipmentIdList\":[],\"amulet_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"amulet_list", "arr"}, {"equipmentList", "arr"}}},
		{method: "POST", path: "baggage/lock_item", query: "", body: "{\"item_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_list", "arr"}}},
		{method: "POST", path: "baggage/sell_amulet", query: "", body: "{\"amulet_user_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"auto_sell_item_list", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"preset_list", "arr"}}},
		{method: "POST", path: "baggage/sell_equipment", query: "", body: "{\"equipmentUserIdList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"auto_sell_item_list", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"preset_list", "arr"}}},
		{method: "POST", path: "baggage/sell_item", query: "", body: "{\"item_data_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}}},
		{method: "POST", path: "baggage/set_auto_sell_item", query: "", body: "{\"master_item_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"auto_sell_item_id_list", "arr"}}},
		{method: "POST", path: "baggage/synthesis_amulet", query: "", body: "{\"target_amulet_user_id\":400001,\"consume_amulet_user_id\":0}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"main_character", "obj"}, {"player_all_asset", "obj"}, {"preset_list", "arr"}, {"removed_amulet_user_id", "num"}, {"support_character", "obj"}, {"target_amulet", "obj"}}},
		{method: "POST", path: "battle/fail", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"InvasionQuestSlot", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "battle/start", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "battle/win", query: "", body: "{\"questId\":\"Main_01_01_01\",\"mainCharacterIdList\":[\"Ch000100101\"]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"InvasionQuestSlot", "arr"}, {"MissionProgressList", "arr"}, {"TowerQuestRecord", "obj"}, {"abyssal_maze_cleared_battle_list", "arr"}, {"abyssal_maze_selectable_door_list", "arr"}, {"abyssal_maze_selectable_effect_list", "arr"}, {"auto_sell_item_list", "arr"}, {"battle_formation_list", "arr"}, {"challenge_character_list", "arr"}, {"daily_reward_received", "obj"}, {"event_score_attack", "obj"}, {"guild_internal_data", "obj"}, {"items", "obj"}, {"justReleasedQuestGroupId", "str"}, {"limited_mission_progress_list", "arr"}, {"mainCharacterList", "arr"}, {"player_all_asset", "obj"}, {"quest_result_temp", "obj"}, {"supportCharacterList", "arr"}, {"userData", "obj"}, {"userQuestTreasureBox", "arr"}}},
		{method: "GET", path: "board_game/reward_receipt_history", query: "?master_board_game_id=BoardGame_2026_10", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"boardGameRewardReceiptHistoryList", "arr"}}},
		{method: "POST", path: "board_game/roll", query: "", body: "{\"master_board_game_id\":\"BoardGame_2026_10\",\"roll_type\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"auto_sell_item_list", "arr"}, {"boardGame", "obj"}, {"boardGameDailyRolledCount", "obj"}, {"boardGameEffectEventList", "arr"}, {"boardGameResultValueObjectList", "arr"}, {"boardGameRewardReceiptHistoryList", "arr"}, {"fragmentReceiveCountIncrease", "obj"}, {"limited_mission_progress_list", "arr"}, {"newReceiveGaugeRewardList", "arr"}, {"player_all_asset", "obj"}}},
		{method: "POST", path: "board_game/update", query: "", body: "{\"master_board_game_id\":\"BoardGame_2026_10\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"boardGame", "obj"}, {"boardGameDailyRolledCountList", "arr"}, {"boardGameEffectEventList", "arr"}, {"fragmentReceiveCountIncrease", "obj"}}},
		{method: "POST", path: "character/break_limit", query: "", body: "{\"characterId\":\"Ch000100101\",\"requestCount\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"player_all_asset", "obj"}, {"support_character", "obj"}}},
		{method: "POST", path: "character/break_limit_bulk", query: "", body: "{\"bulkInfoList\":[{\"characterId\":\"Ch000100101\",\"requestCount\":1}]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_characters", "arr"}, {"player_all_asset", "obj"}, {"support_characters", "arr"}}},
		{method: "POST", path: "character/change_skill", query: "", body: "{\"characterId\":\"Ch000100101\",\"skillIdList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"SkillIdList", "arr"}, {"main_character", "obj"}}},
		{method: "POST", path: "character/engage", query: "", body: "{\"master_main_character_id\":\"Ch000100101\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"SkillIdList", "arr"}, {"engaged_character_id_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"preset_list", "arr"}}},
		{method: "POST", path: "character/enhance", query: "", body: "{\"characterId\":\"Ch000100101\",\"type\":0,\"itemList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"guild_internal_data", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"player_all_asset", "obj"}, {"support_character", "obj"}}},
		{method: "POST", path: "character/enhance_bulk", query: "", body: "{\"type\":0,\"bulkInfoList\":[{\"characterId\":\"Ch000100101\",\"itemList\":[]}]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"guild_internal_data", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character_list", "arr"}, {"player_all_asset", "obj"}, {"support_character_list", "arr"}}},
		{method: "POST", path: "character/equip", query: "", body: "{\"characterId\":\"Ch000100101\",\"attachingEquipmentIdList\":[],\"detachingEquipmentIdList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"attachingEquipmentList", "arr"}, {"change_equipment_data_list", "arr"}, {"detachingEquipmentList", "arr"}, {"invalidated_character_list", "arr"}, {"limited_mission_progress_list", "arr"}}},
		{method: "POST", path: "character/equip_amulet", query: "", body: "{\"character_id\":\"Ch000200101\",\"attaching_amulet_id_list\":[],\"detaching_amulet_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"attaching_amulet_list", "arr"}, {"detaching_amulet_list", "arr"}, {"invalidated_character_list", "arr"}, {"invalidated_linked_character_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"mission_progress_list", "arr"}}},
		{method: "POST", path: "character/exchange_class_fragment", query: "", body: "{\"master_item_id\":\"Item_Currency_Gold\",\"exchange_count\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"items", "obj"}, {"present_item_format_list", "arr"}}},
		{method: "POST", path: "character/favorite", query: "", body: "{\"favoriteCharacterIds\":[\"Ch000100101\"]}", resultKind: "arr", topFields: []fieldSpec{{"MissionProgressList", "arr"}}, resultFields: []fieldSpec{}},
		{method: "POST", path: "character/link", query: "", body: "{\"mainCharacterMasterId\":\"Ch000100101\",\"supportCharacterMasterId\":\"Ch000200101\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"forcedMainCharacter", "obj"}, {"forcedSupportCharacter", "obj"}, {"limited_mission_progress_list", "arr"}, {"link_change_list", "arr"}, {"linkedMainCharacter", "obj"}, {"linkedSupportCharacter", "obj"}}},
		{method: "POST", path: "character/receive_fragment", query: "", body: "{\"masterCharacterId\":\"Ch000100101\",\"count\":1,\"isMain\":true,\"masterItemId\":\"Item_Currency_Gold\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"LimitedMissionProgressList", "arr"}, {"MissionProgressList", "arr"}, {"TodayReceivedFragmentList", "arr"}, {"item_format_list", "arr"}, {"items", "obj"}}},
		{method: "POST", path: "character/update_profile", query: "", body: "{\"confirmCategory\":1,\"confirmedValueList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"newProfileVoiceList", "arr"}, {"newTextStoryList", "arr"}}},
		{method: "POST", path: "chat/fetch_messages", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"errorMessage", "str"}, {"messages", "arr"}}},
		{method: "POST", path: "chat/message", query: "", body: "{\"roomId\":1,\"type\":1,\"body\":\"contract check\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"errorMessage", "str"}}},
		{method: "POST", path: "chat/read_state", query: "", body: "{\"roomId\":1,\"readMessageId\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"state", "obj"}}},
		{method: "GET", path: "chat/read_status", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"status", "arr"}}},
		{method: "GET", path: "chat/rooms", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"rooms", "arr"}}},
		{method: "POST", path: "class_up/level_down", query: "", body: "{\"master_character_id\":\"Ch000100101\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"player_all_asset", "obj"}, {"support_character", "obj"}}},
		{method: "POST", path: "class_up/level_up", query: "", body: "{\"master_character_id\":\"Ch000100101\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"main_character", "obj"}, {"player_all_asset", "obj"}, {"support_character", "obj"}}},
		{method: "POST", path: "client/error", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "contents_release/read", query: "", body: "{\"content_id\":[1]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"contents_release_read_list", "arr"}}},
		{method: "POST", path: "contents_release_tutorial/read", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "debug/debug_time", query: "", body: "{\"timeStamp\":1760000000}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"debugUserTimeStamp", "num"}}},
		{method: "POST", path: "friend/accept_friend_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"friend_accept_status", "num"}, {"friend_list", "arr"}, {"friend_notify_status", "obj"}, {"friend_request_list", "arr"}, {"limited_mission_progress_list", "arr"}}},
		{method: "POST", path: "friend/apply_friend_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"friend_apply_list", "arr"}, {"friend_apply_status", "num"}, {"friend_list", "arr"}, {"friend_notify_status", "obj"}, {"limited_mission_progress_list", "arr"}, {"target_deleted", "bool"}}},
		{method: "POST", path: "friend/block_friend", query: "", body: "{\"target_player_id\":200001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"friend_list", "arr"}, {"friend_notify_status", "obj"}, {"target_deleted", "bool"}}},
		{method: "POST", path: "friend/block_player", query: "", body: "{\"target_player_id\":200001}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"target_deleted", "bool"}}},
		{method: "GET", path: "friend/get_friend_list", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"friend_list", "arr"}}},
		{method: "POST", path: "friend/get_player_profile", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"AllTotalBattlePower", "num"}, {"CharacterQuestCount", "num"}, {"CharacterStoryCount", "num"}, {"EquipmentList", "arr"}, {"LatestUserMainQuest", "obj"}, {"LatestUserSubQuest", "obj"}, {"MainCharacterCount", "num"}, {"SetSkillList", "arr"}, {"SubQuestAchievementHistoryCount", "num"}, {"SubQuestTrialHistoryCount", "num"}, {"SupportCharacterCount", "num"}, {"SupportCharacterListLinkedTopN", "arr"}, {"TopNMainCharacterList", "arr"}, {"TowerQuestRecord", "obj"}, {"UserProfile", "obj"}, {"amulet_list", "arr"}, {"engaged_character_id_list", "arr"}, {"target_deleted", "bool"}}},
		{method: "POST", path: "friend/load_friend_data", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"block_player_list", "arr"}, {"daily_friend_coin", "num"}, {"daily_send_friend_coin_number", "num"}, {"friend_apply_list", "arr"}, {"friend_list", "arr"}, {"friend_notify_status", "obj"}, {"friend_request_list", "arr"}, {"get_friend_coin", "num"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}}},
		{method: "POST", path: "friend/reject_all_friend_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"friend_notify_status", "obj"}, {"friend_request_list", "arr"}}},
		{method: "POST", path: "friend/reject_friend_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"friend_notify_status", "obj"}, {"friend_request_list", "arr"}}},
		{method: "POST", path: "friend/release_block_player", query: "", body: "{\"target_player_id\":200001}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "friend/release_friend", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"friend_list", "arr"}, {"friend_notify_status", "obj"}}},
		{method: "GET", path: "friend/search_friend_candidate", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"user_list", "arr"}}},
		{method: "POST", path: "friend/search_player", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"user_list", "arr"}}},
		{method: "POST", path: "friend/send_friend_coin", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"daily_friend_coin", "num"}, {"daily_send_friend_coin_number", "num"}, {"friend_notify_status", "obj"}, {"get_friend_coin", "num"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}}},
		{method: "GET", path: "gacha/emission_history", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"gacha_emission_history", "arr"}}},
		{method: "GET", path: "gacha/list", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"UserAssetBoxGachaGroupList", "arr"}, {"UserAssetGachaGroupList", "arr"}, {"UserAssetSelectPickCharacterList", "arr"}}},
		{method: "POST", path: "gacha/roll", query: "", body: "{\"gachaGroupId\":\"NPick00001\",\"gachaId\":\"NPick00001_01\",\"buttonId\":\"single\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"BonusList", "arr"}, {"CurrentGachaInfo", "obj"}, {"GachaEmisions", "obj"}, {"MissionProgressList", "arr"}, {"UserAssetBoxGachaGroupList", "arr"}, {"UserAssetGachaGroupList", "arr"}, {"bonus_player_all_asset", "obj"}, {"isGachaPeriod", "bool"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}}},
		{method: "POST", path: "gacha/select_character", query: "", body: "{\"gacha_group_id\":\"SelectPick00001\",\"master_character_id_list\":[\"Ch000100101\"]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"gacha_group_id", "str"}, {"select_pick_reset_count", "num"}, {"user_select_character_list", "arr"}}},
		{method: "POST", path: "gacha/select_character_update", query: "", body: "{\"gacha_group_id\":\"SelectPick00001\",\"master_character_id_list\":[\"Ch000100101\"]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"gacha_group_id", "str"}, {"select_pick_reset_count", "num"}, {"user_select_character_list", "arr"}}},
		{method: "POST", path: "guild/accept_join_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/cancel_join_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_id", "num"}, {"request_list", "arr"}}},
		{method: "POST", path: "guild/change_master", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/change_roll", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/create", query: "", body: "{\"guild_name\":\"Contract Guild\",\"joining_condition\":1,\"play_style\":1,\"emblem_master_id\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/exile_member", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "GET", path: "guild/get_candidate_list", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"recruit_list", "arr"}, {"request_list", "arr"}}},
		{method: "POST", path: "guild/get_guild_profile", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_internal_data", "obj"}, {"guild_master_force_change_data", "obj"}, {"join_restriction_release_date", "num"}}},
		{method: "GET", path: "guild/get_profile", query: "?guild_id=200001", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_public_data", "obj"}}},
		{method: "POST", path: "guild/reject_join_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "GET", path: "guild/search_guild", query: "?guild_name=", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"recruit_list", "arr"}, {"request_list", "arr"}}},
		{method: "POST", path: "guild/send_join_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_id", "num"}, {"guild_internal_data", "obj"}, {"request_list", "arr"}}},
		{method: "POST", path: "guild/update_information_message", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/update_setting", query: "", body: "{\"joining_condition\":1,\"play_style\":1,\"emblem_master_id\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "legend_mastery/enhance_legend", query: "", body: "{\"legend_enhance_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"legend_enhance_info_list", "arr"}, {"player_all_asset", "obj"}, {"update_character_info", "obj"}}},
		{method: "POST", path: "legend_mastery/enhance_master", query: "", body: "{\"master_enhance_level\":40}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"master_enhance_info", "obj"}, {"player_all_asset", "obj"}, {"update_character_info", "obj"}}},
		{method: "POST", path: "legend_mastery/enhance_tenmei", query: "", body: "{\"tenmei_enhance_group_id\":1,\"tenmei_enhance_level\":120}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"player_all_asset", "obj"}, {"tenmei_enhance_info", "obj"}, {"update_character_info", "obj"}}},
		{method: "POST", path: "login_bonus/receive", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"BonusDay", "num"}, {"BonusList", "arr"}, {"player_all_asset", "obj"}, {"present_count", "num"}}},
		{method: "GET", path: "master/load_gacha_providing_ratio_master_data", query: "?firstTableId=First_NPick00001_01", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"master_gacha", "obj"}}},
		{method: "GET", path: "master/load_gacha_providing_ratio_select_pick_master_data", query: "?firstTableId=First_SelectPick00001_01", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"master_gacha", "obj"}}},
		{method: "GET", path: "master/load_master_data", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"master_gacha", "obj"}, {"master_reward", "obj"}}},
		{method: "GET", path: "master_data/get_version", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MasterDataVersionGuid", "str"}}},
		{method: "POST", path: "master_rank/release_jewel", query: "", body: "{\"master_cost_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"after_master_rank", "num"}, {"before_master_rank", "num"}, {"limited_mission_progress_list", "arr"}, {"master_rank_data", "obj"}, {"mission_progress_list", "arr"}, {"player_all_items", "obj"}, {"target_cost_id_list", "arr"}, {"userCharacterList", "obj"}, {"user_data", "obj"}}},
		{method: "POST", path: "memory_book/release_memories", query: "", body: "{\"master_book_type\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character_list", "arr"}, {"memory_book", "obj"}, {"support_character_list", "arr"}}},
		{method: "POST", path: "memory_book/release_memory", query: "", body: "{\"master_node_id\":\"MB_Node_01\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"main_character_list", "arr"}, {"memory_book", "obj"}, {"support_character_list", "arr"}}},
		{method: "POST", path: "mission/receive_limited_reward", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "mission/receive_reward", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "mission/receive_total_reward", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"mission_total_reward_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "oracle_liberator/receive_reward", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"oracle_liberator_stage_expedition_list", "arr"}, {"oracle_liberator_stamina_expedition", "obj"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"receive_reward_stage_list", "arr"}, {"receive_reward_stamina_count", "num"}}},
		{method: "POST", path: "oracle_liberator/reset_oracle", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "oracle_liberator/restart_stage_exploration", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"oracle_liberator_stage_expedition", "obj"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"received_count", "num"}}},
		{method: "POST", path: "oracle_liberator/select_oracle", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"oracle_liberator_into", "obj"}}},
		{method: "POST", path: "oracle_liberator/start_stage_exploration", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"oracle_liberator_stage_expedition", "obj"}}},
		{method: "POST", path: "oracle_liberator/stop_stage_exploration", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"received_count", "num"}}},
		{method: "POST", path: "oracle_liberator/update", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"oracle_liberator_into_list", "arr"}, {"oracle_liberator_stage_expedition_list", "arr"}, {"oracle_liberator_stamina_expedition", "obj"}}},
		{method: "POST", path: "payment/delete_payment_info", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"xgHttpStatus", "num"}}},
		{method: "GET", path: "payment/get_payment_info", query: "?isNeedProductMaster=false", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"productList", "arr"}, {"ratingId", "str"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "GET", path: "payment/get_product_purchase_reservation", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"unprocessedList", "arr"}}},
		{method: "GET", path: "payment/get_stone_balance_detail", query: "?platformId=offline&deviceId=offline&ratingId=r18&isDmmAll=false", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"PaymentBalanceList", "arr"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "payment/start_purchasing", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"ratingId", "str"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "payment/update_free_currency", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"ratingId", "str"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "payment/update_purchasing", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MonthlyPurchased", "obj"}, {"deviceId", "str"}, {"freeStoneBalance", "num"}, {"item_format_list", "arr"}, {"items", "obj"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"present_count", "num"}, {"present_item_format_list", "arr"}, {"ratingId", "str"}, {"shop_service_available_list", "arr"}, {"shop_stock_info", "obj"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "payment/update_use_currency", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"ratingId", "str"}, {"status", "str"}, {"type", "str"}, {"unprocessedList", "arr"}, {"xgHttpStatus", "num"}}},
		{method: "GET", path: "ping", query: "", body: "", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "GET", path: "present/list", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"presentHistoryList", "arr"}, {"presentList", "arr"}}},
		{method: "POST", path: "present/receive", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"failedPresentListByExpiration", "arr"}, {"failedPresentListByPossessionLimit", "arr"}, {"failedPresentListByReceiptDeadline", "arr"}, {"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_count", "num"}, {"successfulPresentList", "arr"}}},
		{method: "POST", path: "present/receive_bulk", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"failedPresentListByExpiration", "arr"}, {"failedPresentListByPossessionLimit", "arr"}, {"failedPresentListByReceiptDeadline", "arr"}, {"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_count", "num"}, {"successfulPresentList", "arr"}}},
		{method: "POST", path: "preset/get_or_new", query: "", body: "{\"preset_master_id\":\"1_Main\",\"create_empty\":0}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"preset", "arr"}}},
		{method: "POST", path: "preset/restore", query: "", body: "{\"preset_master_id\":\"1_Main\",\"parameters\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"preset", "arr"}}},
		{method: "POST", path: "preset/update_formation", query: "", body: "{\"preset_master_id\":\"1_Main\",\"formations\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"preset", "arr"}}},
		{method: "GET", path: "privacy_policy/get_version", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"GameCurrencyVersion", "str"}, {"PrivacyPolicyVersion", "str"}, {"TermsVersion", "str"}}},
		{method: "POST", path: "quest/end", query: "", body: "{\"quest_id\":\"Main_01_01_01\",\"is_clear\":true}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"event_reward_info", "obj"}, {"first_drop_list", "arr"}, {"item_format_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"quests", "arr"}, {"unlock_content_list", "arr"}}},
		{method: "POST", path: "quest/end_adv", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "quest/get_invasion", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"InvasionQuestSlot", "arr"}}},
		{method: "POST", path: "quest/skip", query: "", body: "{\"questId\":\"Main_01_01_01\",\"skipCount\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"AchievementList", "arr"}, {"InvasionQuestSlot", "arr"}, {"MissionProgressList", "arr"}, {"TowerQuestRecord", "obj"}, {"TrialList", "arr"}, {"UserData", "obj"}, {"WeeklySkipQuest", "obj"}, {"WeeklySkipQuestList", "arr"}, {"auto_sell_item_list", "arr"}, {"daily_reward_received", "obj"}, {"guild_internal_data", "obj"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"quest_result_temp", "obj"}, {"userData", "obj"}, {"userQuest", "obj"}, {"userQuestList", "arr"}}},
		{method: "POST", path: "quest/skip_daily", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"WeeklySkipQuestList", "arr"}, {"achievement_list", "arr"}, {"auto_sell_item_list", "arr"}, {"daily_reward_received_list", "arr"}, {"guild_internal_data", "obj"}, {"limited_mission_progress_list", "arr"}, {"mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"quest_result_temp", "obj"}, {"trial_list", "arr"}, {"user_data", "obj"}, {"user_quest_list", "arr"}}},
		{method: "POST", path: "quest/skip_sub_quest_bulk", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"AchievementList", "arr"}, {"InvasionQuestSlot", "arr"}, {"MissionProgressList", "arr"}, {"TrialList", "arr"}, {"UserData", "obj"}, {"WeeklySkipQuest", "obj"}, {"WeeklySkipQuestList", "arr"}, {"auto_sell_item_list", "arr"}, {"daily_reward_received", "obj"}, {"guild_internal_data", "obj"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}, {"quest_result_temp", "obj"}, {"userQuest", "obj"}}},
		{method: "POST", path: "quest/skip_tower_quest", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"TowerQuestRecord", "obj"}, {"items", "obj"}, {"limited_mission_progress_list", "arr"}, {"quest_result_temp", "obj"}, {"userData", "obj"}, {"userQuestList", "arr"}}},
		{method: "POST", path: "quest/start", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"quest_seed", "str"}}},
		{method: "POST", path: "quest/sub_quest_skip_filter", query: "", body: "{\"chapter_selections\":[1,2],\"item_tool_stamina_enabled_r\":true,\"item_tool_stamina_enabled_sr\":false}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"SubQuestSkipFilter", "obj"}}},
		{method: "POST", path: "ranking/load_abyssal_maze_ranking_data", query: "", body: "{}", resultKind: "arr", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "ranking/load_character_ranking_data", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"ranking_list", "arr"}, {"self_ranking", "obj"}}},
		{method: "POST", path: "ranking/load_event_score_attack_ranking_data", query: "", body: "{}", resultKind: "arr", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "ranking/load_guild_quest_ex_ranking_data", query: "", body: "{\"schedule_id\":57,\"aggregation_type\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"ranking_list", "arr"}, {"ranking_mater_id", "str"}, {"self_ranking", "obj"}, {"value_description", "str"}}},
		{method: "POST", path: "ranking/load_ranking_data", query: "", body: "{\"schedule_id\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"ranking_list", "arr"}, {"ranking_mater_id", "str"}, {"self_ranking", "obj"}, {"value_description", "str"}}},
		{method: "GET", path: "ranking/load_ranking_schedule_data", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"ranking_schedule_list", "arr"}}},
		{method: "POST", path: "recollection/delete_list", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "GET", path: "recollection/get_list", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"recollection_cleard_characters", "arr"}}},
		{method: "POST", path: "select_ticket/use", query: "", body: "{\"select_ticket\":{\"sheet_type\":1,\"master_id\":\"Item_Currency_Gold\",\"amount\":1}}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}}},
		{method: "POST", path: "serial_code/use_serial_code", query: "", body: "{\"code\":\"TEST\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"error_code", "num"}, {"item_format_list", "arr"}}},
		{method: "POST", path: "shop/exchange", query: "", body: "{\"ShopId\":\"Shop_01\",\"GoodsId\":\"Item_Currency_Gold\",\"ExchangeCount\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"item_format_list", "arr"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"ratingId", "str"}, {"shop_service_available_list", "arr"}, {"shop_stock_info", "obj"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "shop/exchange_bulk", query: "", body: "{\"ShopId\":\"Shop_01\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"shop_stock_info", "obj"}}},
		{method: "POST", path: "shop/exchange_list", query: "", body: "{\"ExchangeList\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"deviceId", "str"}, {"freeStoneBalance", "num"}, {"item_format_list", "arr"}, {"paidStoneBalance", "num"}, {"paymentId", "str"}, {"platformId", "str"}, {"player_all_asset", "obj"}, {"present_item_format_list", "arr"}, {"ratingId", "str"}, {"shop_service_available_list", "arr"}, {"shop_stock_info", "obj"}, {"status", "str"}, {"type", "str"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "shop/fragment_exchange", query: "", body: "{\"item_id_list\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"item_format_list", "arr"}, {"items", "obj"}, {"present_item_format_list", "arr"}}},
		{method: "POST", path: "shop/get_re_event_shop_old_stock_info", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"old_event_goods", "arr"}}},
		{method: "POST", path: "shop/get_re_event_shop_stock_info", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"re_event_goods", "arr"}}},
		{method: "GET", path: "slot/get_data", query: "?event_id=Eve_Slot_001", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"slot_user_data", "obj"}}},
		{method: "POST", path: "slot/play", query: "", body: "{\"event_id\":\"Eve_Slot_001\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"slot_play_data", "obj"}, {"slot_user_data", "obj"}}},
		{method: "POST", path: "story/confirm", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"UserCharacterStoryList", "arr"}}},
		{method: "POST", path: "story/read", query: "", body: "{\"master_character_id\":\"Ch000100101\",\"story_id\":\"Story_01\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"CharacterStory", "obj"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}}},
		{method: "GET", path: "title/get_title_info", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"background_prefab_name", "str"}, {"bgm_resource_id", "str"}, {"logo_scale", "num"}}},
		{method: "POST", path: "training_board/upgrade_board", query: "", body: "{\"CharacterId\":\"Ch000100101\",\"Nodes\":[]}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MainCharacter", "obj"}, {"MissionProgressList", "arr"}, {"SkillList", "arr"}, {"SupportCharacter", "obj"}, {"TrainingNodes", "arr"}, {"limited_mission_progress_list", "arr"}, {"player_all_asset", "obj"}}},
		{method: "POST", path: "tutorial/progress", query: "", body: "{\"stage\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"TutorialProgress", "obj"}, {"player_all_asset", "obj"}}},
		{method: "POST", path: "user/account_logical_delete", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "user/authenticate_player_account", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"accessToken", "str"}, {"idToken", "str"}}},
		{method: "POST", path: "user/change_mypage_background", query: "", body: "{}", resultKind: "none", topFields: []fieldSpec{}, resultFields: []fieldSpec{}},
		{method: "POST", path: "user/change_player_message", query: "", body: "{\"player_message\":\"Hello\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"player_message", "str"}}},
		{method: "POST", path: "user/change_player_name", query: "", body: "{\"alterName\":\"\u968a\u9577\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"alterName", "str"}}},
		{method: "POST", path: "user/change_profile_character_frame", query: "", body: "{\"master_character_id\":\"Ch000100101\",\"master_item_id\":\"Item_PlayerIconFrame_0000\"}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "user/create_player_account", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"applicationUserPassword", "str"}, {"playerId", "str"}}},
		{method: "POST", path: "user/create_player_account_for_dmm_game_player", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"applicationUserPassword", "str"}, {"playerId", "str"}}},
		{method: "POST", path: "user/create_player_account_for_make_request", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"applicationUserPassword", "str"}, {"playerId", "str"}}},
		{method: "POST", path: "user/expired_medal_exchanged", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"expired_medal_exchanged", "obj"}, {"player_all_asset", "obj"}}},
		{method: "POST", path: "user/link_dmm_games_player_account", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"applicationUserPassword", "str"}, {"playerId", "str"}}},
		{method: "POST", path: "user/link_player_account_for_dmm_game_player", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"applicationUserPassword", "str"}, {"playerId", "str"}}},
		{method: "POST", path: "user/load_mypage_data", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"MissionProgressList", "arr"}, {"WeeklySkipQuestList", "arr"}, {"announce_list", "obj"}, {"expired_medal_exchanged_flag", "bool"}, {"friend_notify_status", "obj"}, {"guild_internal_data", "obj"}, {"having_service_expire_list", "arr"}, {"limited_mission_progress_list", "arr"}, {"present_count", "num"}}},
		{method: "GET", path: "user/load_simple_user_data", query: "", body: "", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"UserData", "obj"}, {"paidStoneBalance", "num"}}},
		{method: "POST", path: "user/load_user_data", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"AchievementList", "arr"}, {"CharacterList", "obj"}, {"FavoriteUserCharacter", "arr"}, {"ItemList", "obj"}, {"MissionProgressList", "arr"}, {"MonthlyPurchased", "obj"}, {"SetSkillList", "arr"}, {"SubQuestSkipFilter", "obj"}, {"TodayReceivedFragmentList", "arr"}, {"TowerQuestRecord", "obj"}, {"TrainingNode", "arr"}, {"TrialList", "arr"}, {"TutorialProgress", "obj"}, {"UserAssetBoxGachaGroupList", "arr"}, {"UserAssetGachaGroupList", "arr"}, {"UserCharacterStoryList", "arr"}, {"UserData", "obj"}, {"UserLoginBonusList", "arr"}, {"UserMyPageBackgroundList", "obj"}, {"UserQuestList", "arr"}, {"WeeklySkipQuestList", "arr"}, {"adventure_read_list", "arr"}, {"all_character_max_status_list", "arr"}, {"all_equipment_max_status_list", "arr"}, {"auto_sell_item_id_list", "arr"}, {"battle_formation_list", "arr"}, {"block_player_list", "arr"}, {"contents_release_read_list", "arr"}, {"contents_release_tutorial", "arr"}, {"daily_reward_received_list", "arr"}, {"engaged_character_id_list", "arr"}, {"event_info_list", "arr"}, {"freeStoneBalance", "num"}, {"friend_apply_list", "arr"}, {"is_battle_record_reset", "bool"}, {"is_new_one_time_operation", "bool"}, {"legend_mastery_list", "obj"}, {"limited_mission_progress_list", "arr"}, {"master_rank_data", "obj"}, {"memory_book", "obj"}, {"mission_total_reward_list", "arr"}, {"paidStoneBalance", "num"}, {"preset_list", "arr"}, {"shop_service_available_list", "arr"}, {"shop_stock_info", "obj"}, {"unlock_content_list", "arr"}, {"userQuestTreasureBox", "arr"}, {"xgHttpStatus", "num"}}},
		{method: "POST", path: "user/receive_dmm_premium", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"player_all_asset", "obj"}}},
		{method: "POST", path: "user/receive_one_time_operation", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"CharacterList", "obj"}, {"MissionProgressList", "arr"}, {"limited_mission_progress_list", "arr"}, {"present_count", "num"}, {"userQuestTreasureBox", "arr"}}},
		{method: "POST", path: "user/recover_stamina", query: "", body: "{\"RecoveryItemType\":\"Item_Tool_Stamina_SR\",\"recover_count\":1}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"ItemAmount", "num"}, {"ItemMasterId", "str"}, {"NoPayGemAmount", "num"}, {"PayGemAmount", "num"}, {"userData", "obj"}}},
		{method: "POST", path: "user/update_user_data", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"InvasionQuestSlot", "arr"}, {"MissionProgressList", "arr"}, {"achievementList", "arr"}, {"fragmentReceiveCountIncrease", "obj"}, {"limited_mission_progress_list", "arr"}, {"quest", "obj"}, {"trialList", "arr"}, {"unlock_content_list", "arr"}, {"userData", "obj"}}},
		{method: "POST", path: "guild/disband", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "guild/leave", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"guild_error_code", "num"}, {"guild_internal_data", "obj"}}},
		{method: "POST", path: "tutorial/skip", query: "", body: "{}", resultKind: "obj", topFields: []fieldSpec{}, resultFields: []fieldSpec{{"TutorialProgress", "obj"}, {"aren", "obj"}, {"clearedQuest", "arr"}, {"jeanne", "obj"}, {"michael", "obj"}, {"player_all_asset", "obj"}, {"userData", "obj"}}},
	}

	if len(contracts) != 188 {
		t.Fatalf("expected 188 JSON endpoints (+1 text tell-me-domain = 189), got %d", len(contracts))
	}

	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Verify 189th endpoint: plain-text /v1/tell-me-domain
	{
		req := httptest.NewRequest(http.MethodGet, "/v1/tell-me-domain", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "prod" {
			t.Fatalf("GET /v1/tell-me-domain failed: code=%d body=%q", rec.Code, rec.Body.String())
		}
	}

	for _, tc := range contracts {
		tc := tc
		t.Run(tc.method+"_"+tc.path, func(t *testing.T) {
			// Isolate destructive endpoints on their own temp state
			handler := h
			if tc.path == "tutorial/skip" || tc.path == "guild/disband" || tc.path == "guild/leave" {
				iso := newTestGameState(t, t.TempDir())
				handler = iso.NewHandler()
			}
			var buf bytes.Buffer
			if tc.body != "" {
				buf.WriteString(tc.body)
			}
			req := httptest.NewRequest(tc.method, "/v1/"+tc.path+tc.query, &buf)
			if tc.method == http.MethodPost {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var parsed map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
				t.Fatalf("invalid JSON: %v body=%s", err, rec.Body.String())
			}
			for _, tf := range tc.topFields {
				val, ok := parsed[tf.name]
				if !ok || !checkJSONKind(val, tf.kind) {
					t.Errorf("top-level field %q expected %s, got %#v", tf.name, tf.kind, val)
				}
			}
			if tc.resultKind == "none" {
				return
			}
			resVal, ok := parsed["result"]
			if !ok {
				t.Fatalf("missing top-level result key")
			}
			if !checkJSONKind(resVal, tc.resultKind) {
				t.Fatalf("result expected %s, got %T (%#v)", tc.resultKind, resVal, resVal)
			}
			if tc.resultKind == "obj" && len(tc.resultFields) > 0 {
				resObj := resVal.(map[string]any)
				for _, rf := range tc.resultFields {
					val, exists := resObj[rf.name]
					if !exists {
						t.Errorf("missing result.%s (expected %s)", rf.name, rf.kind)
					} else if !checkJSONKind(val, rf.kind) {
						t.Errorf("result.%s expected %s, got %T (%#v)", rf.name, rf.kind, val, val)
					}
				}
			}
		})
	}
}

func TestCoreMutationRoundTrips(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Pick two real main characters, two real support characters, two real equipments, and two real amulets from seed
	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	cl := ud["CharacterList"].(map[string]any)
	mains := cl["mainCharacterList"].([]any)
	supps := cl["supportCharacterList"].([]any)
	il := ud["ItemList"].(map[string]any)
	equips := il["EquipmentList"].([]any)
	amulets := il["amulet_list"].([]any)
	if len(mains) < 2 || len(supps) < 2 || len(equips) < 2 || len(amulets) < 2 {
		t.Fatalf("insufficient seed entities: mains=%d supps=%d equips=%d amulets=%d", len(mains), len(supps), len(equips), len(amulets))
	}
	mainA := mains[0].(map[string]any)["master_character_id"].(string)
	mainB := mains[1].(map[string]any)["master_character_id"].(string)
	supp1 := supps[0].(map[string]any)["master_character_id"].(string)
	supp2 := supps[1].(map[string]any)["master_character_id"].(string)
	eq1 := int64(equips[0].(map[string]any)["Id"].(float64))
	eq2 := int64(equips[1].(map[string]any)["Id"].(float64))
	am1 := int64(amulets[0].(map[string]any)["id"].(float64))
	am2 := int64(amulets[1].(map[string]any)["id"].(float64))

	// 1. character/link: initial link -> replace support -> steal support -> unlink
	r1 := doJSONReq(t, h, "POST", "/v1/character/link", map[string]any{
		"mainCharacterMasterId":    mainA,
		"supportCharacterMasterId": supp1,
	})["result"].(map[string]any)
	if r1["linkedMainCharacter"].(map[string]any)["master_character_id"] != mainA {
		t.Fatalf("link step1 wrong linkedMainCharacter: %#v", r1["linkedMainCharacter"])
	}
	if _, hasID := r1["forcedMainCharacter"].(map[string]any)["master_character_id"]; hasID {
		t.Fatalf("unused forcedMainCharacter must omit master_character_id so client skips import")
	}
	// Replace mainA's support supp1 with supp2 -> forcedSupportCharacter must be supp1
	r2 := doJSONReq(t, h, "POST", "/v1/character/link", map[string]any{
		"mainCharacterMasterId":    mainA,
		"supportCharacterMasterId": supp2,
	})["result"].(map[string]any)
	if r2["forcedSupportCharacter"].(map[string]any)["master_character_id"] != supp1 {
		t.Fatalf("link step2 expected forcedSupportCharacter=%s, got %#v", supp1, r2["forcedSupportCharacter"])
	}
	// Steal supp2 onto mainB -> forcedMainCharacter must be mainA and link_change_list has 2 entries
	r3 := doJSONReq(t, h, "POST", "/v1/character/link", map[string]any{
		"mainCharacterMasterId":    mainB,
		"supportCharacterMasterId": supp2,
	})["result"].(map[string]any)
	if r3["forcedMainCharacter"].(map[string]any)["master_character_id"] != mainA {
		t.Fatalf("link step3 expected forcedMainCharacter=%s, got %#v", mainA, r3["forcedMainCharacter"])
	}
	if lc := r3["link_change_list"].([]any); len(lc) != 2 {
		t.Fatalf("link step3 expected 2 link_change_list entries (clear old main + link new main), got %#v", lc)
	}
	// Unlink supp2 (mainCharacterMasterId = null)
	r4 := doJSONReq(t, h, "POST", "/v1/character/link", map[string]any{
		"mainCharacterMasterId":    nil,
		"supportCharacterMasterId": supp2,
	})["result"].(map[string]any)
	if r4["linkedSupportCharacter"].(map[string]any)["LinkedCharacterId"] != "" {
		t.Fatalf("unlink failed to clear LinkedCharacterId: %#v", r4["linkedSupportCharacter"])
	}
	// Re-link mainA <-> supp1 so we verify persistence after restart
	doJSONReq(t, h, "POST", "/v1/character/link", map[string]any{
		"mainCharacterMasterId":    mainA,
		"supportCharacterMasterId": supp1,
	})

	// 2. character/equip: attach -> steal -> detach
	eqR1 := doJSONReq(t, h, "POST", "/v1/character/equip", map[string]any{
		"characterId":              mainA,
		"attachingEquipmentIdList": []int64{eq1, eq2},
		"detachingEquipmentIdList": []int64{},
	})["result"].(map[string]any)
	chg1 := eqR1["change_equipment_data_list"].([]any)
	if len(chg1) == 0 || chg1[0].(map[string]any)["main_character_id"] != mainA {
		t.Fatalf("equip step1 invalid change_equipment_data_list: %#v", chg1)
	}
	// Steal eq1 onto mainB -> both mainB and mainA must appear in change_equipment_data_list
	eqR2 := doJSONReq(t, h, "POST", "/v1/character/equip", map[string]any{
		"characterId":              mainB,
		"attachingEquipmentIdList": []int64{eq1},
		"detachingEquipmentIdList": []int64{},
	})["result"].(map[string]any)
	if chg2 := eqR2["change_equipment_data_list"].([]any); len(chg2) != 2 {
		t.Fatalf("equip steal expected 2 TemporaryEquipChangeData entries, got %#v", chg2)
	}
	// Detach eq2 from mainA
	eqR3 := doJSONReq(t, h, "POST", "/v1/character/equip", map[string]any{
		"characterId":              mainA,
		"attachingEquipmentIdList": []int64{},
		"detachingEquipmentIdList": []int64{eq2},
	})["result"].(map[string]any)
	if det := eqR3["detachingEquipmentList"].([]any); len(det) != 1 || det[0].(map[string]any)["OwnerCharacterId"] != nil {
		t.Fatalf("equip detach invalid detachingEquipmentList: %#v", det)
	}

	// 3. character/equip_amulet: attach -> detach MUST preserve PRE-DETACH owner_character_id in detaching_amulet_list
	doJSONReq(t, h, "POST", "/v1/character/equip_amulet", map[string]any{
		"character_id":             supp1,
		"attaching_amulet_id_list": []int64{am1},
		"detaching_amulet_id_list": []int64{},
	})
	amDet := doJSONReq(t, h, "POST", "/v1/character/equip_amulet", map[string]any{
		"character_id":             supp1,
		"attaching_amulet_id_list": []int64{am2},
		"detaching_amulet_id_list": []int64{am1},
	})["result"].(map[string]any)
	detAms := amDet["detaching_amulet_list"].([]any)
	if len(detAms) != 1 {
		t.Fatalf("expected 1 detached amulet, got %#v", detAms)
	}
	if detAms[0].(map[string]any)["owner_character_id"] != supp1 {
		t.Fatalf("CRITICAL: detaching_amulet_list[0].owner_character_id must remain %q for client index removal, got %#v", supp1, detAms[0].(map[string]any)["owner_character_id"])
	}
	// Verify persisted am1 actually cleared owner_character_id to nil in save!
	gs.mu.RLock()
	am1Obj, _ := gs.findAmuletLocked(am1)
	if am1Obj["owner_character_id"] != nil {
		gs.mu.RUnlock()
		t.Fatalf("saved am1 owner_character_id should be nil after detach, got %#v", am1Obj["owner_character_id"])
	}
	gs.mu.RUnlock()

	// 4. character/favorite: top-level result must be string[] and persist cleanly
	favResp := doJSONReq(t, h, "POST", "/v1/character/favorite", map[string]any{
		"favoriteCharacterIds": []string{mainA, mainB},
	})
	favArr, ok := favResp["result"].([]any)
	if !ok || len(favArr) != 2 {
		t.Fatalf("character/favorite top-level result must be []string of len 2, got %#v", favResp)
	}

	// 5. class_up/level_down -> class_up/level_up
	downR := doJSONReq(t, h, "POST", "/v1/class_up/level_down", map[string]any{"master_character_id": mainA})["result"].(map[string]any)
	if toInt(downR["main_character"].(map[string]any)["class_level"], -1) != 3 {
		t.Fatalf("class_up/level_down expected class_level=3, got %#v", downR["main_character"].(map[string]any)["class_level"])
	}
	upR := doJSONReq(t, h, "POST", "/v1/class_up/level_up", map[string]any{"master_character_id": mainA})["result"].(map[string]any)
	if toInt(upR["main_character"].(map[string]any)["class_level"], -1) != 4 {
		t.Fatalf("class_up/level_up expected class_level=4, got %#v", upR["main_character"].(map[string]any)["class_level"])
	}

	// 6. Baggage lock toggle + SubQuestSkipFilter persistence + User profile edit + Chat + Guild setting/disband
	lockR := doJSONReq(t, h, "POST", "/v1/baggage/lock", map[string]any{"equipmentIdList": []int64{eq1}, "amulet_id_list": []int64{am2}})["result"].(map[string]any)
	if len(lockR["equipmentList"].([]any)) != 1 || len(lockR["amulet_list"].([]any)) != 1 {
		t.Fatalf("baggage/lock returned wrong counts: %#v", lockR)
	}
	sqfR := doJSONReq(t, h, "POST", "/v1/quest/sub_quest_skip_filter", map[string]any{
		"chapter_selections":           []int{1, 3},
		"item_tool_stamina_enabled_r":  false,
		"item_tool_stamina_enabled_sr": true,
		"normal_skip_count":            2,
	})["result"].(map[string]any)["SubQuestSkipFilter"].(map[string]any)
	if sqfR["item_tool_stamina_enabled_r"] != false || sqfR["item_tool_stamina_enabled_sr"] != true {
		t.Fatalf("SubQuestSkipFilter bools mismatch: %#v", sqfR)
	}
	nmR := doJSONReq(t, h, "POST", "/v1/user/change_player_name", map[string]any{"alterName": "測試隊長"})["result"].(map[string]any)
	if nmR["alterName"] != "測試隊長" {
		t.Fatalf("change_player_name failed: %#v", nmR)
	}
	msgR := doJSONReq(t, h, "POST", "/v1/user/change_player_message", map[string]any{"player_message": "Offline Ready"})["result"].(map[string]any)
	if msgR["player_message"] != "Offline Ready" {
		t.Fatalf("change_player_message failed: %#v", msgR)
	}
	doJSONReq(t, h, "POST", "/v1/chat/message", map[string]any{"roomId": 3, "type": 1, "body": "Hi from real route"})
	fetched := doJSONReq(t, h, "POST", "/v1/chat/fetch_messages", map[string]any{"roomId": 3})["result"].(map[string]any)["messages"].([]any)
	if len(fetched) != 1 {
		t.Fatalf("chat/message did not persist: %#v", fetched)
	}

	// 6b. preset/restore -> preset/update_formation (real official 'formations' key) -> preset/get_or_new round-trip
	presetID := "EventScoreAttack_Eve_Story_115"
	doJSONReq(t, h, "POST", "/v1/preset/restore", map[string]any{
		"preset_master_id": presetID,
		"parameters": []map[string]any{
			{
				"master_main_character_id":    mainA,
				"master_support_character_id": supp1,
				"slot_num":                    1,
				"skills":                      []string{"Skill_Test_1"},
				"equipments":                  []int64{eq1, 0, 0, 0},
				"amulets":                     []int64{am2, 0, 0, 0},
			},
		},
	})
	updF := doJSONReq(t, h, "POST", "/v1/preset/update_formation", map[string]any{
		"preset_master_id": presetID,
		"formations": []map[string]any{
			{
				"character_id": mainB,
				"slot_num":     1,
				"formation_id": "Formation_03",
			},
		},
	})["result"].(map[string]any)["preset"].([]any)
	if len(updF) != 1 {
		t.Fatalf("preset/update_formation expected 1 slot, got %#v", updF)
	}
	uSlot := updF[0].(map[string]any)
	if uSlot["master_main_character_id"] != mainB || uSlot["formation_id"] != "Formation_03" {
		t.Fatalf("preset/update_formation did not apply formations payload: %#v", uSlot)
	}
	if uSlot["master_support_character_id"] != supp1 || len(uSlot["skill_ids"].([]any)) != 1 {
		t.Fatalf("preset/update_formation wiped existing slot support/skills: %#v", uSlot)
	}
	if eqs := uSlot["equipment_ids"].([]any); len(eqs) == 0 || int64(eqs[0].(float64)) != eq1 {
		t.Fatalf("preset/update_formation wiped existing equipment_ids: %#v", uSlot)
	}
	if ams := uSlot["amulet_ids"].([]any); len(ams) == 0 || int64(ams[0].(float64)) != am2 {
		t.Fatalf("preset/update_formation wiped existing amulet_ids: %#v", uSlot)
	}

	// 7. Reload a brand-new GameState from the same saveDir and confirm persistence!
	gs2 := newTestGameState(t, saveDir)
	h2 := gs2.NewHandler()
	presetReloaded := doJSONReq(t, h2, "POST", "/v1/preset/get_or_new", map[string]any{
		"preset_master_id": presetID,
		"create_empty":     0,
	})["result"].(map[string]any)["preset"].([]any)
	if len(presetReloaded) != 1 || presetReloaded[0].(map[string]any)["formation_id"] != "Formation_03" ||
		presetReloaded[0].(map[string]any)["master_main_character_id"] != mainB ||
		presetReloaded[0].(map[string]any)["master_support_character_id"] != supp1 {
		t.Fatalf("reloaded preset formation lost: %#v", presetReloaded)
	}
	ud2 := doJSONReq(t, h2, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if ud2["UserData"].(map[string]any)["name"] != "測試隊長" {
		t.Fatalf("reloaded player name lost: %#v", ud2["UserData"].(map[string]any)["name"])
	}
	if fav2 := ud2["FavoriteUserCharacter"].([]any); len(fav2) != 2 {
		t.Fatalf("reloaded FavoriteUserCharacter lost: %#v", fav2)
	}
	// Verify LegendMastery Group 3 Node 40 placeholder is absent
	if lm, ok := ud2["legend_mastery_list"].(map[string]any); ok {
		for _, it := range lm["legend_enhance_info_list"].([]any) {
			if em, ok := it.(map[string]any); ok && toInt(em["legend_mastery_group_id"], 0) == 3 && toInt(em["legend_mastery_node_id"], 0) == 40 {
				t.Fatalf("LegendMastery Group 3 Node 40 placeholder must NOT exist in load_user_data")
			}
		}
	}
}

func TestLegacySaveMigrationAutoRepair(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	legacy := map[string]any{
		"result": map[string]any{
			"FavoriteUserCharacter": map[string]any{"master_character_id": "Ch000100101", "favorite_type": 1},
			"MonthlyPurchased":      []any{},
			"UserAssetBoxGachaGroupList": nil,
			"SubQuestSkipFilter": map[string]any{
				"chapter_selections":           []any{1, 2},
				"item_tool_stamina_r_enabled":  1,
				"item_tool_stamina_sr_enabled": 0,
			},
			"legend_mastery_list": map[string]any{
				"legend_enhance_info_list": []any{
					map[string]any{"legend_mastery_group_id": 3, "legend_mastery_node_id": 39, "legend_mastery_node_level": 5},
					map[string]any{"legend_mastery_group_id": 3, "legend_mastery_node_id": 40, "legend_mastery_node_level": 1},
				},
				"master_enhance_info":      map[string]any{"master_mastery_level": 40},
				"tenmei_enhance_info_list": []any{},
			},
		},
	}
	gs.mu.Lock()
	norm := gs.normalizeImportedSaveLocked(legacy)["result"].(map[string]any)
	gs.mu.Unlock()

	fav, ok := norm["FavoriteUserCharacter"].([]any)
	if !ok || len(fav) != 1 || fav[0] != "Ch000100101" {
		t.Fatalf("corrupted FavoriteUserCharacter not repaired: %#v", norm["FavoriteUserCharacter"])
	}
	if mp, ok := norm["MonthlyPurchased"].(map[string]any); !ok || mp["ageType"] == nil {
		t.Fatalf("legacy MonthlyPurchased [] not migrated to object: %#v", norm["MonthlyPurchased"])
	}
	if _, ok := norm["UserAssetBoxGachaGroupList"].([]any); !ok {
		t.Fatalf("nil UserAssetBoxGachaGroupList not migrated to []: %#v", norm["UserAssetBoxGachaGroupList"])
	}
	sqf := norm["SubQuestSkipFilter"].(map[string]any)
	if sqf["item_tool_stamina_enabled_r"] != true || sqf["item_tool_stamina_enabled_sr"] != false {
		t.Fatalf("legacy SubQuestSkipFilter not migrated: %#v", sqf)
	}
	if _, oldExists := sqf["item_tool_stamina_r_enabled"]; oldExists {
		t.Fatalf("legacy key item_tool_stamina_r_enabled still present")
	}
	lmList := norm["legend_mastery_list"].(map[string]any)["legend_enhance_info_list"].([]any)
	if len(lmList) != 1 || toInt(lmList[0].(map[string]any)["legend_mastery_node_id"], 0) != 39 {
		t.Fatalf("Group 3 Node 40 placeholder not stripped: %#v", lmList)
	}
}

