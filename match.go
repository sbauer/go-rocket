package rocket

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// MatchData contains commonly used replay metadata in typed form.
type MatchData struct {
	ID                 string
	ReplayName         string
	BuildVersion       string
	MatchGUID          string // Populated from MatchGUID or MatchGuid.
	MapName            string
	Date               string
	MatchType          string
	PlayerName         string
	PrimaryPlayerTeam  *int32
	NumFrames          *int32
	RecordFPS          *float32
	TotalSecondsPlayed *float32
	MatchStartEpoch    *uint64
	Forfeit            bool
	TeamSize           int32
	Team0Score         *int32
	Team1Score         *int32
	Team0ScoreDerived  bool // True when inferred from the Goals property or omitted 0 score.
	Team1ScoreDerived  bool // True when inferred from the Goals property or omitted 0 score.
	WinningTeam        *int32
	WinningTeamDerived bool // True when inferred from the normalized team scores.
	Goals              []Goal
	Highlights         []Highlight
	PlayerStats        []PlayerStat
	Teams              []Team
}

// Goal records the scorer, team, and frame for a goal.
type Goal struct {
	Frame      int32
	PlayerName string
	PlayerTeam int32
}

// Highlight identifies the actors involved in a replay highlight.
type Highlight struct {
	Frame         int32
	CarName       string
	BallName      string
	GoalActorName string
}

// PlayerStat contains a player's match results and identity metadata.
type PlayerStat struct {
	Name          string
	Team          *int32
	Score         int32
	Goals         int32
	Assists       int32
	Saves         int32
	Shots         int32
	IsBot         bool
	Platform      string
	PlatformName  string    // Normalized platform name with OnlinePlatform prefixes removed.
	OnlineID      *uint64   // Unsigned QWord ID for platforms that use one.
	EpicAccountID *string   // Nested non-empty Epic ID, when present in PlayerID.
	PlayerID      *PlayerID // Nested PlayerID struct fields, when present.
}

// PlayerID contains the nested identity fields from a PlayerStats PlayerID struct.
type PlayerID struct {
	Platform      string
	PlatformName  string
	UID           *uint64
	EpicAccountID *string // Nil when absent or empty.
	SplitscreenID *uint8
	NpID          *PlayStationNpID
}

// PlayStationNpID contains the nested PlayStation NpId fields from PlayerID.
type PlayStationNpID struct {
	// Handle is the PlayStation online handle decoded from HandleData's
	// little-endian bytes up to the first NUL byte.
	Handle string
	// HandleData contains all Handle.Data QWord entries in replay order.
	HandleData []uint64
	HandleTerm *uint8
	// HandleDummy contains all Handle.Dummy byte entries in replay order.
	HandleDummy []uint8
	Opt         *uint64
	Reserved    *uint64
}

// NormalizePlatform strips Rocket League's OnlinePlatform enum prefixes
// (such as "OnlinePlatform|OnlinePlatform_Steam" or "OnlinePlatform_PS4")
// to return a concise platform name (such as "Steam" or "PS4").
func NormalizePlatform(platform string) string {
	platform = strings.TrimPrefix(platform, "OnlinePlatform|")
	platform = strings.TrimPrefix(platform, "OnlinePlatform_")
	return platform
}

// MatchData reads the common typed match metadata from the replay properties.
// The property maps remain available for fields not represented by MatchData.
func (replay *Replay) MatchData() (MatchData, error) {
	if replay == nil {
		return MatchData{}, fmt.Errorf("replay is nil")
	}

	properties := replay.Properties
	result := MatchData{}
	var err error
	if result.ID, _, err = matchString(properties, "Id"); err != nil {
		return MatchData{}, err
	}
	if result.ReplayName, _, err = matchString(properties, "ReplayName"); err != nil {
		return MatchData{}, err
	}
	if result.BuildVersion, _, err = matchString(properties, "BuildVersion"); err != nil {
		return MatchData{}, err
	}
	matchGUIDUpper, hasUpperGUID, err := matchString(properties, "MatchGUID")
	if err != nil {
		return MatchData{}, err
	}
	matchGUIDMixed, hasMixedGUID, err := matchString(properties, "MatchGuid")
	if err != nil {
		return MatchData{}, err
	}
	if hasUpperGUID && matchGUIDUpper != "" {
		result.MatchGUID = matchGUIDUpper
	} else if hasMixedGUID {
		result.MatchGUID = matchGUIDMixed
	}
	if result.MapName, _, err = matchString(properties, "MapName"); err != nil {
		return MatchData{}, err
	}
	if result.Date, _, err = matchString(properties, "Date"); err != nil {
		return MatchData{}, err
	}
	if result.MatchType, _, err = matchString(properties, "MatchType"); err != nil {
		return MatchData{}, err
	}
	if result.PlayerName, _, err = matchString(properties, "PlayerName"); err != nil {
		return MatchData{}, err
	}
	if value, ok, err := matchInt32(properties, "PrimaryPlayerTeam"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.PrimaryPlayerTeam = &value
	}
	if value, ok, err := matchInt32(properties, "NumFrames"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.NumFrames = &value
	}
	if value, ok, err := matchFloat32(properties, "RecordFPS"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.RecordFPS = &value
	}
	if value, ok, err := matchFloat32(properties, "TotalSecondsPlayed"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.TotalSecondsPlayed = &value
	}
	if value, ok, err := matchUint64(properties, "MatchStartEpoch"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.MatchStartEpoch = &value
	}
	if result.Forfeit, _, err = matchBool(properties, "bForfeit"); err != nil {
		return MatchData{}, err
	}
	if result.TeamSize, _, err = matchInt32(properties, "TeamSize"); err != nil {
		return MatchData{}, err
	}
	if value, ok, err := matchInt32(properties, "Team0Score"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.Team0Score = &value
	}
	if value, ok, err := matchInt32(properties, "Team1Score"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.Team1Score = &value
	}
	if value, ok, err := matchInt32(properties, "WinningTeam"); err != nil {
		return MatchData{}, err
	} else if ok {
		result.WinningTeam = &value
	}

	if result.Goals, err = matchGoals(properties); err != nil {
		return MatchData{}, err
	}
	if _, hasGoals := properties["Goals"]; hasGoals {
		if team0Goals, team1Goals, complete := countGoalsByTeam(result.Goals); complete {
			if result.Team0Score == nil {
				result.Team0Score = &team0Goals
				result.Team0ScoreDerived = true
			}
			if result.Team1Score == nil {
				result.Team1Score = &team1Goals
				result.Team1ScoreDerived = true
			}
		}
	} else {
		// Rocket League omits a team's score property when it is 0. When Goals
		// is also absent, an explicit non-zero score on one team implies 0 on
		// the other.
		if result.Team0Score != nil && *result.Team0Score > 0 && result.Team1Score == nil {
			zero := int32(0)
			result.Team1Score = &zero
			result.Team1ScoreDerived = true
		} else if result.Team1Score != nil && *result.Team1Score > 0 && result.Team0Score == nil {
			zero := int32(0)
			result.Team0Score = &zero
			result.Team0ScoreDerived = true
		}
	}
	if result.WinningTeam == nil && result.Team0Score != nil && result.Team1Score != nil {
		if *result.Team0Score > *result.Team1Score {
			value := int32(0)
			result.WinningTeam = &value
			result.WinningTeamDerived = true
		} else if *result.Team1Score > *result.Team0Score {
			value := int32(1)
			result.WinningTeam = &value
			result.WinningTeamDerived = true
		}
	}
	if result.Highlights, err = matchHighlights(properties); err != nil {
		return MatchData{}, err
	}
	if result.PlayerStats, err = matchPlayerStats(properties); err != nil {
		return MatchData{}, err
	}
	result.Teams = matchTeams(result)
	return result, nil
}

func countGoalsByTeam(goals []Goal) (int32, int32, bool) {
	var scores [2]int32
	for _, goal := range goals {
		if goal.PlayerTeam < 0 || goal.PlayerTeam > 1 {
			return 0, 0, false
		}
		scores[goal.PlayerTeam]++
	}
	return scores[0], scores[1], true
}

func matchString(properties map[string]*Property, name string) (string, bool, error) {
	property, ok := properties[name]
	if !ok {
		return "", false, nil
	}
	if property == nil {
		return "", true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(string)
	if !ok {
		return "", true, fmt.Errorf("property %q has type %T, want string", name, property.Value)
	}
	return value, true, nil
}

func matchInt32(properties map[string]*Property, name string) (int32, bool, error) {
	property, ok := properties[name]
	if !ok {
		return 0, false, nil
	}
	if property == nil {
		return 0, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(int32)
	if !ok {
		return 0, true, fmt.Errorf("property %q has type %T, want int32", name, property.Value)
	}
	return value, true, nil
}

func matchBool(properties map[string]*Property, name string) (bool, bool, error) {
	property, ok := properties[name]
	if !ok {
		return false, false, nil
	}
	if property == nil {
		return false, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(bool)
	if !ok {
		return false, true, fmt.Errorf("property %q has type %T, want bool", name, property.Value)
	}
	return value, true, nil
}

func matchFloat32(properties map[string]*Property, name string) (float32, bool, error) {
	property, ok := properties[name]
	if !ok {
		return 0, false, nil
	}
	if property == nil {
		return 0, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(float32)
	if !ok {
		return 0, true, fmt.Errorf("property %q has type %T, want float32", name, property.Value)
	}
	return value, true, nil
}

func matchUint64(properties map[string]*Property, name string) (uint64, bool, error) {
	property, ok := properties[name]
	if !ok {
		return 0, false, nil
	}
	if property == nil {
		return 0, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(uint64)
	if !ok {
		return 0, true, fmt.Errorf("property %q has type %T, want uint64", name, property.Value)
	}
	return value, true, nil
}

func matchUint8(properties map[string]*Property, name string) (uint8, bool, error) {
	property, ok := properties[name]
	if !ok {
		return 0, false, nil
	}
	if property == nil {
		return 0, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(uint8)
	if !ok {
		return 0, true, fmt.Errorf("property %q has type %T, want uint8", name, property.Value)
	}
	return value, true, nil
}

func matchStruct(properties map[string]*Property, name string) (StructProperty, bool, error) {
	property, ok := properties[name]
	if !ok {
		return StructProperty{}, false, nil
	}
	if property == nil {
		return StructProperty{}, true, fmt.Errorf("property %q is nil", name)
	}
	value, ok := property.Value.(StructProperty)
	if !ok {
		return StructProperty{}, true, fmt.Errorf("property %q has type %T, want StructProperty", name, property.Value)
	}
	return value, true, nil
}

func matchArray(properties map[string]*Property, name string) ([]*PropertyGroup, error) {
	property, ok := properties[name]
	if !ok {
		return nil, nil
	}
	if property == nil {
		return nil, fmt.Errorf("property %q is nil", name)
	}
	if property.Type != "ArrayProperty" {
		return nil, fmt.Errorf("property %q has type %q, want ArrayProperty", name, property.Type)
	}
	return property.Groups, nil
}

func requiredMatchString(properties map[string]*Property, name string) (string, error) {
	value, ok, err := matchString(properties, name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("required property %q is missing", name)
	}
	return value, nil
}

func requiredMatchInt32(properties map[string]*Property, name string) (int32, error) {
	value, ok, err := matchInt32(properties, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("required property %q is missing", name)
	}
	return value, nil
}

func matchGoals(properties map[string]*Property) ([]Goal, error) {
	groups, err := matchArray(properties, "Goals")
	if err != nil {
		return nil, err
	}
	result := make([]Goal, 0, len(groups))
	for i, group := range groups {
		if group == nil {
			return nil, fmt.Errorf("Goals group %d is nil", i)
		}
		frame, err := requiredMatchInt32(group.Properties, "frame")
		if err != nil {
			return nil, fmt.Errorf("Goals group %d: %w", i, err)
		}
		playerName, err := requiredMatchString(group.Properties, "PlayerName")
		if err != nil {
			return nil, fmt.Errorf("Goals group %d: %w", i, err)
		}
		playerTeam, err := requiredMatchInt32(group.Properties, "PlayerTeam")
		if err != nil {
			return nil, fmt.Errorf("Goals group %d: %w", i, err)
		}
		result = append(result, Goal{Frame: frame, PlayerName: playerName, PlayerTeam: playerTeam})
	}
	return result, nil
}

func matchHighlights(properties map[string]*Property) ([]Highlight, error) {
	propName := "HighLights"
	groups, err := matchArray(properties, "HighLights")
	if err != nil {
		return nil, err
	}
	if _, hasPrimary := properties["HighLights"]; !hasPrimary {
		if _, hasAlt := properties["Highlights"]; hasAlt {
			propName = "Highlights"
			groups, err = matchArray(properties, "Highlights")
			if err != nil {
				return nil, err
			}
		}
	}
	result := make([]Highlight, 0, len(groups))
	for i, group := range groups {
		if group == nil {
			return nil, fmt.Errorf("%s group %d is nil", propName, i)
		}
		frame, err := requiredMatchInt32(group.Properties, "frame")
		if err != nil {
			return nil, fmt.Errorf("%s group %d: %w", propName, i, err)
		}
		carName, err := requiredMatchString(group.Properties, "CarName")
		if err != nil {
			return nil, fmt.Errorf("%s group %d: %w", propName, i, err)
		}
		ballName, err := requiredMatchString(group.Properties, "BallName")
		if err != nil {
			return nil, fmt.Errorf("%s group %d: %w", propName, i, err)
		}
		goalName, _, err := matchString(group.Properties, "GoalActorName")
		if err != nil {
			return nil, fmt.Errorf("%s group %d: %w", propName, i, err)
		}
		result = append(result, Highlight{
			Frame: frame, CarName: carName, BallName: ballName, GoalActorName: goalName,
		})
	}
	return result, nil
}

func matchPlayerStats(properties map[string]*Property) ([]PlayerStat, error) {
	groups, err := matchArray(properties, "PlayerStats")
	if err != nil {
		return nil, err
	}
	result := make([]PlayerStat, 0, len(groups))
	for i, group := range groups {
		if group == nil {
			return nil, fmt.Errorf("PlayerStats group %d is nil", i)
		}
		fields := group.Properties
		stat := PlayerStat{}
		if stat.Name, _, err = matchString(fields, "Name"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.Platform, _, err = matchString(fields, "Platform"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		stat.PlatformName = NormalizePlatform(stat.Platform)
		if value, ok, err := matchInt32(fields, "Team"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		} else if ok {
			stat.Team = &value
		}
		if value, _, err := matchInt32(fields, "Score"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		} else {
			stat.Score = value
		}
		if stat.Goals, _, err = matchInt32(fields, "Goals"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.Assists, _, err = matchInt32(fields, "Assists"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.Saves, _, err = matchInt32(fields, "Saves"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.Shots, _, err = matchInt32(fields, "Shots"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.IsBot, _, err = matchBool(fields, "bBot"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if value, ok, err := matchUint64(fields, "OnlineID"); err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		} else if ok {
			stat.OnlineID = &value
		}
		stat.PlayerID, err = playerIdentity(fields)
		if err != nil {
			return nil, fmt.Errorf("PlayerStats group %d: %w", i, err)
		}
		if stat.PlayerID != nil {
			stat.EpicAccountID = stat.PlayerID.EpicAccountID
		}
		result = append(result, stat)
	}
	return result, nil
}

func playerIdentity(fields map[string]*Property) (*PlayerID, error) {
	idStruct, ok, err := matchStruct(fields, "PlayerID")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}

	id := &PlayerID{}
	if id.Platform, _, err = matchString(idStruct.Fields, "Platform"); err != nil {
		return nil, fmt.Errorf("PlayerID: %w", err)
	}
	id.PlatformName = NormalizePlatform(id.Platform)
	if value, ok, err := matchUint64(idStruct.Fields, "Uid"); err != nil {
		return nil, fmt.Errorf("PlayerID: %w", err)
	} else if ok {
		id.UID = &value
	}
	if value, ok, err := matchString(idStruct.Fields, "EpicAccountId"); err != nil {
		return nil, fmt.Errorf("PlayerID: %w", err)
	} else if ok && value != "" {
		id.EpicAccountID = &value
	}
	if value, ok, err := matchUint8(idStruct.Fields, "SplitscreenID"); err != nil {
		return nil, fmt.Errorf("PlayerID: %w", err)
	} else if ok {
		id.SplitscreenID = &value
	}
	if npStruct, ok, err := matchStruct(idStruct.Fields, "NpId"); err != nil {
		return nil, fmt.Errorf("PlayerID: %w", err)
	} else if ok {
		npID, err := parsePlayStationNpID(npStruct.Fields)
		if err != nil {
			return nil, fmt.Errorf("PlayerID: NpId: %w", err)
		}
		id.NpID = npID
	}
	return id, nil
}

func parsePlayStationNpID(fields map[string]*Property) (*PlayStationNpID, error) {
	npID := &PlayStationNpID{}
	if handleStruct, ok, err := matchStruct(fields, "Handle"); err != nil {
		return nil, err
	} else if ok {
		if err := parsePlayStationHandle(handleStruct, npID); err != nil {
			return nil, fmt.Errorf("Handle: %w", err)
		}
	}
	if value, ok, err := matchUint64(fields, "Opt"); err != nil {
		return nil, err
	} else if ok {
		npID.Opt = &value
	}
	if value, ok, err := matchUint64(fields, "Reserved"); err != nil {
		return nil, err
	} else if ok {
		npID.Reserved = &value
	}
	return npID, nil
}

func parsePlayStationHandle(handleStruct StructProperty, npID *PlayStationNpID) error {
	if len(handleStruct.OrderedFields) > 0 {
		for _, prop := range handleStruct.OrderedFields {
			if prop == nil {
				continue
			}
			switch prop.Name {
			case "Data":
				value, ok := prop.Value.(uint64)
				if !ok {
					return fmt.Errorf("property %q has type %T, want uint64", "Data", prop.Value)
				}
				npID.HandleData = append(npID.HandleData, value)
			case "Term":
				value, ok := prop.Value.(uint8)
				if !ok {
					return fmt.Errorf("property %q has type %T, want uint8", "Term", prop.Value)
				}
				npID.HandleTerm = &value
			case "Dummy":
				value, ok := prop.Value.(uint8)
				if !ok {
					return fmt.Errorf("property %q has type %T, want uint8", "Dummy", prop.Value)
				}
				npID.HandleDummy = append(npID.HandleDummy, value)
			}
		}
	} else {
		if value, ok, err := matchUint64(handleStruct.Fields, "Data"); err != nil {
			return err
		} else if ok {
			npID.HandleData = []uint64{value}
		}
		if value, ok, err := matchUint8(handleStruct.Fields, "Term"); err != nil {
			return err
		} else if ok {
			npID.HandleTerm = &value
		}
		if value, ok, err := matchUint8(handleStruct.Fields, "Dummy"); err != nil {
			return err
		} else if ok {
			npID.HandleDummy = []uint8{value}
		}
	}

	if len(npID.HandleData) > 0 {
		raw := make([]byte, len(npID.HandleData)*8)
		for i, word := range npID.HandleData {
			binary.LittleEndian.PutUint64(raw[i*8:], word)
		}
		end := len(raw)
		for i, b := range raw {
			if b == 0 {
				end = i
				break
			}
		}
		npID.Handle = string(raw[:end])
	}
	return nil
}

func matchTeams(data MatchData) []Team {
	teams := []Team{
		{Name: "Blue", Index: 0},
		{Name: "Orange", Index: 1},
	}
	if data.Team0Score != nil {
		teams[0].Score = int(*data.Team0Score)
		teams[0].HasScore = true
	}
	if data.Team1Score != nil {
		teams[1].Score = int(*data.Team1Score)
		teams[1].HasScore = true
	}
	for _, player := range data.PlayerStats {
		if player.Team == nil || *player.Team < 0 || *player.Team > 1 {
			continue
		}
		team := &teams[*player.Team]
		team.Players = append(team.Players, player.Name)
		team.PlayerStats = append(team.PlayerStats, player)
	}
	teams[0].ScoreDerived = data.Team0ScoreDerived
	teams[1].ScoreDerived = data.Team1ScoreDerived
	if data.WinningTeam != nil {
		if *data.WinningTeam == 0 || *data.WinningTeam == 1 {
			teams[*data.WinningTeam].IsWinner = true
			teams[*data.WinningTeam].WinnerDerived = data.WinningTeamDerived
		}
	}
	return teams
}
