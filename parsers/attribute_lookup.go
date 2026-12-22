package parsers

import (
	"fmt"
	"strings"

	"github.com/sbauer/go-rocket"
)

type classAttributes struct {
	classObjectIndex int32
	className        string
	parent           *classAttributes
	streams          map[int32]int32
	maxStreamID      int32 // -1 when the class has no attributes.
}

type attributeLookup struct {
	objects       []string
	classIndices  map[string]int32
	classes       map[int32]*classAttributes
	classesByLeaf map[string][]string
}

// Cache IDs are not unique in replay files, so known class relationships take
// precedence over the serialized parent IDs.
var knownClassParents = map[string]string{
	"Core.Object":                               "",
	"Engine.Actor":                              "Core.Object",
	"Engine.GameReplicationInfo":                "Engine.ReplicationInfo",
	"Engine.Info":                               "Engine.Actor",
	"Engine.NavigationPoint":                    "Engine.Actor",
	"Engine.Pawn":                               "Engine.Actor",
	"Engine.PlayerReplicationInfo":              "Engine.ReplicationInfo",
	"Engine.PlayerStart":                        "Engine.NavigationPoint",
	"Engine.ReplicatedActor_ORS":                "Engine.Actor",
	"Engine.ReplicationInfo":                    "Engine.Info",
	"Engine.TeamInfo":                           "Engine.Info",
	"Engine.WorldInfo":                          "Engine.ZoneInfo",
	"Engine.ZoneInfo":                           "Engine.Info",
	"ProjectX.GRI_X":                            "Engine.GameReplicationInfo",
	"ProjectX.NetModeReplicator_X":              "Engine.ReplicationInfo",
	"ProjectX.Pawn_X":                           "Engine.Pawn",
	"ProjectX.PRI_X":                            "Engine.PlayerReplicationInfo",
	"TAGame.Ball_Blade_TA":                      "TAGame.Ball_Fire_TA",
	"TAGame.Ball_Breakout_TA":                   "TAGame.Ball_TA",
	"TAGame.Ball_Fire_TA":                       "TAGame.Ball_God_TA",
	"TAGame.Ball_God_TA":                        "TAGame.Ball_TA",
	"TAGame.Ball_Haunted_TA":                    "TAGame.Ball_TA",
	"TAGame.Ball_Spawner_TA":                    "Engine.Actor",
	"TAGame.Ball_TA":                            "TAGame.RBActor_TA",
	"TAGame.Ball_Trajectory_TA":                 "TAGame.Ball_TA",
	"TAGame.Ball_Tutorial_TA":                   "TAGame.Ball_TA",
	"TAGame.BallKeepUpComponent_TA":             "Engine.ReplicatedActor_ORS",
	"TAGame.BreakOutActor_Platform_TA":          "Engine.Actor",
	"TAGame.CameraSettingsActor_TA":             "Engine.ReplicationInfo",
	"TAGame.Cannon_TA":                          "Engine.Actor",
	"TAGame.Car_Freeplay_TA":                    "TAGame.Car_TA",
	"TAGame.Car_KnockOut_TA":                    "TAGame.Car_TA",
	"TAGame.Car_Season_TA":                      "TAGame.Car_TA",
	"TAGame.Car_TA":                             "TAGame.Vehicle_TA",
	"TAGame.CarComponent_AirActivate_TA":        "TAGame.CarComponent_TA",
	"TAGame.CarComponent_Boost_KO_TA":           "TAGame.CarComponent_Boost_TA",
	"TAGame.CarComponent_Boost_TA":              "TAGame.CarComponent_AirActivate_TA",
	"TAGame.CarComponent_Dodge_KO_TA":           "TAGame.CarComponent_Dodge_TA",
	"TAGame.CarComponent_Dodge_TA":              "TAGame.CarComponent_AirActivate_TA",
	"TAGame.CarComponent_DoubleJump_KO_TA":      "TAGame.CarComponent_DoubleJump_TA",
	"TAGame.CarComponent_DoubleJump_Robin_TA":   "TAGame.CarComponent_DoubleJump_TA",
	"TAGame.CarComponent_DoubleJump_TA":         "TAGame.CarComponent_AirActivate_TA",
	"TAGame.CarComponent_FlipCar_TA":            "TAGame.CarComponent_TA",
	"TAGame.CarComponent_Jump_Robin_TA":         "TAGame.CarComponent_Jump_TA",
	"TAGame.CarComponent_Jump_TA":               "TAGame.CarComponent_TA",
	"TAGame.CarComponent_TA":                    "Engine.ReplicationInfo",
	"TAGame.CarComponent_TerritoryDemolish_TA":  "TAGame.CarComponent_TA",
	"TAGame.CarComponent_Torque_TA":             "TAGame.CarComponent_TA",
	"TAGame.CrowdActor_TA":                      "Engine.ReplicationInfo",
	"TAGame.CrowdManager_TA":                    "Engine.ReplicationInfo",
	"TAGame.DynamicMeshActor_TA":                "Engine.Actor",
	"TAGame.FreeplayCommands_TA":                "Engine.Actor",
	"TAGame.GameEvent_Breakout_TA":              "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_Football_TA":              "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_FTE_TA":                   "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_GodBall_TA":               "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_KnockOut_TA":              "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_Season_TA":                "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_Soccar_TA":                "TAGame.GameEvent_Team_TA",
	"TAGame.GameEvent_SoccarPrivate_TA":         "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_SoccarSplitscreen_TA":     "TAGame.GameEvent_SoccarPrivate_TA",
	"TAGame.GameEvent_TA":                       "Engine.ReplicationInfo",
	"TAGame.GameEvent_Team_TA":                  "TAGame.GameEvent_TA",
	"TAGame.GameEvent_Territory_TA":             "TAGame.GameEvent_Soccar_TA",
	"TAGame.GameEvent_Training_Aerial_TA":       "TAGame.GameEvent_Training_TA",
	"TAGame.GameEvent_Training_Goalie_TA":       "TAGame.GameEvent_Training_TA",
	"TAGame.GameEvent_Training_Striker_TA":      "TAGame.GameEvent_Training_TA",
	"TAGame.GameEvent_Training_TA":              "TAGame.GameEvent_Tutorial_TA",
	"TAGame.GameEvent_Tutorial_Advanced_TA":     "TAGame.GameEvent_Tutorial_Basic_TA",
	"TAGame.GameEvent_Tutorial_Basic_TA":        "TAGame.GameEvent_Tutorial_TA",
	"TAGame.GameEvent_Tutorial_FreePlay_TA":     "TAGame.GameEvent_Tutorial_TA",
	"TAGame.GameEvent_Tutorial_TA":              "TAGame.GameEvent_Soccar_TA",
	"TAGame.GRI_TA":                             "ProjectX.GRI_X",
	"TAGame.HauntedBallTrapTrigger_TA":          "TAGame.DynamicMeshActor_TA",
	"TAGame.InMapScoreboard_TA":                 "Engine.Actor",
	"TAGame.KeepUpIndicator_TA":                 "Engine.Actor",
	"TAGame.MaxTimeWarningData_TA":              "Engine.ReplicatedActor_ORS",
	"TAGame.PickupTimer_TA":                     "TAGame.CarComponent_TA",
	"TAGame.PlayerStart_Platform_TA":            "Engine.Actor",
	"TAGame.PRI_Breakout_TA":                    "TAGame.PRI_TA",
	"TAGame.PRI_KnockOut_TA":                    "TAGame.PRI_TA",
	"TAGame.PRI_Possession_TA":                  "TAGame.PRI_TA",
	"TAGame.PRI_TA":                             "ProjectX.PRI_X",
	"TAGame.ProductAttribute_Blueprint_TA":      "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_BlueprintCost_TA":  "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_Certified_TA":      "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_NoNotify_TA":       "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_Painted_TA":        "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_Quality_TA":        "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_SpecialEdition_TA": "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_TA":                "Core.Object",
	"TAGame.ProductAttribute_TeamEdition_TA":    "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_TitleID_TA":        "TAGame.ProductAttribute_TA",
	"TAGame.ProductAttribute_UserColor_TA":      "TAGame.ProductAttribute_TA",
	"TAGame.RBActor_TA":                         "ProjectX.Pawn_X",
	"TAGame.Replay_Soccar_TA":                   "TAGame.Replay_TA",
	"TAGame.Replay_TA":                          "Core.Object",
	"TAGame.RumblePickups_TA":                   "Engine.Actor",
	"TAGame.SaveData_GameEditor_Training_TA":    "Core.Object",
	"TAGame.SpecialPickup_BallCarSpring_TA":     "TAGame.SpecialPickup_Spring_TA",
	"TAGame.SpecialPickup_BallFreeze_TA":        "TAGame.SpecialPickup_Targeted_TA",
	"TAGame.SpecialPickup_BallGravity_TA":       "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_BallLasso_TA":         "TAGame.SpecialPickup_Spring_TA",
	"TAGame.SpecialPickup_BallVelcro_TA":        "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_Batarang_TA":          "TAGame.SpecialPickup_BallLasso_TA",
	"TAGame.SpecialPickup_BoostOverride_TA":     "TAGame.SpecialPickup_Targeted_TA",
	"TAGame.SpecialPickup_Football_TA":          "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_GrapplingHook_TA":     "TAGame.SpecialPickup_Targeted_TA",
	"TAGame.SpecialPickup_HauntedBallBeam_TA":   "TAGame.SpecialPickup_BallGravity_TA",
	"TAGame.SpecialPickup_HitForce_TA":          "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_Rugby_TA":             "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_Spring_TA":            "TAGame.SpecialPickup_Targeted_TA",
	"TAGame.SpecialPickup_Swapper_TA":           "TAGame.SpecialPickup_Targeted_TA",
	"TAGame.SpecialPickup_TA":                   "TAGame.CarComponent_TA",
	"TAGame.SpecialPickup_Targeted_TA":          "TAGame.SpecialPickup_TA",
	"TAGame.SpecialPickup_Tornado_TA":           "TAGame.SpecialPickup_TA",
	"TAGame.Stunlock_TA":                        "Engine.Actor",
	"TAGame.Team_Freeplay_TA":                   "TAGame.Team_Soccar_TA",
	"TAGame.Team_Soccar_TA":                     "TAGame.Team_TA",
	"TAGame.Team_TA":                            "Engine.TeamInfo",
	"TAGame.TrackerWallDynamicMeshActor_TA":     "TAGame.DynamicMeshActor_TA",
	"TAGame.TrainingEditorData_TA":              "Core.Object",
	"TAGame.Vehicle_TA":                         "TAGame.RBActor_TA",
	"TAGame.VehiclePickup_Boost_TA":             "TAGame.VehiclePickup_TA",
	"TAGame.VehiclePickup_TA":                   "Engine.ReplicationInfo",
	"TAGame.ViralItemActor_TA":                  "Engine.Actor",
	"TAGame.VoteActor_TA":                       "Engine.Actor",
}

var knownArchetypeClasses = map[string]string{
	"Archetypes.Ball.Ball_Anniversary":                                                                "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_BasketBall_Mutator":                                                         "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Basketball":                                                                 "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_BasketBall":                                                                 "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Beachball":                                                                  "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Blade":                                                                      "TAGame.Ball_Blade_TA",
	"Archetypes.Ball.Ball_Breakout":                                                                   "TAGame.Ball_Breakout_TA",
	"Archetypes.Ball.Ball_Default":                                                                    "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Ekin":                                                                       "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Fire_Obstacle":                                                              "TAGame.Ball_Fire_TA",
	"Archetypes.Ball.Ball_Fire":                                                                       "TAGame.Ball_Fire_TA",
	"Archetypes.Ball.Ball_Football":                                                                   "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_God":                                                                        "TAGame.Ball_God_TA",
	"Archetypes.Ball.Ball_Haunted":                                                                    "TAGame.Ball_Haunted_TA",
	"Archetypes.Ball.ball_luminousairplane":                                                           "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_PizzaPuck":                                                                  "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Puck":                                                                       "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_RingSpawner":                                                                "TAGame.Ball_Spawner_TA",
	"Archetypes.Ball.Ball_Score":                                                                      "TAGame.Ball_Breakout_TA",
	"Archetypes.Ball.Ball_Shoe":                                                                       "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_SpookyBalloon":                                                              "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Strike":                                                                     "TAGame.Ball_TA",
	"Archetypes.Ball.Ball_Training":                                                                   "TAGame.Ball_Tutorial_TA",
	"Archetypes.Ball.Ball_Trajectory":                                                                 "TAGame.Ball_Trajectory_TA",
	"Archetypes.Ball.Ball_Tutorial":                                                                   "TAGame.Ball_Tutorial_TA",
	"Archetypes.Ball.Ball_WorldCup":                                                                   "TAGame.Ball_TA",
	"Archetypes.Ball.BallComponent_KeepUp":                                                            "TAGame.BallKeepUpComponent_TA",
	"Archetypes.Ball.BallSpawner_Blade":                                                               "TAGame.Ball_Spawner_TA",
	"Archetypes.Ball.CubeBall":                                                                        "TAGame.Ball_TA",
	"Archetypes.Car.Car_Default":                                                                      "TAGame.Car_TA",
	"Archetypes.Car.Car_PostGameLobby":                                                                "TAGame.Car_Freeplay_TA",
	"Archetypes.CarComponents.CarComponent_Boost":                                                     "TAGame.CarComponent_Boost_TA",
	"Archetypes.CarComponents.CarComponent_Dodge":                                                     "TAGame.CarComponent_Dodge_TA",
	"Archetypes.CarComponents.CarComponent_DoubleJump":                                                "TAGame.CarComponent_DoubleJump_TA",
	"Archetypes.CarComponents.CarComponent_FlipCar":                                                   "TAGame.CarComponent_FlipCar_TA",
	"Archetypes.CarComponents.CarComponent_Jump":                                                      "TAGame.CarComponent_Jump_TA",
	"Archetypes.CarComponents.CarComponent_TerritoryDemolish":                                         "TAGame.CarComponent_TerritoryDemolish_TA",
	"Archetypes.GameEvent.GameEvent_Basketball":                                                       "TAGame.GameEvent_Soccar_TA",
	"Archetypes.GameEvent.GameEvent_BasketballPrivate":                                                "TAGame.GameEvent_SoccarPrivate_TA",
	"Archetypes.GameEvent.GameEvent_BasketballSplitscreen":                                            "TAGame.GameEvent_SoccarSplitscreen_TA",
	"Archetypes.GameEvent.GameEvent_Breakout":                                                         "TAGame.GameEvent_Breakout_TA",
	"Archetypes.GameEvent.GameEvent_FTE_Part1_Prime":                                                  "TAGame.GameEvent_FTE_TA",
	"Archetypes.GameEvent.GameEvent_Hockey":                                                           "TAGame.GameEvent_Soccar_TA",
	"Archetypes.GameEvent.GameEvent_HockeyPrivate":                                                    "TAGame.GameEvent_SoccarPrivate_TA",
	"Archetypes.GameEvent.GameEvent_HockeySplitscreen":                                                "TAGame.GameEvent_SoccarSplitscreen_TA",
	"Archetypes.GameEvent.GameEvent_Items":                                                            "TAGame.GameEvent_Soccar_TA",
	"Archetypes.GameEvent.GameEvent_Season:CarArchetype":                                              "TAGame.Car_Season_TA",
	"Archetypes.GameEvent.GameEvent_Season":                                                           "TAGame.GameEvent_Season_TA",
	"Archetypes.GameEvent.GameEvent_Soccar":                                                           "TAGame.GameEvent_Soccar_TA",
	"Archetypes.GameEvent.GameEvent_SoccarLan":                                                        "TAGame.GameEvent_Soccar_TA",
	"Archetypes.GameEvent.GameEvent_SoccarPrivate":                                                    "TAGame.GameEvent_SoccarPrivate_TA",
	"Archetypes.GameEvent.GameEvent_SoccarSplitscreen":                                                "TAGame.GameEvent_SoccarSplitscreen_TA",
	"Archetypes.GameEvent.GameEvent_Tutorial_Advanced":                                                "TAGame.GameEvent_Tutorial_Advanced_TA",
	"Archetypes.GameEvent.GameEvent_Tutorial_Basic":                                                   "TAGame.GameEvent_Tutorial_Basic_TA",
	"Archetypes.GameEvent.GameEvent_Tutorial_FreePlay":                                                "TAGame.GameEvent_Tutorial_FreePlay_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.Boost":                                       "TAGame.CarComponent_Boost_KO_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.Dodge":                                       "TAGame.CarComponent_Dodge_KO_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.DoubleJump":                                  "TAGame.CarComponent_DoubleJump_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.Flip":                                        "TAGame.CarComponent_FlipCar_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.Jump":                                        "TAGame.CarComponent_Jump_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.StunlockArchetype":                           "TAGame.Stunlock_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype.Torque":                                      "TAGame.CarComponent_Torque_TA",
	"Archetypes.KnockOut.GameEvent_Knockout:CarArchetype":                                             "TAGame.Car_KnockOut_TA",
	"Archetypes.KnockOut.GameEvent_Knockout":                                                          "TAGame.GameEvent_KnockOut_TA",
	"Archetypes.Misc.KeepUpIndicator":                                                                 "TAGame.KeepUpIndicator_TA",
	"Archetypes.Mutators.Mutator_Robin:AutoFlip":                                                      "TAGame.CarComponent_FlipCar_TA",
	"Archetypes.Mutators.Mutator_Robin:DoubleJump":                                                    "TAGame.CarComponent_DoubleJump_Robin_TA",
	"Archetypes.Mutators.Mutator_Robin:Jump":                                                          "TAGame.CarComponent_Jump_Robin_TA",
	"Archetypes.Mutators.SubRules.ItemsMode_RPS:DispenserArchetype.ItemPool.Obj_1":                    "TAGame.SpecialPickup_BallCarSpring_TA",
	"Archetypes.Mutators.SubRules.ItemsMode_RPS:DispenserArchetype.ItemPool.Obj_2":                    "TAGame.SpecialPickup_BallFreeze_TA",
	"Archetypes.Mutators.SubRules.ItemsMode_RPS:DispenserArchetype.ItemPool.Obj":                      "TAGame.SpecialPickup_BallCarSpring_TA",
	"Archetypes.SpecialPickups.BM.SpecialPickup_BallFreeze_BM":                                        "TAGame.SpecialPickup_BallFreeze_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BallFreeze":                                              "TAGame.SpecialPickup_BallFreeze_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BallGrapplingHook":                                       "TAGame.SpecialPickup_GrapplingHook_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BallLasso":                                               "TAGame.SpecialPickup_BallLasso_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BallSpring":                                              "TAGame.SpecialPickup_BallCarSpring_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BallVelcro":                                              "TAGame.SpecialPickup_BallVelcro_TA",
	"Archetypes.SpecialPickups.SpecialPickup_Batarang":                                                "TAGame.SpecialPickup_Batarang_TA",
	"Archetypes.SpecialPickups.SpecialPickup_BoostOverride":                                           "TAGame.SpecialPickup_BoostOverride_TA",
	"Archetypes.SpecialPickups.SpecialPickup_CarSpring":                                               "TAGame.SpecialPickup_BallCarSpring_TA",
	"Archetypes.SpecialPickups.SpecialPickup_Football":                                                "TAGame.SpecialPickup_Football_TA",
	"Archetypes.SpecialPickups.SpecialPickup_GravityWell":                                             "TAGame.SpecialPickup_BallGravity_TA",
	"Archetypes.SpecialPickups.SpecialPickup_HauntedBallBeam":                                         "TAGame.SpecialPickup_HauntedBallBeam_TA",
	"Archetypes.SpecialPickups.SpecialPickup_Rugby":                                                   "TAGame.SpecialPickup_Rugby_TA",
	"Archetypes.SpecialPickups.SpecialPickup_RugbyLightDark":                                          "TAGame.SpecialPickup_Rugby_TA",
	"Archetypes.SpecialPickups.SpecialPickup_StrongHit":                                               "TAGame.SpecialPickup_HitForce_TA",
	"Archetypes.SpecialPickups.SpecialPickup_Swapper":                                                 "TAGame.SpecialPickup_Swapper_TA",
	"Archetypes.SpecialPickups.SpecialPickup_Tornado":                                                 "TAGame.SpecialPickup_Tornado_TA",
	"Archetypes.Teams.Team0":                                                                          "TAGame.Team_Soccar_TA",
	"Archetypes.Teams.Team1":                                                                          "TAGame.Team_Soccar_TA",
	"Archetypes.Teams.TeamWhite0":                                                                     "TAGame.Team_Freeplay_TA",
	"Archetypes.Teams.TeamWhite1":                                                                     "TAGame.Team_Freeplay_TA",
	"Archetypes.Tutorial.Cannon":                                                                      "TAGame.Cannon_TA",
	"GameInfo_Basketball.GameInfo.GameInfo_Basketball:Archetype":                                      "TAGame.GameEvent_Soccar_TA",
	"GameInfo_Basketball.GameInfo.GameInfo_Basketball:GameReplicationInfoArchetype":                   "TAGame.GRI_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype":                                        "TAGame.GameEvent_KnockOut_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype":                           "TAGame.Car_KnockOut_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.Boost":                     "TAGame.CarComponent_Boost_KO_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.Dodge":                     "TAGame.CarComponent_Dodge_KO_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.DoubleJump":                "TAGame.CarComponent_DoubleJump_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.Flip":                      "TAGame.CarComponent_FlipCar_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.Jump":                      "TAGame.CarComponent_Jump_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.StunlockArchetype":         "TAGame.Stunlock_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:Archetype.CarArchetype.Torque":                    "TAGame.CarComponent_Torque_TA",
	"GameInfo_BladeBall.GameInfo.GameInfo_BladeBall:GameReplicationInfoArchetype":                     "TAGame.GRI_TA",
	"GameInfo_Breakout.GameInfo.GameInfo_Breakout:GameReplicationInfoArchetype":                       "TAGame.GRI_TA",
	"GameInfo_FootBall.GameInfo.GameInfo_FootBall:Archetype":                                          "TAGame.GameEvent_Football_TA",
	"GameInfo_FootBall.GameInfo.GameInfo_FootBall:GameReplicationInfoArchetype":                       "TAGame.GRI_TA",
	"GameInfo_FTE.GameInfo.GameInfo_FTE:GameReplicationInfoArchetype":                                 "TAGame.GRI_TA",
	"gameinfo_godball.GameInfo.gameinfo_godball:Archetype":                                            "TAGame.GameEvent_GodBall_TA",
	"GameInfo_GodBall.GameInfo.GameInfo_GodBall:Archetype":                                            "TAGame.GameEvent_GodBall_TA",
	"gameinfo_godball.GameInfo.gameinfo_godball:GameReplicationInfoArchetype":                         "TAGame.GRI_TA",
	"GameInfo_GodBall.GameInfo.GameInfo_GodBall:GameReplicationInfoArchetype":                         "TAGame.GRI_TA",
	"GameInfo_HeatseekerTerritory.GameInfo.GameInfo_HeatseekerTerritory:Archetype":                    "TAGame.GameEvent_Soccar_TA",
	"GameInfo_HeatseekerTerritory.GameInfo.GameInfo_HeatseekerTerritory:GameReplicationInfoArchetype": "TAGame.GRI_TA",
	"Gameinfo_Hockey.GameInfo.Gameinfo_Hockey:Archetype":                                              "TAGame.GameEvent_Soccar_TA",
	"Gameinfo_Hockey.GameInfo.Gameinfo_Hockey:GameReplicationInfoArchetype":                           "TAGame.GRI_TA",
	"GameInfo_Hops.GameInfo.GameInfo_Hops:Archetype":                                                  "TAGame.GameEvent_Soccar_TA",
	"GameInfo_Hops.GameInfo.GameInfo_Hops:GameReplicationInfoArchetype":                               "TAGame.GRI_TA",
	"GameInfo_Items.GameInfo.GameInfo_Items:GameReplicationInfoArchetype":                             "TAGame.GRI_TA",
	"GameInfo_KnockOut.KnockOut.GameInfo_KnockOut:GameReplicationInfoArchetype":                       "TAGame.GRI_TA",
	"GameInfo_LTM_AprilFool.GameInfo.GameInfo_LTM_AprilFool:Archetype":                                "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_AprilFool.GameInfo.GameInfo_LTM_AprilFool:GameReplicationInfoArchetype":             "TAGame.GRI_TA",
	"GameInfo_LTM_BeachBall.GameInfo.GameInfo_LTM_BeachBall:Archetype":                                "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_BeachBall.GameInfo.GameInfo_LTM_BeachBall:GameReplicationInfoArchetype":             "TAGame.GRI_TA",
	"GameInfo_LTM_DropshotRumble.GameInfo.GameInfo_LTM_DropshotRumble:Archetype":                      "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_DropshotRumble.GameInfo.GameInfo_LTM_DropshotRumble:GameReplicationInfoArchetype":   "TAGame.GRI_TA",
	"GameInfo_LTM_SpeedDemon.GameInfo.GameInfo_LTM_SpeedDemon:Archetype":                              "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_SpeedDemon.GameInfo.GameInfo_LTM_SpeedDemon:GameReplicationInfoArchetype":           "TAGame.GRI_TA",
	"GameInfo_LTM_SpikeRush.GameInfo.GameInfo_LTM_SpikeRush:Archetype":                                "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_SpikeRush.GameInfo.GameInfo_LTM_SpikeRush:GameReplicationInfoArchetype":             "TAGame.GRI_TA",
	"GameInfo_LTM_SuperCube.GameInfo.GameInfo_LTM_SuperCube:Archetype":                                "TAGame.GameEvent_Soccar_TA",
	"GameInfo_LTM_SuperCube.GameInfo.GameInfo_LTM_SuperCube:GameReplicationInfoArchetype":             "TAGame.GRI_TA",
	"GameInfo_MagnusFutball.GameInfo.GameInfo_MagnusFutball:Archetype":                                "TAGame.GameEvent_Soccar_TA",
	"GameInfo_MagnusFutball.GameInfo.GameInfo_MagnusFutball:GameReplicationInfoArchetype":             "TAGame.GRI_TA",
	"GameInfo_Possession.GameInfo.GameInfo_Possession:Archetype":                                      "TAGame.GameEvent_Soccar_TA",
	"GameInfo_Possession.GameInfo.GameInfo_Possession:GameReplicationInfoArchetype":                   "TAGame.GRI_TA",
	"GameInfo_Season.GameInfo.GameInfo_Season:GameReplicationInfoArchetype":                           "TAGame.GRI_TA",
	"GameInfo_SnowDayTerritory.GameInfo.GameInfo_SnowDayTerritory:Archetype":                          "TAGame.GameEvent_Territory_TA",
	"GameInfo_SnowDayTerritory.GameInfo.GameInfo_SnowDayTerritory:GameReplicationInfoArchetype":       "TAGame.GRI_TA",
	"GameInfo_Soccar.GameInfo.GameInfo_Soccar:GameReplicationInfoArchetype":                           "TAGame.GRI_TA",
	"GameInfo_SpikeDrop.GameInfo.GameInfo_SpikeDrop:Archetype":                                        "TAGame.GameEvent_Soccar_TA",
	"GameInfo_SpikeDrop.GameInfo.GameInfo_SpikeDrop:GameReplicationInfoArchetype":                     "TAGame.GRI_TA",
	"GameInfo_Territory.GameInfo.GameInfo_Territory:Archetype":                                        "TAGame.GameEvent_Territory_TA",
	"GameInfo_Territory.GameInfo.GameInfo_Territory:GameReplicationInfoArchetype":                     "TAGame.GRI_TA",
	"GameInfo_Tutorial.GameEvent.GameEvent_Tutorial_Aerial":                                           "TAGame.GameEvent_Training_Aerial_TA",
	"GameInfo_Tutorial.GameEvent.GameEvent_Tutorial_Goalie":                                           "TAGame.GameEvent_Training_Goalie_TA",
	"GameInfo_Tutorial.GameEvent.GameEvent_Tutorial_Striker":                                          "TAGame.GameEvent_Training_Striker_TA",
	"GameInfo_Tutorial.GameInfo.GameInfo_Tutorial:GameReplicationInfoArchetype":                       "TAGame.GRI_TA",
	"Mutators.Mutators.Mutators.FreePlay:CarArchetype":                                                "TAGame.Car_Freeplay_TA",
	"Mutators.Mutators.Mutators.OnlineFreeplay:CarArchetype":                                          "TAGame.Car_Freeplay_TA",
}

type attributeLookupBuilder struct {
	objects    []string
	cacheNames map[*rocket.ClassNetCache]string
	byName     map[string]*rocket.ClassNetCache
	byID       map[int32][]*rocket.ClassNetCache
	visiting   map[*rocket.ClassNetCache]bool
	resolved   map[*rocket.ClassNetCache]*classAttributes
}

func isKnownSubclass(class, ancestor string) bool {
	for current := knownClassParents[class]; current != ""; current = knownClassParents[current] {
		if current == ancestor {
			return true
		}
	}
	return false
}

func newAttributeLookup(replay *rocket.Replay) (*attributeLookup, error) {
	if replay == nil {
		return nil, fmt.Errorf("replay is nil")
	}
	lookup := &attributeLookup{
		objects:       replay.Objects,
		classIndices:  make(map[string]int32),
		classes:       make(map[int32]*classAttributes),
		classesByLeaf: make(map[string][]string),
	}
	classNameByIndex := make(map[int32]string)
	addClass := func(name string, index int32) error {
		if index < 0 || int(index) >= len(replay.Objects) {
			return fmt.Errorf("class %q object index %d out of range", name, index)
		}
		if replay.Objects[index] != name && !isKnownSubclass(name, replay.Objects[index]) {
			return fmt.Errorf("class %q object index %d names %q", name, index, replay.Objects[index])
		}
		if previous, ok := lookup.classIndices[name]; ok {
			if previous != index {
				return fmt.Errorf("class %q has conflicting object indexes %d and %d", name, previous, index)
			}
			return nil
		}
		lookup.classIndices[name] = index
		if _, exists := classNameByIndex[index]; !exists {
			classNameByIndex[index] = name
		}
		leaf := name
		if separator := strings.LastIndexByte(name, '.'); separator >= 0 {
			leaf = name[separator+1:]
		}
		lookup.classesByLeaf[leaf] = append(lookup.classesByLeaf[leaf], name)
		return nil
	}
	for i, class := range replay.ClassIndices {
		if class == nil {
			return nil, fmt.Errorf("class index %d is nil", i)
		}
		if err := addClass(class.Class, class.Index); err != nil {
			return nil, err
		}
	}

	builder := &attributeLookupBuilder{
		objects:    replay.Objects,
		cacheNames: make(map[*rocket.ClassNetCache]string),
		byName:     make(map[string]*rocket.ClassNetCache),
		byID:       make(map[int32][]*rocket.ClassNetCache),
		visiting:   make(map[*rocket.ClassNetCache]bool),
		resolved:   make(map[*rocket.ClassNetCache]*classAttributes),
	}
	for i, cache := range replay.NetCache {
		if cache == nil {
			return nil, fmt.Errorf("network cache %d is nil", i)
		}
		if cache.ObjectIndex < 0 || int(cache.ObjectIndex) >= len(replay.Objects) {
			return nil, fmt.Errorf("network cache %d object index %d out of range", i, cache.ObjectIndex)
		}
		name := classNameByIndex[cache.ObjectIndex]
		if name == "" {
			name = replay.Objects[cache.ObjectIndex]
		}
		if err := addClass(name, cache.ObjectIndex); err != nil {
			return nil, err
		}
		if _, exists := builder.byName[name]; exists {
			return nil, fmt.Errorf("duplicate network cache for class %q", name)
		}
		seenStreams := make(map[int32]bool)
		for j, property := range cache.Properties {
			if property == nil {
				return nil, fmt.Errorf("class %q property %d is nil", name, j)
			}
			if property.ObjectIndex < 0 || int(property.ObjectIndex) >= len(replay.Objects) {
				return nil, fmt.Errorf("class %q property %d object index %d out of range", name, j, property.ObjectIndex)
			}
			if property.StreamID < 0 {
				return nil, fmt.Errorf("class %q property %d has negative stream ID %d", name, j, property.StreamID)
			}
			if seenStreams[property.StreamID] {
				return nil, fmt.Errorf("class %q has duplicate stream ID %d", name, property.StreamID)
			}
			seenStreams[property.StreamID] = true
		}
		builder.cacheNames[cache] = name
		builder.byName[name] = cache
		builder.byID[cache.CacheID] = append(builder.byID[cache.CacheID], cache)
	}

	for _, cache := range replay.NetCache {
		attributes, err := builder.resolve(cache)
		if err != nil {
			return nil, err
		}
		lookup.classes[cache.ObjectIndex] = attributes
	}
	return lookup, nil
}

func (builder *attributeLookupBuilder) resolve(cache *rocket.ClassNetCache) (*classAttributes, error) {
	if attributes, ok := builder.resolved[cache]; ok {
		return attributes, nil
	}
	name := builder.cacheNames[cache]
	if builder.visiting[cache] {
		return nil, fmt.Errorf("class %q has a parent cycle", name)
	}
	builder.visiting[cache] = true
	defer delete(builder.visiting, cache)

	parent, err := builder.parent(cache)
	if err != nil {
		return nil, fmt.Errorf("class %q: %w", name, err)
	}
	attributes := &classAttributes{
		classObjectIndex: cache.ObjectIndex,
		className:        name,
		streams:          make(map[int32]int32),
		maxStreamID:      -1,
	}
	if parent != nil {
		inherited, err := builder.resolve(parent)
		if err != nil {
			return nil, fmt.Errorf("class %q: %w", name, err)
		}
		attributes.parent = inherited
		for stream, object := range inherited.streams {
			attributes.streams[stream] = object
		}
		attributes.maxStreamID = inherited.maxStreamID
	}
	for _, property := range cache.Properties {
		attributes.streams[property.StreamID] = property.ObjectIndex
		if property.StreamID > attributes.maxStreamID {
			attributes.maxStreamID = property.StreamID
		}
	}
	builder.resolved[cache] = attributes
	return attributes, nil
}

func (builder *attributeLookupBuilder) parent(cache *rocket.ClassNetCache) (*rocket.ClassNetCache, error) {
	name := builder.cacheNames[cache]
	if directParent, known := knownClassParents[name]; known {
		if directParent == "" {
			return nil, nil
		}
		for parentName := directParent; parentName != ""; parentName = knownClassParents[parentName] {
			if parent, ok := builder.byName[parentName]; ok {
				return parent, nil
			}
		}
		return nil, fmt.Errorf("missing parent class %q", directParent)
	}
	if cache.CacheID == 0 && cache.ParentID == 0 && len(builder.byID[0]) == 1 {
		return nil, nil
	}
	var parent *rocket.ClassNetCache
	for _, candidate := range builder.byID[cache.ParentID] {
		if candidate == cache {
			continue
		}
		if parent != nil {
			return nil, sentinelError{
				sentinel: rocket.ErrUnknownClass,
				msg:      fmt.Sprintf("ambiguous parent cache ID %d", cache.ParentID),
			}
		}
		parent = candidate
	}
	if parent == nil {
		return nil, sentinelError{
			sentinel: rocket.ErrUnknownClass,
			msg:      fmt.Sprintf("missing parent cache ID %d", cache.ParentID),
		}
	}
	return parent, nil
}

func (lookup *attributeLookup) forObject(index int32) (*classAttributes, error) {
	if index < 0 || int(index) >= len(lookup.objects) {
		return nil, fmt.Errorf("object index %d out of range", index)
	}
	if attributes, ok := lookup.classes[index]; ok {
		return attributes, nil
	}
	name := lookup.objects[index]
	if classIndex, ok := lookup.classIndices[name]; ok && classIndex == index {
		return lookup.forClass(name)
	}
	if class, ok := knownArchetypeClasses[name]; ok {
		return lookup.forClass(class)
	}
	if separator := strings.IndexByte(name, '.'); separator >= 0 {
		leaf := name[separator+1:]
		if strings.HasPrefix(leaf, "Default__") {
			return lookup.forClass(name[:separator+1] + strings.TrimPrefix(leaf, "Default__"))
		}
	}
	if strings.Contains(name, ":PersistentLevel.") {
		leaf := name[strings.LastIndexByte(name, '.')+1:]
		candidate := leaf
		if separator := strings.LastIndexByte(leaf, '_'); separator >= 0 && isDecimal(leaf[separator+1:]) {
			candidate = leaf[:separator]
		}
		classes := lookup.classesByLeaf[candidate]
		if len(classes) == 1 {
			return lookup.forClass(classes[0])
		}
		if len(classes) > 1 {
			return nil, sentinelError{
				sentinel: rocket.ErrUnknownClass,
				msg:      fmt.Sprintf("object %d %q has ambiguous class %q", index, name, candidate),
			}
		}
	}
	return nil, sentinelError{
		sentinel: rocket.ErrUnknownClass,
		msg:      fmt.Sprintf("object %d %q has no known class", index, name),
	}
}

func (lookup *attributeLookup) forClass(name string) (*classAttributes, error) {
	for current := name; current != ""; current = knownClassParents[current] {
		if index, ok := lookup.classIndices[current]; ok {
			if attributes, ok := lookup.classes[index]; ok {
				if current == name {
					return attributes, nil
				}
				return &classAttributes{
					classObjectIndex: attributes.classObjectIndex,
					className:        name,
					parent:           attributes,
					streams:          attributes.streams,
					maxStreamID:      attributes.maxStreamID,
				}, nil
			}
		}
	}
	return nil, sentinelError{
		sentinel: rocket.ErrUnknownClass,
		msg:      fmt.Sprintf("class %q has no network cache", name),
	}
}

func isDecimal(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}
